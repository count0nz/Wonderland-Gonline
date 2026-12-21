package assetsql

import (
	"fmt"
	"gorm.io/gorm"
	"reflect"
	"strings"
	"wonderland-gonline/internal/assetdb"
	"wonderland-gonline/internal/assets"
	"wonderland-gonline/internal/game"
)

const catalogSchemaVersion = 72
const hillPepperBranchSchemaVersion = 71
const verifiedGachaPackPoolsSchemaVersion = 72
const trainingTicketDurationSchemaVersion = 70
const timedItemDurationsSchemaVersion = 69
const timedItemsSchemaVersion = 68
const trainingAreasSchemaVersion = 67
const questNotepadSchemaVersion = 66
const tentCraftSchemaVersion = 65
const equipmentDurabilitySchemaVersion = 64
const accountGroundSchemaVersion = 63
const itemCardsSchemaVersion = 62
const mallFeaturedContainersSchemaVersion = 61
const mallAdditionalPacksSchemaVersion = 60
const mallDefaultsSchemaVersion = 59
const worldPKRewardsSchemaVersion = 58
const skillMaximumGradeSchemaVersion = 57
const repositoryContactDefaultsSchemaVersion = 56
const skillContactSchemaVersion = 55
const skillPowerSchemaVersion = 53
const uniqueSkillPowerSchemaVersion = 54
const nativeNoaConversationSchemaVersion = 52
const nativeXaolanRecruitmentContinuationSchemaVersion = 51
const nativeMapBackdropSchemaVersion = 50
const nativeQuestPolicyRevisionSchemaVersion = 43
const nativeQuestVisibilityRevisionSchemaVersion = 44
const nativeQuestBackdropRevisionSchemaVersion = 45
const nativeXaolanVisibilityRevisionSchemaVersion = 46
const nativeXaolanBackdropRevisionSchemaVersion = 47
const nativeEncounterBackdropRevisionSchemaVersion = 48
const nativeSeaflowerBackdropRevisionSchemaVersion = 49

// Branch compatibility: Client v30 introduced collection respawns while quest
// v29 onward introduced independent content batches from the common v28 base.
const clientCollectionSchemaVersion = 30
const clientEquipmentSchemaVersion = 31
const clientHoneycombSchemaVersion = 32
const commonPreQuestSchemaVersion = 28
const catalogWriteBatch = 10
const catalogMetadataID = 1

type catalogSchema struct {
	ID      int `gorm:"primaryKey;autoIncrement:false"`
	Version int
}

func (catalogSchema) TableName() string { return "catalog_schema" }

// MigrateDatabase creates an additive projection of existing SQL definitions.
// Source records remain untouched for provenance and compatibility administration.
// Call explicitly on an offline copy before deploying an upgraded database.
func MigrateDatabase(path string) error {
	db, err := assetdb.Open(path)
	if err != nil {
		return err
	}
	defer assetdb.Close(db)
	return db.Transaction(func(tx *gorm.DB) error { return migrateCatalog(tx) })
}
func migrateCatalog(tx *gorm.DB) error {
	if tx.Migrator().HasTable(&catalogSchema{}) {
		var schema catalogSchema
		if err := tx.First(&schema, catalogMetadataID).Error; err != nil {
			return err
		}
		if schema.Version == catalogSchemaVersion {
			return nil
		}
		if schema.Version < 1 || schema.Version > catalogSchemaVersion {
			return fmt.Errorf("unsupported structured asset schema %d", schema.Version)
		}
		if err := addTentCraftColumns(tx); err != nil {
			return err
		}
		if err := addMapBattleColumns(tx); err != nil {
			return err
		}
		if err := addTimedItemColumns(tx); err != nil {
			return err
		}
		if schema.Version < equipmentDurabilitySchemaVersion && tx.Migrator().HasTable(&NativeItemsRow{}) && !tx.Migrator().HasColumn(&NativeItemsRow{}, "ValueDefinitionIndestructible") {
			if err := tx.Migrator().AddColumn(&NativeItemsRow{}, "ValueDefinitionIndestructible"); err != nil {
				return err
			}
		}
		if schema.Version < mallAdditionalPacksSchemaVersion && tx.Migrator().HasTable(&GachaPacksRow{}) && !tx.Migrator().HasColumn(&GachaPacksRow{}, "ValueOpenAll") {
			if err := tx.Migrator().AddColumn(&GachaPacksRow{}, "ValueOpenAll"); err != nil {
				return err
			}
		}
		// Older migrations read complete skill rows through the generated model.
		if schema.Version < skillMaximumGradeSchemaVersion {
			if err := addSkillGradeColumn(tx); err != nil {
				return err
			}
		}
		if schema.Version < skillContactSchemaVersion {
			if err := addSkillContactColumn(tx); err != nil {
				return err
			}
		}
		if schema.Version < skillPowerSchemaVersion {
			if err := addSkillPowerColumns(tx); err != nil {
				return err
			}
		}
		// Client v30 and quest v30 used the same version for different features.
		// Detect the Client lineage before adding its collection projection.
		questVersion := schema.Version
		if schema.Version >= clientCollectionSchemaVersion && schema.Version <= clientHoneycombSchemaVersion && tx.Migrator().HasColumn(&catalogPresence{}, "ResourceRespawns") {
			questVersion = commonPreQuestSchemaVersion
		}
		// Earlier content migrations read the complete generated projection.
		if schema.Version < 40 {
			if err := migrateEquipLevel(tx); err != nil {
				return err
			}
		}
		if schema.Version < 39 {
			if err := migrateResourceRespawns(tx); err != nil {
				return err
			}
		}

		// Add dimensions before older upgrades read the expanded typed item row.
		// Seed from retained SQL record bytes only; no external JSON/native reads.
		if schema.Version < 11 {
			for _, column := range []string{"ValueDefinitionCellWidth", "ValueDefinitionCellHeight"} {
				if !tx.Migrator().HasColumn(&NativeItemsRow{}, column) {
					if err := tx.Migrator().AddColumn(&NativeItemsRow{}, column); err != nil {
						return err
					}
				}
			}
			var rows []NativeItemsRow
			if err := tx.Find(&rows).Error; err != nil {
				return err
			}
			for _, row := range rows {
				if row.ValueDefinitionCellWidth != 0 || row.ValueDefinitionCellHeight != 0 {
					continue
				}
				var item assets.NativeItem
				if len(row.ValueRecord) != len(item.Record) {
					return fmt.Errorf("item %d: invalid retained record for inventory dimensions", row.NativeItemsKey)
				}
				copy(item.Record[:], row.ValueRecord)
				item.InitializeInventoryDimensions()
				if err := tx.Model(&NativeItemsRow{}).Where("native_items_key = ?", row.NativeItemsKey).Updates(map[string]any{
					"value_definition_cell_width":  item.Definition.CellWidth,
					"value_definition_cell_height": item.Definition.CellHeight,
				}).Error; err != nil {
					return err
				}
			}
		}

		if schema.Version == 1 {
			for _, model := range catalogTables() {
				named, ok := model.(interface{ TableName() string })
				if ok && strings.HasPrefix(named.TableName(), "catalog_economy") {
					if err := tx.Migrator().CreateTable(model); err != nil {
						return err
					}
				}
			}
			economy, err := defaultEconomy()
			if err != nil {
				return err
			}
			if err = writeEconomy(tx, economy); err != nil {
				return err
			}
		}
		if schema.Version < 3 {
			// v3 adds only typed tent rules and default furniture; preserve existing data.
			for _, model := range catalogTables() {
				named, ok := model.(interface{ TableName() string })
				if ok && strings.HasPrefix(named.TableName(), "catalog_tents") {
					if err := tx.Migrator().CreateTable(model); err != nil {
						return err
					}
				}
			}
			tents, err := defaultTents()
			if err != nil {
				return err
			}
			if err = writeTents(tx, tents); err != nil {
				return err
			}
		}
		if schema.Version < 4 {
			for _, model := range catalogTables() {
				if named, ok := model.(interface{ TableName() string }); ok && strings.HasPrefix(named.TableName(), "catalog_arcades") {
					if err := tx.Migrator().CreateTable(model); err != nil {
						return err
					}
				}
			}
			nativeItems, err := readNativeItems(tx)
			if err != nil {
				return err
			}
			items := map[uint16]game.ItemDefinition{}
			for id, item := range nativeItems {
				items[id] = item.Definition
			}
			arcades, err := defaultArcades(items)
			if err != nil {
				return err
			}
			if err = writeArcades(tx, arcades); err != nil {
				return err
			}
			if err = tx.Migrator().AddColumn(&catalogPresence{}, "Arcades"); err != nil {
				return err
			}
			if err = tx.Model(&catalogPresence{}).Where("id = ?", catalogMetadataID).Update("arcades", true).Error; err != nil {
				return err
			}
		}
		if schema.Version < 5 {
			for _, model := range catalogTables() {
				if named, ok := model.(interface{ TableName() string }); ok && strings.HasPrefix(named.TableName(), "catalog_terrains") {
					if err := tx.Migrator().CreateTable(model); err != nil {
						return err
					}
				}
			}
			terrain, err := importedTerrains(tx)
			if err != nil {
				return err
			}
			if err = writeTerrains(tx, terrain); err != nil {
				return err
			}
			if err = tx.Migrator().AddColumn(&catalogPresence{}, "Terrains"); err != nil {
				return err
			}
			if err = tx.Model(&catalogPresence{}).Where("id = ?", catalogMetadataID).Update("terrains", true).Error; err != nil {
				return err
			}
		}
		if schema.Version < 6 {
			if !tx.Migrator().HasColumn(&SkillsRow{}, "ValueTargetingPresent") {
				if err := tx.Migrator().AddColumn(&SkillsRow{}, "ValueTargetingPresent"); err != nil {
					return err
				}
			}
			for _, model := range catalogTables() {
				if named, ok := model.(interface{ TableName() string }); ok && strings.HasPrefix(named.TableName(), "catalog_skills_targeting") && !tx.Migrator().HasTable(model) {
					if err := tx.Migrator().CreateTable(model); err != nil {
						return err
					}
				}
			}
		}

		if schema.Version < 7 {
			missing := !tx.Migrator().HasTable(&FishingRow{})
			for _, model := range catalogTables() {
				if named, ok := model.(interface{ TableName() string }); ok && strings.HasPrefix(named.TableName(), "catalog_fishing") && !tx.Migrator().HasTable(model) {
					if err := tx.Migrator().CreateTable(model); err != nil {
						return err
					}
				}
			}
			if missing {
				native, err := readNativeItems(tx)
				if err != nil {
					return err
				}
				items := map[uint16]game.ItemDefinition{}
				for id, n := range native {
					items[id] = n.Definition
				}
				f, err := defaultFishing(items)
				if err != nil {
					return err
				}
				if err = writeFishing(tx, f); err != nil {
					return err
				}
			}
		}
		if schema.Version < 8 {
			if err := migrateFishingWeights(tx); err != nil {
				return err
			}
		}

		if schema.Version < 9 {
			native, err := readNativeItems(tx)
			if err != nil {
				return err
			}
			items := map[uint16]game.ItemDefinition{}
			for id, n := range native {
				items[id] = n.Definition
			}
			for _, model := range catalogTables() {
				if named, ok := model.(interface{ TableName() string }); ok && (strings.HasPrefix(named.TableName(), "catalog_manufacturing") || strings.HasPrefix(named.TableName(), "catalog_reborn_classes")) && !tx.Migrator().HasTable(model) {
					if err := tx.Migrator().CreateTable(model); err != nil {
						return err
					}
				}
			}
			for _, column := range []string{"Manufacturing", "RebornClasses"} {
				if !tx.Migrator().HasColumn(&catalogPresence{}, column) {
					if err := tx.Migrator().AddColumn(&catalogPresence{}, column); err != nil {
						return err
					}
				}
			}
			var count int64
			if err = tx.Model(&ManufacturingRow{}).Count(&count).Error; err != nil {
				return err
			}
			if count == 0 {
				formulas, err := importedManufacturing(tx, items)
				if err != nil {
					return err
				}
				if err = writeManufacturing(tx, formulas); err != nil {
					return err
				}
			}
			if err = tx.Model(&RebornClassesRow{}).Count(&count).Error; err != nil {
				return err
			}
			if count == 0 {
				classes, err := defaultRebornClasses(items)
				if err != nil {
					return err
				}
				if err = writeRebornClasses(tx, classes); err != nil {
					return err
				}
			}
			if err = tx.Model(&catalogPresence{}).Where("id = ?", catalogMetadataID).Updates(map[string]any{"manufacturing": true, "reborn_classes": true}).Error; err != nil {
				return err
			}
			for _, column := range []struct {
				Model any
				Name  string
			}{
				{&EconomyManufacturingRow{}, "ValueSuccessPercentPresent"}, {&EconomyManufacturingRow{}, "ValueSuccessPercent"}, {&EconomyManufacturingRow{}, "ValueFee"}, {&EconomySynthesisRatesRow{}, "ValueFee"},
			} {
				if !tx.Migrator().HasColumn(column.Model, column.Name) {
					if err := tx.Migrator().AddColumn(column.Model, column.Name); err != nil {
						return err
					}
				}
			}
		}
		if schema.Version < 9 {
			economy, err := readEconomy(tx)
			if err != nil {
				return err
			}
			if err = applyAuthoredSynthesis(tx, &economy); err != nil {
				return err
			}
			if err = tx.Where("economy_key = ?", catalogMetadataID).Delete(&EconomyRow{}).Error; err != nil {
				return err
			}
			if err = writeEconomy(tx, economy); err != nil {
				return err
			}
		}

		if schema.Version < 10 {
			for _, model := range catalogTables() {
				if named, ok := model.(interface{ TableName() string }); ok && strings.HasPrefix(named.TableName(), "catalog_quest_definitions") {
					if !tx.Migrator().HasTable(model) {
						if err := tx.Migrator().CreateTable(model); err != nil {
							return err
						}
					}
				}
			}
			if !tx.Migrator().HasColumn(&catalogPresence{}, "QuestDefinitions") {
				if err := tx.Migrator().AddColumn(&catalogPresence{}, "QuestDefinitions"); err != nil {
					return err
				}
			}
			var count int64
			if err := tx.Model(&QuestDefinitionsRow{}).Count(&count).Error; err != nil {
				return err
			}
			if count == 0 {
				marks, err := readMarks(tx)
				if err != nil {
					return err
				}
				defs, err := importedQuestDefinitions(tx, marks)
				if err != nil {
					return err
				}
				if err = writeQuestDefinitions(tx, defs); err != nil {
					return err
				}
			}
			if err := tx.Model(&catalogPresence{}).Where("id = ?", catalogMetadataID).Update("quest_definitions", true).Error; err != nil {
				return err
			}
		}
		if schema.Version < 12 {
			if err := tx.AutoMigrate(&InstancesRow{}); err != nil {
				return err
			}
			if !tx.Migrator().HasColumn(&catalogPresence{}, "Instances") {
				if err := tx.Migrator().AddColumn(&catalogPresence{}, "Instances"); err != nil {
					return err
				}
			}
			var count int64
			if err := tx.Model(&InstancesRow{}).Count(&count).Error; err != nil {
				return err
			}
			if count == 0 {
				defs, err := importedInstances(tx)
				if err != nil {
					return err
				}
				if err := writeInstances(tx, defs); err != nil {
					return err
				}
			}
			if err := tx.Model(&catalogPresence{}).Where("id = ?", catalogMetadataID).Update("instances", true).Error; err != nil {
				return err
			}
		}
		if schema.Version < 13 {
			// v13 adds the fruit machines' definitions beside existing,
			// possibly edited, arcade machines.
			if err := appendMissingArcades(tx); err != nil {
				return err
			}
		}
		if schema.Version < 14 {
			for _, migrate := range []func(*gorm.DB) error{
				migrateNPCRoutes, migrateMapTransitions, migrateTentToolHosts,
				migrateTentSurfaces, migrateNPCShopDefaults, migrateNPCBuyPrices,
				migrateTravel, migrateBoxedItems, migrateSkillEvolutions,
				migrateEventGathering, migrateChestDefaults, migratePoisonDefaults,
				migrateTentDefaults,
			} {
				if err := migrate(tx); err != nil {
					return err
				}
			}
		}
		if schema.Version < 15 {
			if err := migrateStory(tx); err != nil {
				return err
			}
		}
		if schema.Version < 16 {
			if err := migrateRebornStoryCheckpoints(tx); err != nil {
				return err
			}
		}
		if schema.Version < 17 {
			if err := migrateCaptureRestrictions(tx); err != nil {
				return err
			}
		}
		if schema.Version < 18 {
			if err := migratePetInitialStats(tx); err != nil {
				return err
			}
		}
		if schema.Version < 19 {
			if err := migratePetFoods(tx); err != nil {
				return err
			}
		}
		if schema.Version < 20 {
			if err := migrateNPCNames(tx); err != nil {
				return err
			}
		}
		if schema.Version < 21 {
			if err := migrateNPCNames(tx); err != nil {
				return err
			}
		}
		if schema.Version < 22 {
			if err := migrateNPCNames(tx); err != nil {
				return err
			}
		}
		if schema.Version < 23 {
			if err := migrateItemNames(tx); err != nil {
				return err
			}
		}
		if schema.Version < 24 {
			if err := migrateNPCNames(tx); err != nil {
				return err
			}
		}
		if schema.Version < 25 {
			if err := migrateCollectionSpots(tx); err != nil {
				return err
			}
		}
		if schema.Version < 26 {
			if err := migratePetSpecialEquipment(tx); err != nil {
				return err
			}
		}
		if schema.Version < 27 {
			if err := migrateNPCNames(tx); err != nil {
				return err
			}
		}
		if schema.Version < 28 {
			if err := migrateNPCNames(tx); err != nil {
				return err
			}
		}
		if questVersion < 29 {
			if err := migrateWikiQuests(tx); err != nil {
				return err
			}
		}
		if questVersion < 29 {
			if err := migrateAdditionalWikiQuests(tx); err != nil {
				return err
			}
		}
		if questVersion < 30 {
			if err := migrateRemainingWikiQuests(tx); err != nil {
				return err
			}
		}
		if questVersion < 31 {
			if err := migrateWikiQuestCompanions(tx); err != nil {
				return err
			}
		}
		if questVersion < 32 {
			if err := migrateEnabledWikiQuests(tx); err != nil {
				return err
			}
		}
		if questVersion < 33 {
			if err := migrateWikiQuestDisguises(tx); err != nil {
				return err
			}
		}
		if questVersion < 34 {
			if err := migrateWikiQuestActors(tx); err != nil {
				return err
			}
		}
		if questVersion < 35 {
			if err := migrateWikiQuestConstellations(tx); err != nil {
				return err
			}
		}
		if questVersion < 36 {
			if err := migrateWikiQuestBundles(tx); err != nil {
				return err
			}
		}
		if questVersion < 37 {
			if err := migrateWikiQuestConditions(tx); err != nil {
				return err
			}
		}
		if schema.Version < 38 {
			// Refresh reviewed names for development catalogs that already ran the
			// original quest-only v28-v37 upgrades before the branch split.
			if err := migrateNPCNames(tx); err != nil {
				return err
			}
		}
		if schema.Version < 39 {
			if err := migrateCollectionUsage(tx); err != nil {
				return err
			}
		}
		if schema.Version < nativeQuestPolicyRevisionSchemaVersion {
			if err := migrateStoryRevision(tx, nativeQuestRevisionV43); err != nil {
				return err
			}
		}
		if schema.Version < nativeQuestVisibilityRevisionSchemaVersion {
			if err := migrateStoryRevision(tx, nativeQuestRevisionV44); err != nil {
				return err
			}
		}
		if schema.Version < nativeQuestBackdropRevisionSchemaVersion {
			if err := migrateStoryRevision(tx, nativeQuestRevisionV45); err != nil {
				return err
			}
		}
		if schema.Version < nativeXaolanVisibilityRevisionSchemaVersion {
			if err := migrateStoryRevision(tx, nativeQuestRevisionV46); err != nil {
				return err
			}
		}
		if schema.Version < nativeXaolanBackdropRevisionSchemaVersion {
			if err := migrateStoryRevision(tx, nativeQuestRevisionV47); err != nil {
				return err
			}
		}
		if schema.Version < nativeEncounterBackdropRevisionSchemaVersion {
			if err := migrateStoryRevision(tx, nativeQuestRevisionV48); err != nil {
				return err
			}
		}
		if schema.Version < nativeSeaflowerBackdropRevisionSchemaVersion {
			if err := migrateStoryRevision(tx, nativeQuestRevisionV49); err != nil {
				return err
			}
		}
		if schema.Version < nativeMapBackdropSchemaVersion {
			if err := migrateBattleBackdrops(tx); err != nil {
				return err
			}
			if err := migrateStoryRevision(tx, nativeQuestRevisionV50); err != nil {
				return err
			}
		}
		if schema.Version < nativeXaolanRecruitmentContinuationSchemaVersion {
			if err := migrateStoryRevision(tx, nativeQuestRevisionV51); err != nil {
				return err
			}
		}
		if schema.Version < nativeNoaConversationSchemaVersion {
			if err := migrateStoryRevision(tx, nativeQuestRevisionV52); err != nil {
				return err
			}
		}
		if schema.Version < uniqueSkillPowerSchemaVersion {
			if err := migrateSkillPowers(tx); err != nil {
				return err
			}
		}
		if schema.Version < repositoryContactDefaultsSchemaVersion {
			if err := migrateSkillContacts(tx); err != nil {
				return err
			}
		}
		if schema.Version < skillMaximumGradeSchemaVersion {
			if err := migrateSkillGrades(tx); err != nil {
				return err
			}
		}
		if schema.Version < worldPKRewardsSchemaVersion {
			if err := migrateWorldPKRewards(tx); err != nil {
				return err
			}
		}
		if schema.Version < mallDefaultsSchemaVersion {
			if err := migrateMallDefaults(tx); err != nil {
				return err
			}
		}
		if schema.Version < mallAdditionalPacksSchemaVersion {
			if err := migrateMallPackDefaults(tx); err != nil {
				return err
			}
			if err := migrateMallDefaults(tx); err != nil {
				return err
			}
		}
		if schema.Version < mallFeaturedContainersSchemaVersion {
			if err := migrateMallFeaturedContainers(tx); err != nil {
				return err
			}
		}
		if schema.Version < itemCardsSchemaVersion {
			if err := migrateItemCards(tx); err != nil {
				return err
			}
		}
		if schema.Version < accountGroundSchemaVersion {
			if err := migrateAccountGroundStory(tx); err != nil {
				return err
			}
		}
		if schema.Version < equipmentDurabilitySchemaVersion {
			if err := seedIndestructibleEquipment(tx); err != nil {
				return err
			}
		}
		if schema.Version < tentCraftSchemaVersion {
			if err := migrateTentCraft(tx); err != nil {
				return err
			}
		}
		if schema.Version < questNotepadSchemaVersion {
			if err := removeStarterNotepad(tx); err != nil {
				return err
			}
		}
		if schema.Version < trainingAreasSchemaVersion {
			if err := migrateTrainingAreas(tx); err != nil {
				return err
			}
		}
		if schema.Version < timedItemsSchemaVersion {
			if err := migrateTimedItems(tx); err != nil {
				return err
			}
		}
		if schema.Version < timedItemDurationsSchemaVersion {
			if err := migrateTimedItemDurations(tx); err != nil {
				return err
			}
		}
		if schema.Version < trainingTicketDurationSchemaVersion {
			if err := migrateTrainingTicketDuration(tx); err != nil {
				return err
			}
		}
		if schema.Version < hillPepperBranchSchemaVersion {
			if err := migrateHillPepperBranch(tx); err != nil {
				return err
			}
		}
		if schema.Version < verifiedGachaPackPoolsSchemaVersion {
			if err := migrateVerifiedGachaPackDefaults(tx); err != nil {
				return err
			}
		}
		return tx.Model(&schema).Update("version", catalogSchemaVersion).Error
	}
	c, err := loadLegacyTransaction(tx)
	if err != nil {
		return err
	}
	c.Story = assets.DefaultStoryDefinitions()
	c.Mall, err = updateDefaultMall(c.Mall)
	if err != nil {
		return err
	}
	c.WorldPKRewards, err = defaultWorldPKRewards()
	if err != nil {
		return err
	}
	if err := initializeEnabledWikiQuests(c); err != nil {
		return err
	}
	c.Story.Rules, err = seedWikiQuests(c.Story.Rules, false)
	if err != nil {
		return err
	}
	c.Story.CompanionEquipment, err = seedPetSpecialEquipment(c.Story.CompanionEquipment, false)
	if err != nil {
		return err
	}
	c.CollectionSpots, err = defaultCollectionSpots(c)
	if err != nil {
		return err
	}
	if err := initializeItemNames(c); err != nil {
		return err
	}
	if err := initializeNPCNames(c); err != nil {
		return err
	}
	if err := initializeIndestructibleEquipment(c); err != nil {
		return err
	}
	if err := initializeTentFloorSwitches(c); err != nil {
		return err
	}
	c.PetFoods = defaultPetFoods(c.NativeItems)
	c.PetInitialStats, err = defaultPetInitialStats()
	if err != nil {
		return err
	}
	c.Terrains, err = importedTerrains(tx)
	if err != nil {
		return err
	}
	c.BattleBackdrops, err = importedBattleBackdrops(tx)
	if err != nil {
		return err
	}
	c.Arcades, err = defaultArcades(c.Items)
	if err != nil {
		return err
	}
	c.Tents, err = defaultTents()
	if err != nil {
		return err
	}
	c.QuestDefinitions, err = importedQuestDefinitions(tx, c.Marks)
	if err != nil {
		return err
	}
	c.Manufacturing, err = importedManufacturing(tx, c.Items)
	if err != nil {
		return err
	}
	c.RebornClasses, err = defaultRebornClasses(c.Items)
	if err != nil {
		return err
	}
	c.Fishing, err = defaultFishing(c.Items)
	if err != nil {
		return err
	}
	c.Economy, err = defaultEconomy()
	if err != nil {
		return err
	}
	if err = applyAuthoredSynthesis(tx, &c.Economy); err != nil {
		return err
	}
	seedPoisonUpgrade(c)
	c.MapTransitions, err = defaultMapTransitions()
	if err != nil {
		return err
	}
	c.TentToolHosts, err = defaultTentToolHosts()
	if err != nil {
		return err
	}
	c.ChestPropCategories, err = defaultChestPropCategories()
	if err != nil {
		return err
	}
	c.NPCShopDefaults, err = defaultNPCShopDefaults()
	if err != nil {
		return err
	}
	c.NPCBuyPrices, err = defaultNPCBuyPrices(c.NativeItems)
	if err != nil {
		return err
	}
	c.Travel, err = defaultTravel()
	if err != nil {
		return err
	}
	c.TentSurfaces, err = defaultTentSurfaces()
	if err != nil {
		return err
	}
	c.BoxedItems, err = defaultBoxedItems()
	if err != nil {
		return err
	}
	c.ItemCards, err = defaultItemCards()
	if err != nil {
		return err
	}
	c.SkillEvolutions, err = defaultSkillEvolutions()
	if err != nil {
		return err
	}
	c.EventGathering, err = defaultEventGathering()
	if err != nil {
		return err
	}
	if err = seedNewChestDefaults(c); err != nil {
		return err
	}
	initializeCollectionUsage(c)
	if err := seedSkillPowers(c); err != nil {
		return err
	}
	if err := seedSkillContacts(c); err != nil {
		return err
	}
	if err := seedSkillGrades(c); err != nil {
		return err
	}
	for _, model := range append(catalogTables(), &catalogSchema{}) {
		if err := tx.Migrator().CreateTable(model); err != nil {
			return err
		}
	}
	if err := seedTrainingAreas(c); err != nil {
		return err
	}
	if err := seedTimedItems(c); err != nil {
		return err
	}
	if err = writeCatalog(tx, c); err != nil {
		return err
	}
	if err := removeStarterNotepad(tx); err != nil {
		return err
	}
	if err := migrateMallFeaturedContainers(tx); err != nil {
		return err
	}
	c.Mall, err = readMall(tx)
	if err != nil {
		return err
	}
	if err := migrateMallPackDefaults(tx); err != nil {
		return err
	}
	if err := migrateVerifiedGachaPackDefaults(tx); err != nil {
		return err
	}
	c.GachaPacks, err = readGachaPacks(tx)
	if err != nil {
		return err
	}
	c.UnavailableGachaPacks, err = readUnavailableGachaPacks(tx)
	if err != nil {
		return err
	}
	// Reading the projection before committing also verifies ordered children,
	// singleton rows and fixed-length protocol metadata.
	projected, err := readCatalog(tx)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(c, projected) {
		return fmt.Errorf("structured asset conversion changed catalog values; migration rolled back")
	}
	return tx.Create(&catalogSchema{ID: catalogMetadataID, Version: catalogSchemaVersion}).Error
}

// LoadTransaction reads only structured definitions; it never assembles source
// documents or reconstructs native files. Catalog snapshots are SQL-derived.
func LoadTransaction(tx *gorm.DB) (*assets.Catalog, error) {
	var schema catalogSchema
	if err := tx.First(&schema, catalogMetadataID).Error; err != nil {
		return nil, fmt.Errorf("structured assets unavailable; run database-migrate: %w", err)
	}
	if schema.Version != catalogSchemaVersion {
		return nil, fmt.Errorf("unsupported structured asset schema %d", schema.Version)
	}
	c, err := readCatalog(tx)
	if err != nil {
		return nil, err
	}
	if err = assets.ValidateWorldPKRewards(c.WorldPKRewards); err != nil {
		return nil, err
	}
	if err = validatePetInitialStats(c.PetInitialStats); err != nil {
		return nil, err
	}
	if err = validatePetFoods(c.PetFoods); err != nil {
		return nil, err
	}
	if err = assets.ValidateCollectionSpots(c.CollectionSpots, c.Items, c.Maps); err != nil {
		return nil, err
	}
	if err = assets.ValidateResourceRespawns(c.ResourceRespawns, c.Maps); err != nil {
		return nil, err
	}
	for _, name := range []string{"Story", "MapTransitions", "TentToolHosts", "ChestPropCategories", "NPCShopDefaults", "NPCBuyPrices", "Travel", "TentSurfaces", "BoxedItems", "SkillEvolutions", "EventGathering"} {
		if err = validateDefinition(name, c); err != nil {
			return nil, err
		}
	}
	if len(c.ChestPools) > 0 {
		if err = validateDefinition("ChestPools", c); err != nil {
			return nil, err
		}
	}
	if err = assets.ValidateInstances(c.Instances); err != nil {
		return nil, err
	}
	if err = assets.ValidateManufacturing(c.Manufacturing, c.Items); err != nil {
		return nil, err
	}
	if err = assets.ValidateTerrains(c.Terrains); err != nil {
		return nil, err
	}
	if err = assets.ValidateBattleBackdrops(c.BattleBackdrops); err != nil {
		return nil, err
	}
	if err = assets.ValidateArcades(c.Arcades, c.Items); err != nil {
		return nil, err
	}
	if err = validateTents(c.Tents); err != nil {
		return nil, err
	}
	if err = validateFishingCatalog(c); err != nil {
		return nil, err
	}
	if err = validateEconomy(c.Economy); err != nil {
		return nil, err
	}
	if len(c.NativeItems) == 0 || len(c.NPCs) == 0 || len(c.Skills) == 0 || len(c.Maps) == 0 {
		return nil, fmt.Errorf("required structured definitions are empty")
	}
	if err = validateDefinition("RebornClasses", c); err != nil {
		return nil, err
	}
	if err = validateDefinition("Skills", c); err != nil {
		return nil, err
	}
	if err = validateDefinition("LuckyDraw", c); err != nil {
		return nil, err
	}
	if err = validateDefinition("CombatTrials", c); err != nil {
		return nil, err
	}
	if err = assets.ValidateQuestDefinitions(c); err != nil {
		return nil, err
	}
	if err = validateDefinition("QuestVisibility", c); err != nil {
		return nil, err
	}
	if err = validateDefinition("ChestPools", c); err != nil {
		return nil, err
	}
	return c, nil
}

// SaveEditedCatalog commits the validated administrator candidate.
func SaveEditedCatalog(tx *gorm.DB, c *assets.Catalog) error { return writeCatalog(tx, c) }

// migrateCatalogDataset adds an owned root and its child tables in generated
// parent-first order. Existing roots (including intentionally empty definitions)
// retain their rows; defaults are written only when the root table is new.
func migrateCatalogDataset(tx *gorm.DB, table, presence string, initialize func() error) error {
	created := false
	for _, model := range catalogTables() {
		name := model.(interface{ TableName() string }).TableName()
		if name != table && !strings.HasPrefix(name, table+"_") {
			continue
		}
		if tx.Migrator().HasTable(model) {
			continue
		}
		if err := tx.Migrator().CreateTable(model); err != nil {
			return err
		}
		if name == table {
			created = true
		}
	}
	if created {
		if err := initialize(); err != nil {
			return err
		}
	}
	if presence == "" {
		return nil
	}
	if !tx.Migrator().HasColumn(&catalogPresence{}, presence) {
		if err := tx.Migrator().AddColumn(&catalogPresence{}, presence); err != nil {
			return err
		}
	}
	return tx.Model(&catalogPresence{}).Where("id = ?", catalogMetadataID).Update(presence, true).Error
}

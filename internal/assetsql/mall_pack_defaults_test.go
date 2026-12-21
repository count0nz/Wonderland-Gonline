package assetsql

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"
	"wonderland-gonline/internal/assetdb"
	"wonderland-gonline/internal/assets"
)

func TestMallAdditionalPoolsAndPreservingMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "assets.db")
	if _, err := InitializeRepositoryDatabase(path); err != nil {
		t.Fatal(err)
	}
	c, err := LoadDatabase(path)
	if err != nil {
		t.Fatal(err)
	}
	pool := c.GachaPacks[34193]
	want := []int{1600, 1300, 1100, 1000, 850, 750, 650, 550, 500, 400, 300, 300, 250, 200, 150, 40, 30, 20, 10}
	for i, r := range pool.Rewards {
		if r.Weight != want[i] {
			t.Fatal("published probabilities", pool)
		}
	}
	for _, id := range []uint16{35450, 35451} {
		p := c.GachaPacks[id]
		if !p.OpenAll || len(p.Rewards) != 3 || p.Rewards[2].ID != 22593 {
			t.Fatal("winter bundle", p)
		}
	}
	if c.GachaAvailable(incompleteWinterClothBagID) {
		t.Fatal("incomplete pool purchasable")
	}
	defaults, issues, err := assets.ParseCompatibleGachaPacks(mallPackDefaults, c.Items)
	if err != nil || len(issues) != 0 || len(defaults) != 24 {
		t.Fatal("complete authored pools", len(defaults), issues, err)
	}
	wantRewards := map[uint16][]uint16{
		34381: {34169, 25218, 34105, 34102, 34185, 34122},
		34382: {34169, 30371, 34105, 34102, 34185, 30101},
		34383: {34169, 34022, 34166, 34102, 33054, 34143},
		34384: {34169, 30371, 34166, 34167, 33053, 34143},
	}
	wantWeights := []int{3542, 2412, 1643, 1120, 763, 520}
	for id, ids := range wantRewards {
		pool := c.GachaPacks[id]
		if !c.GachaAvailable(id) || len(pool.Rewards) != len(ids) {
			t.Fatalf("pack %d unavailable: %+v", id, pool)
		}
		for i, reward := range pool.Rewards {
			if reward.ID != ids[i] || reward.Weight != wantWeights[i] || reward.Quantity != 1 {
				t.Fatalf("pack %d reward %d: %+v", id, i, reward)
			}
		}
	}
	for _, id := range []uint16{55811, 56059, 56239, 56573, 56619, 57301, 57884, 57887, 57921} {
		p := c.GachaPacks[id]
		total, minw, maxw := 0, 10000, 0
		for _, r := range p.Rewards {
			total += r.Weight
			minw = min(minw, r.Weight)
			maxw = max(maxw, r.Weight)
		}
		if total != 10000 || maxw-minw > 1 {
			t.Fatal("near-equal pool", p)
		}
	}
	db, err := assetdb.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer assetdb.Close(db)
	var previous []assets.GachaPack
	if err := json.Unmarshal(mallPackPrevious, &previous); err != nil {
		t.Fatal(err)
	}
	old := previous[0]
	old.Rewards[0].Weight--
	old.Rewards[1].Weight++
	if err := db.Where("gacha_packs_key = ?", old.ID).Delete(&GachaPacksRewardsRow{}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Where("gacha_packs_key = ?", old.ID).Delete(&GachaPacksRow{}).Error; err != nil {
		t.Fatal(err)
	}
	if err := writeGachaPacks(db, map[uint16]assets.GachaPack{old.ID: old}); err != nil {
		t.Fatal(err)
	}
	if err := db.Transaction(migrateMallPackDefaults); err != nil {
		t.Fatal(err)
	}
	got, err := readGachaPacks(db)
	if err != nil || !reflect.DeepEqual(got[old.ID], old) {
		t.Fatal("custom pool overwritten", err)
	}
	if err := db.Transaction(migrateMallPackDefaults); err != nil {
		t.Fatal(err)
	}
	again, err := readGachaPacks(db)
	if err != nil || !reflect.DeepEqual(got, again) {
		t.Fatal("non-idempotent pool migration", err)
	}
}

func TestVerifiedGachaPackMigrationRestoresDisabledPoolsAndPreservesCustom(t *testing.T) {
	path := filepath.Join(t.TempDir(), "assets.db")
	if _, err := InitializeRepositoryDatabase(path); err != nil {
		t.Fatal(err)
	}
	db, err := assetdb.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	pools, err := readGachaPacks(db)
	if err != nil {
		t.Fatal(err)
	}
	custom := pools[34381]
	custom.Rewards[0].Weight--
	custom.Rewards[1].Weight++
	for _, id := range []uint16{34381, 34382, 34383, 34384} {
		if err := db.Where("gacha_packs_key = ?", id).Delete(&GachaPacksRewardsRow{}).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Where("gacha_packs_key = ?", id).Delete(&GachaPacksRow{}).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Where("unavailable_gacha_packs_key = ?", id).Delete(&UnavailableGachaPacksMissingItemsRow{}).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Where("unavailable_gacha_packs_key = ?", id).Delete(&UnavailableGachaPacksRow{}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := writeGachaPacks(db, map[uint16]assets.GachaPack{34381: custom}); err != nil {
		t.Fatal(err)
	}
	issues := map[uint16]assets.GachaPackIssue{}
	for _, id := range []uint16{34381, 34382, 34383, 34384} {
		issues[id] = assets.GachaPackIssue{ID: id, MissingItems: []uint16{id}}
	}
	if err := writeUnavailableGachaPacks(db, issues); err != nil {
		t.Fatal(err)
	}
	if err := writeWarnings(db, []string{
		"gacha_packs.json: gacha pack 34381 disabled: missing item definitions [34381]",
		"unrelated catalog warning",
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&catalogSchema{}).Where("id = ?", catalogMetadataID).Update("version", 71).Error; err != nil {
		t.Fatal(err)
	}
	if err := assetdb.Close(db); err != nil {
		t.Fatal(err)
	}
	if err := MigrateDatabase(path); err != nil {
		t.Fatal(err)
	}
	catalog, err := LoadDatabase(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(catalog.GachaPacks[34381], custom) {
		t.Fatal("custom pool overwritten", catalog.GachaPacks[34381])
	}
	if !reflect.DeepEqual(catalog.Warnings, []string{"unrelated catalog warning"}) {
		t.Fatal("stale pack warnings were not selectively cleared", catalog.Warnings)
	}
	for _, id := range []uint16{34381, 34382, 34383, 34384} {
		if !catalog.GachaAvailable(id) {
			t.Fatalf("pack %d remains unavailable: %+v", id, catalog.UnavailableGachaPacks[id])
		}
		if _, unavailable := catalog.UnavailableGachaPacks[id]; unavailable {
			t.Fatalf("pack %d retains unavailable marker", id)
		}
	}
}

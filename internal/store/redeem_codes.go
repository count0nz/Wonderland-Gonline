package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	"wonderland-gonline/internal/game"
	"wonderland-gonline/internal/protocol"
)

var (
	ErrRedeemCodeInvalid = errors.New("invalid redemption code")
	ErrRedeemCodeExpired = errors.New("redemption code expired")
	ErrRedeemCodeUsed    = errors.New("redemption code already used by this character")
	ErrRedeemCodeExists  = errors.New("redemption code already exists")
	ErrRedeemReward      = errors.New("invalid or unavailable redemption reward")
)

type RedeemReward struct {
	ItemID    uint16
	ItemCount int
	Gold      uint32
	IM        int64
}

type RedeemCodeResult struct {
	Character game.Character
	Balances  MallBalances
	Additions []game.Addition
}

type RedeemDelivery func(*game.Character, RedeemReward) ([]game.Addition, error)

type redeemCodeRow struct {
	ID        uint64 `gorm:"primaryKey"`
	CodeHash  string
	ItemID    uint16
	ItemCount int
	Gold      uint32 `gorm:"column:reward_gold"`
	IM        int64  `gorm:"column:reward_im"`
	ExpiresAt int64
}

func (redeemCodeRow) TableName() string { return "redeem_codes" }

func validRedeemCode(code string) bool {
	if len(code) < 8 || len(code) > protocol.RedeemCodeMaxBytes {
		return false
	}
	for _, char := range []byte(code) {
		if !((char >= 'A' && char <= 'Z') || (char >= 'a' && char <= 'z') || (char >= '0' && char <= '9') || char == '-' || char == '_') {
			return false
		}
	}
	return true
}

func redeemCodeHash(code string) (string, error) {
	code = strings.TrimSpace(code)
	if !validRedeemCode(code) {
		return "", ErrRedeemCodeInvalid
	}
	hash := sha256.Sum256([]byte(strings.ToUpper(code)))
	return hex.EncodeToString(hash[:]), nil
}

func validRedeemReward(reward RedeemReward) bool {
	return reward.ItemCount >= 0 && reward.ItemCount <= game.BagSize*game.MaxItemStack &&
		((reward.ItemID == 0 && reward.ItemCount == 0) || (reward.ItemID != 0 && reward.ItemCount > 0)) &&
		reward.Gold <= game.MaxGold && reward.IM >= 0 && reward.IM <= game.MaxMallPoints &&
		(reward.ItemID != 0 || reward.Gold != 0 || reward.IM != 0)
}

func (s *Store) CreateRedeemCode(ctx context.Context, creator uint32, code string, reward RedeemReward, expires time.Time) error {
	hash, err := redeemCodeHash(code)
	if err != nil {
		return err
	}
	if creator == 0 || !validRedeemReward(reward) || (!expires.IsZero() && expires.Unix() <= time.Now().Unix()) {
		return ErrRedeemReward
	}
	expiresAt := int64(0)
	if !expires.IsZero() {
		expiresAt = expires.Unix()
	}
	return s.transaction(ctx, func(tx *gorm.DB) error {
		var account accountRow
		if err := tx.Select("id").Where(map[string]any{"id": creator}).Take(&account).Error; err != nil {
			return err
		}
		result := tx.Exec(`INSERT INTO redeem_codes(code_hash,item_id,item_count,reward_gold,reward_im,expires_at,created_by,created_at)
			VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(code_hash) DO NOTHING`, hash, reward.ItemID, reward.ItemCount, reward.Gold, reward.IM, expiresAt, creator, time.Now().Unix())
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return ErrRedeemCodeExists
		}
		return nil
	})
}

func (s *Store) RedeemCode(ctx context.Context, ref CharacterRef, code string, deliver RedeemDelivery) (RedeemCodeResult, error) {
	if deliver == nil {
		return RedeemCodeResult{}, ErrRedeemReward
	}
	hash, err := redeemCodeHash(code)
	if err != nil {
		return RedeemCodeResult{}, err
	}
	var result RedeemCodeResult
	err = s.transaction(ctx, func(tx *gorm.DB) error {
		var codeRow redeemCodeRow
		if err := tx.Where("code_hash = ?", hash).Take(&codeRow).Error; errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrRedeemCodeInvalid
		} else if err != nil {
			return err
		}
		if codeRow.ExpiresAt != 0 && time.Now().Unix() >= codeRow.ExpiresAt {
			return ErrRedeemCodeExpired
		}
		reward := RedeemReward{ItemID: codeRow.ItemID, ItemCount: codeRow.ItemCount, Gold: codeRow.Gold, IM: codeRow.IM}
		if !validRedeemReward(reward) {
			return ErrRedeemReward
		}
		var account accountRow
		if err := tx.Where(map[string]any{"id": ref.Account}).Take(&account).Error; err != nil {
			return err
		}
		if account.Banned || account.IM < 0 || account.IM > game.MaxMallPoints || account.IMBonus < 0 || account.IMBonus > game.MaxMallPoints {
			return ErrRedeemReward
		}
		character, err := loadCharacter(tx, ref)
		if err != nil {
			return err
		}
		id, slot, name := character.ID, character.Slot, character.Name
		if uint64(character.Gold)+uint64(reward.Gold) > game.MaxGold || reward.IM > game.MaxMallPoints-account.IM {
			return ErrRedeemReward
		}
		adds, err := deliver(&character, reward)
		if err != nil {
			return err
		}
		if character.ID != id || character.Slot != slot || character.Name != name {
			return ErrRedeemReward
		}
		character.Gold += reward.Gold
		if err := character.Validate(); err != nil {
			return err
		}
		claim := tx.Exec(`INSERT INTO redeem_code_redemptions(code_id,character_id,account_id,redeemed_at)
			VALUES(?,?,?,?) ON CONFLICT(code_id,character_id) DO NOTHING`, codeRow.ID, ref.ID, ref.Account, time.Now().Unix())
		if claim.Error != nil {
			return claim.Error
		}
		if claim.RowsAffected == 0 {
			return ErrRedeemCodeUsed
		}
		points := account.IM + reward.IM
		if reward.IM != 0 {
			if err := tx.Model(&accountRow{}).Where(map[string]any{"id": ref.Account}).Update("im", points).Error; err != nil {
				return err
			}
		}
		if err := saveCharacter(tx, ref, character); err != nil {
			return err
		}
		result = RedeemCodeResult{Character: character, Balances: MallBalances{Points: points, Bonus: account.IMBonus}, Additions: adds}
		return nil
	})
	if err != nil {
		return RedeemCodeResult{}, err
	}
	return result, nil
}

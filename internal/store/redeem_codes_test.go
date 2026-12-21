package store

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"wonderland-gonline/internal/game"
)

func redeemStoreFixture(t *testing.T) (*Store, Account, CharacterRef, CharacterRef, map[uint16]game.ItemDefinition) {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), "redeem.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()
	account, err := db.Register(ctx, "redeemer", "password", "")
	if err != nil {
		t.Fatal(err)
	}
	first := game.Character{ID: account.CharacterID(1), Slot: 1, Name: "Redeemer", Level: 1, HP: 1, MaxHP: 1, Gold: 100, Map: game.TentMapID}
	second := game.Character{ID: account.CharacterID(2), Slot: 2, Name: "Second", Level: 1, HP: 1, MaxHP: 1, Gold: 100, Map: game.TentMapID}
	first.Bag[0] = game.Item{ID: 100, Count: game.MaxItemStack}
	for _, c := range []game.Character{first, second} {
		if err := db.CreateCharacter(ctx, account, c); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.AdjustMallBalance(ctx, account.ID, false, 20, "test"); err != nil {
		t.Fatal(err)
	}
	items := map[uint16]game.ItemDefinition{100: {ID: 100, Type: 23}, 500: {ID: 500, Type: 23}}
	return db, account, CharacterRef{Account: account.ID, ID: first.ID}, CharacterRef{Account: account.ID, ID: second.ID}, items
}

func redeemTestDelivery(items map[uint16]game.ItemDefinition) RedeemDelivery {
	return func(c *game.Character, r RedeemReward) ([]game.Addition, error) {
		if r.ItemID == 0 {
			return nil, nil
		}
		def, ok := items[r.ItemID]
		if !ok {
			return nil, game.ErrInvalidItem
		}
		return c.Bag.Grant(game.Item{ID: r.ItemID}, r.ItemCount, def.StackLimit(), items)
	}
}

func TestRedeemCodeRewardsOncePerCharacter(t *testing.T) {
	db, account, first, second, items := redeemStoreFixture(t)
	ctx := context.Background()
	if err := db.CreateRedeemCode(ctx, account.ID, "EVENT-REWARD-2026", RedeemReward{ItemID: 500, ItemCount: 2, Gold: 75, IM: 10}, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	result, err := db.RedeemCode(ctx, first, "event-reward-2026", redeemTestDelivery(items))
	if err != nil || result.Character.Gold != 175 || result.Balances.Points != 30 || len(result.Additions) != 1 || result.Character.Bag[result.Additions[0].Slot-1].Count != 2 {
		t.Fatal(result, err)
	}
	if _, err := db.RedeemCode(ctx, first, "EVENT-REWARD-2026", redeemTestDelivery(items)); !errors.Is(err, ErrRedeemCodeUsed) {
		t.Fatal("repeat claim", err)
	}
	result, err = db.RedeemCode(ctx, second, "EVENT-REWARD-2026", redeemTestDelivery(items))
	if err != nil || result.Character.Gold != 175 || result.Balances.Points != 40 {
		t.Fatal("second character", result, err)
	}
}

func TestRedeemCodeRejectsUnknownExpiredAndDuplicate(t *testing.T) {
	db, account, ref, _, items := redeemStoreFixture(t)
	ctx := context.Background()
	reward := RedeemReward{Gold: 1}
	if err := db.CreateRedeemCode(ctx, account.ID, "UNKNOWN-01", reward, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateRedeemCode(ctx, account.ID, "unknown-01", reward, time.Time{}); !errors.Is(err, ErrRedeemCodeExists) {
		t.Fatal("duplicate creation", err)
	}
	if _, err := db.RedeemCode(ctx, ref, "MISSING-01", redeemTestDelivery(items)); !errors.Is(err, ErrRedeemCodeInvalid) {
		t.Fatal("unknown code", err)
	}
	if err := db.CreateRedeemCode(ctx, account.ID, "EXPIRED-01", reward, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	hash, err := redeemCodeHash("EXPIRED-01")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.db.Exec("UPDATE redeem_codes SET expires_at=? WHERE code_hash=?", time.Now().Add(-time.Second).Unix(), hash); err != nil {
		t.Fatal(err)
	}
	if _, err := db.RedeemCode(ctx, ref, "EXPIRED-01", redeemTestDelivery(items)); !errors.Is(err, ErrRedeemCodeExpired) {
		t.Fatal("expired code", err)
	}
}

func TestRedeemCodeInventoryFailureRollsBack(t *testing.T) {
	db, account, ref, _, items := redeemStoreFixture(t)
	ctx := context.Background()
	if err := db.UpdateCharacter(ctx, ref.Account, ref.ID, func(c *game.Character) error {
		for i := range c.Bag {
			c.Bag[i] = game.Item{ID: 100, Count: game.MaxItemStack}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateRedeemCode(ctx, account.ID, "FULL-BAG-2026", RedeemReward{ItemID: 500, ItemCount: 1, Gold: 10, IM: 5}, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.RedeemCode(ctx, ref, "FULL-BAG-2026", redeemTestDelivery(items)); !errors.Is(err, game.ErrInventoryFull) {
		t.Fatal("full bag accepted", err)
	}
	balances, err := db.MallBalances(ctx, account.ID)
	if err != nil || balances.Points != 20 {
		t.Fatal(balances, err)
	}
	chars, err := db.Characters(ctx, account.ID)
	if err != nil || chars[0].Gold != 100 {
		t.Fatal(chars, err)
	}
	if err := db.UpdateCharacter(ctx, ref.Account, ref.ID, func(c *game.Character) error { c.Bag[len(c.Bag)-1] = game.Item{}; return nil }); err != nil {
		t.Fatal(err)
	}
	result, err := db.RedeemCode(ctx, ref, "FULL-BAG-2026", redeemTestDelivery(items))
	if err != nil || result.Character.Gold != 110 || result.Balances.Points != 25 {
		t.Fatal("claim did not roll back", result, err)
	}
}

func TestRedeemCodeConcurrentClaimsAreExactlyOnce(t *testing.T) {
	db, account, ref, _, items := redeemStoreFixture(t)
	ctx := context.Background()
	if err := db.CreateRedeemCode(ctx, account.ID, "RACE-CLAIM-2026", RedeemReward{Gold: 10}, time.Time{}); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := db.RedeemCode(ctx, ref, "RACE-CLAIM-2026", redeemTestDelivery(items))
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	successes, duplicates := 0, 0
	for err := range errs {
		if err == nil {
			successes++
		} else if errors.Is(err, ErrRedeemCodeUsed) {
			duplicates++
		} else {
			t.Fatal(err)
		}
	}
	chars, err := db.Characters(ctx, account.ID)
	if err != nil || successes != 1 || duplicates != 1 || chars[0].Gold != 110 {
		t.Fatal(successes, duplicates, chars, err)
	}
}

func TestRedeemCodesMigrationFromSchema25(t *testing.T) {
	path := filepath.Join(t.TempDir(), "migration.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{"DROP TABLE redeem_code_redemptions", "DROP TABLE redeem_codes", "PRAGMA user_version=25"} {
		if _, err := db.db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var version, tables int
	if err := db.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if err := db.db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name IN ('redeem_codes','redeem_code_redemptions')").Scan(&tables); err != nil {
		t.Fatal(err)
	}
	if version != 26 || tables != 2 {
		t.Fatal("redemption migration", version, tables)
	}
}

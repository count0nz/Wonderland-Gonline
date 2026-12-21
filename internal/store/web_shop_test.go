package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"wonderland-gonline/internal/game"
)

// webShopFixture: buyer (100 IM, 30 bonus, characters Buyer + BuyerAlt) and
// giftee account "giftee" with characters Giftee + GifteeAlt, plus "solo"
// account with one character SoloHero.
func webShopFixture(t *testing.T) (*Store, Account, Account, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "web.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	ctx := context.Background()
	buyer, err := s.Register(ctx, "buyer", "password", "")
	if err != nil {
		t.Fatal(err)
	}
	giftee, err := s.Register(ctx, "giftee", "password", "giftee@example.com")
	if err != nil {
		t.Fatal(err)
	}
	solo, err := s.Register(ctx, "solo", "password", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, fixture := range []struct {
		account Account
		slot    byte
		name    string
		level   byte
		gold    uint32
	}{
		{buyer, 1, "Buyer", 10, 500},
		{buyer, 2, "BuyerAlt", 3, 0},
		{giftee, 1, "Giftee", 20, 0},
		{giftee, 2, "GifteeAlt", 5, 0},
		{solo, 1, "SoloHero", 7, 0},
	} {
		c := game.Character{
			ID: fixture.account.CharacterID(fixture.slot), Slot: fixture.slot,
			Name: fixture.name, Level: fixture.level, HP: 10, MaxHP: 10, Gold: fixture.gold,
		}
		if err := s.CreateCharacter(ctx, fixture.account, c); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.db.Exec("UPDATE accounts SET im=100, im_bonus=30 WHERE id=?", buyer.ID); err != nil {
		t.Fatal(err)
	}
	return s, buyer, giftee, path
}

func webMailTotals(t *testing.T, s *Store, characterID uint32) (rows int, items int, gold int64) {
	t.Helper()
	err := s.db.QueryRow(
		"SELECT count(*), COALESCE(sum(count),0), COALESCE(sum(gold),0) FROM admin_mail WHERE receiver_id=?",
		characterID).Scan(&rows, &items, &gold)
	if err != nil {
		t.Fatal(err)
	}
	return rows, items, gold
}

func TestWebSessionLifecycleAndRevocation(t *testing.T) {
	s, buyer, _, _ := webShopFixture(t)
	ctx := context.Background()
	token, info, err := s.CreateWebSession(ctx, buyer.ID)
	if err != nil {
		t.Fatal(err)
	}
	if info.Username != "buyer" || info.IM != 100 || info.IMBonus != 30 ||
		len(info.Characters) != 2 || info.Characters[0].Name != "Buyer" ||
		info.Characters[0].Level != 10 || info.Characters[0].Gold != 500 ||
		info.CSRFToken == "" {
		t.Fatal(info)
	}
	// Only the hash is at rest.
	var stored string
	if err := s.db.QueryRow("SELECT token_hash FROM web_sessions").Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored == token || stored != webTokenHash(token) {
		t.Fatal("session token stored in plaintext")
	}
	got, err := s.WebSession(ctx, token)
	if err != nil || got.CSRFToken != info.CSRFToken || got.AccountID != buyer.ID {
		t.Fatal(got, err)
	}
	if _, err := s.WebSession(ctx, "not-a-token"); !errors.Is(err, ErrWebSession) {
		t.Fatal(err)
	}
	// Idle expiry.
	if _, err := s.db.Exec("UPDATE web_sessions SET last_seen_at=?",
		time.Now().Add(-webSessionIdleTTL-time.Minute).Unix()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.WebSession(ctx, token); !errors.Is(err, ErrWebSession) {
		t.Fatal("idle session accepted", err)
	}
	var remaining int
	if err := s.db.QueryRow("SELECT count(*) FROM web_sessions").Scan(&remaining); err != nil || remaining != 0 {
		t.Fatal("expired session row retained", remaining, err)
	}
	// Absolute expiry.
	token, _, err = s.CreateWebSession(ctx, buyer.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("UPDATE web_sessions SET expires_at=?", time.Now().Add(-time.Minute).Unix()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.WebSession(ctx, token); !errors.Is(err, ErrWebSession) {
		t.Fatal("expired session accepted", err)
	}
	// Ban revokes.
	token, _, err = s.CreateWebSession(ctx, buyer.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetBanned(ctx, buyer.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.WebSession(ctx, token); !errors.Is(err, ErrWebSession) {
		t.Fatal("banned session accepted", err)
	}
	if _, _, err := s.CreateWebSession(ctx, buyer.ID); !errors.Is(err, ErrCredentials) {
		t.Fatal("banned account got a session", err)
	}
	if err := s.SetBanned(ctx, buyer.ID, false); err != nil {
		t.Fatal(err)
	}
	// Password reset revokes.
	token, _, err = s.CreateWebSession(ctx, buyer.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ResetPassword(ctx, buyer.ID, "newpass1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.WebSession(ctx, token); !errors.Is(err, ErrWebSession) {
		t.Fatal("pre-reset session accepted", err)
	}
	// Logout.
	token, _, err = s.CreateWebSession(ctx, buyer.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteWebSession(ctx, token); err != nil {
		t.Fatal(err)
	}
	if _, err := s.WebSession(ctx, token); !errors.Is(err, ErrWebSession) {
		t.Fatal("logged-out session accepted", err)
	}
}

func TestWebRecipientResolution(t *testing.T) {
	s, _, giftee, _ := webShopFixture(t)
	ctx := context.Background()
	// Character name, case-insensitive.
	r, err := s.ResolveWebRecipient(ctx, "gifteealt")
	if err != nil || r.CharacterName != "GifteeAlt" || r.Level != 5 ||
		r.CharacterID != giftee.CharacterID(2) {
		t.Fatal(r, err)
	}
	// Account username with one character.
	r, err = s.ResolveWebRecipient(ctx, "SOLO")
	if err != nil || r.CharacterName != "SoloHero" || r.Level != 7 {
		t.Fatal(r, err)
	}
	// A character name wins over an account username of the same spelling.
	r, err = s.ResolveWebRecipient(ctx, "giftee")
	if err != nil || r.CharacterName != "Giftee" {
		t.Fatal(r, err)
	}
	// Account username with two characters: names only.
	var ambiguous *AmbiguousRecipientError
	multi, err := s.Register(ctx, "multiacct", "password", "multi@example.com")
	if err != nil {
		t.Fatal(err)
	}
	for slot, name := range map[byte]string{1: "MultiOne", 2: "MultiTwo"} {
		c := game.Character{ID: multi.CharacterID(slot), Slot: slot, Name: name, Level: 1, HP: 10, MaxHP: 10}
		if err := s.CreateCharacter(ctx, multi, c); err != nil {
			t.Fatal(err)
		}
	}
	_, err = s.ResolveWebRecipient(ctx, "MultiAcct")
	if !errors.As(err, &ambiguous) || len(ambiguous.Characters) != 2 ||
		ambiguous.Characters[0] != "MultiOne" || ambiguous.Characters[1] != "MultiTwo" {
		t.Fatal(ambiguous, err)
	}
	// Unknown, empty and over-long names.
	for _, name := range []string{"nobody", "", "  ", string(make([]byte, 200))} {
		if _, err := s.ResolveWebRecipient(ctx, name); !errors.Is(err, ErrRecipientNotFound) {
			t.Fatal(name, err)
		}
	}
	// Account with no characters.
	if _, err := s.Register(ctx, "emptyacct", "password", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ResolveWebRecipient(ctx, "emptyacct"); !errors.Is(err, ErrRecipientNotFound) {
		t.Fatal(err)
	}
}

func TestWebPurchaseOwnGiftAndSplitMail(t *testing.T) {
	s, buyer, giftee, _ := webShopFixture(t)
	ctx := context.Background()
	// Own character, points: listing of 200, quantity 2 -> 400 items split
	// 255+145, cost 10*2.
	result, err := s.WebPurchase(ctx, WebPurchaseRequest{
		AccountID: buyer.ID, CharacterID: buyer.CharacterID(1), Currency: "points",
		ItemID: 32176, ItemName: "Potion", ListingCount: 200, UnitCost: 10,
		Quantity: 2, IdempotencyKey: "order-own-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.IM != 80 || result.IMBonus != 30 || result.RecipientCharacterName != "Buyer" || result.Replayed {
		t.Fatal(result)
	}
	rows, items, gold := webMailTotals(t, s, buyer.CharacterID(1))
	if rows != 2 || items != 400 || gold != 0 {
		t.Fatal(rows, items, gold)
	}
	// Gift by character name, bonus currency.
	result, err = s.WebPurchase(ctx, WebPurchaseRequest{
		AccountID: buyer.ID, RecipientName: "GifteeAlt", Currency: "bonus",
		ItemID: 32177, ItemName: "Elixir", ListingCount: 3, UnitCost: 6,
		Quantity: 1, IdempotencyKey: "order-gift-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.IM != 80 || result.IMBonus != 24 || result.RecipientCharacterID != giftee.CharacterID(2) {
		t.Fatal(result)
	}
	rows, items, _ = webMailTotals(t, s, giftee.CharacterID(2))
	if rows != 1 || items != 3 {
		t.Fatal(rows, items)
	}
	// Gift by account username (single character).
	result, err = s.WebPurchase(ctx, WebPurchaseRequest{
		AccountID: buyer.ID, RecipientName: "solo", Currency: "points",
		ItemID: 32176, ItemName: "Potion", ListingCount: 1, UnitCost: 5,
		Quantity: 1, IdempotencyKey: "order-gift-2",
	})
	if err != nil || result.RecipientCharacterName != "SoloHero" || result.IM != 75 {
		t.Fatal(result, err)
	}
	// Audit actor is web:<username> for every order.
	var audits int
	if err := s.db.QueryRow(
		"SELECT count(*) FROM audit WHERE action='web_purchase' AND subject LIKE '%\"actor\":\"web:buyer\"%'",
	).Scan(&audits); err != nil || audits != 3 {
		t.Fatal(audits, err)
	}
	// Orders history, newest first, own account only.
	orders, err := s.WebOrders(ctx, buyer.ID, 0)
	if err != nil || len(orders) != 3 {
		t.Fatal(orders, err)
	}
	if orders[0].RecipientCharacterName != "SoloHero" || orders[0].Kind != "item" ||
		orders[0].Currency != "points" || orders[0].PointsCost != 5 || orders[0].Quantity != 1 ||
		orders[2].Quantity != 400 || orders[2].ItemName != "Potion" || orders[2].CreatedAt == "" {
		t.Fatal(orders)
	}
	if orders, err := s.WebOrders(ctx, giftee.ID, 0); err != nil || len(orders) != 0 {
		t.Fatal(orders, err)
	}
}

func TestWebPurchaseInsufficientAndInvalidRollback(t *testing.T) {
	s, buyer, giftee, _ := webShopFixture(t)
	ctx := context.Background()
	base := WebPurchaseRequest{
		AccountID: buyer.ID, CharacterID: buyer.CharacterID(1), Currency: "points",
		ItemID: 32176, ItemName: "Potion", ListingCount: 1, UnitCost: 10,
		Quantity: 1, IdempotencyKey: "order-x",
	}
	cases := []struct {
		name   string
		mutate func(*WebPurchaseRequest)
		want   error
	}{
		{"insufficient points", func(r *WebPurchaseRequest) { r.UnitCost = 101 }, ErrMallFunds},
		{"insufficient bonus", func(r *WebPurchaseRequest) { r.Currency = "bonus"; r.UnitCost = 31 }, ErrMallFunds},
		{"other account character", func(r *WebPurchaseRequest) { r.CharacterID = giftee.CharacterID(1) }, ErrRecipientNotFound},
		{"unknown gift", func(r *WebPurchaseRequest) { r.CharacterID = 0; r.RecipientName = "nobody" }, ErrRecipientNotFound},
		{"both destinations", func(r *WebPurchaseRequest) { r.RecipientName = "Giftee" }, ErrWebOrder},
		{"no destination", func(r *WebPurchaseRequest) { r.CharacterID = 0 }, ErrWebOrder},
		{"bad currency", func(r *WebPurchaseRequest) { r.Currency = "im" }, ErrWebOrder},
		{"zero quantity", func(r *WebPurchaseRequest) { r.Quantity = 0 }, ErrWebOrder},
		{"huge quantity", func(r *WebPurchaseRequest) { r.Quantity = WebPurchaseMaxQuantity + 1 }, ErrWebOrder},
		{"empty key", func(r *WebPurchaseRequest) { r.IdempotencyKey = "" }, ErrWebOrder},
	}
	for i, tc := range cases {
		req := base
		req.IdempotencyKey = fmt.Sprintf("order-case-%d", i)
		tc.mutate(&req)
		if _, err := s.WebPurchase(ctx, req); !errors.Is(err, tc.want) {
			t.Fatal(tc.name, err)
		}
	}
	balances, err := s.MallBalances(ctx, buyer.ID)
	if err != nil || balances.Points != 100 || balances.Bonus != 30 {
		t.Fatal("failed orders debited", balances, err)
	}
	if rows, _, _ := webMailTotals(t, s, buyer.CharacterID(1)); rows != 0 {
		t.Fatal("failed orders mailed", rows)
	}
	if orders, err := s.WebOrders(ctx, buyer.ID, 0); err != nil || len(orders) != 0 {
		t.Fatal(orders, err)
	}
	// A failure after debit (mail insert) rolls the debit back too.
	if _, err := s.db.Exec("CREATE TRIGGER fail_web_mail BEFORE INSERT ON admin_mail BEGIN SELECT RAISE(ABORT,'test'); END"); err != nil {
		t.Fatal(err)
	}
	req := base
	req.IdempotencyKey = "order-atomic"
	if _, err := s.WebPurchase(ctx, req); err == nil {
		t.Fatal("purchase succeeded despite mail failure")
	}
	balances, err = s.MallBalances(ctx, buyer.ID)
	if err != nil || balances.Points != 100 {
		t.Fatal("debit escaped rollback", balances, err)
	}
	if orders, err := s.WebOrders(ctx, buyer.ID, 0); err != nil || len(orders) != 0 {
		t.Fatal("order escaped rollback", orders, err)
	}
}

func TestWebPurchaseIdempotentReplay(t *testing.T) {
	s, buyer, _, _ := webShopFixture(t)
	ctx := context.Background()
	req := WebPurchaseRequest{
		AccountID: buyer.ID, CharacterID: buyer.CharacterID(1), Currency: "points",
		ItemID: 32176, ItemName: "Potion", ListingCount: 5, UnitCost: 10,
		Quantity: 1, IdempotencyKey: "order-replay",
	}
	first, err := s.WebPurchase(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.WebPurchase(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if !second.Replayed || second.OrderID != first.OrderID || second.IM != 90 {
		t.Fatal(first, second)
	}
	// Same key with different parameters still returns the original.
	req.Quantity = 5
	third, err := s.WebPurchase(ctx, req)
	if err != nil || !third.Replayed || third.OrderID != first.OrderID || third.IM != 90 {
		t.Fatal(third, err)
	}
	if rows, items, _ := webMailTotals(t, s, buyer.CharacterID(1)); rows != 1 || items != 5 {
		t.Fatal(rows, items)
	}
	// Concurrent identical keys produce one order and one debit.
	req.IdempotencyKey = "order-replay-concurrent"
	req.Quantity = 1
	results := make(chan WebOrderResult, 4)
	errs := make(chan error, 4)
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := s.WebPurchase(ctx, req)
			results <- result
			errs <- err
		}()
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	orderID := uint64(0)
	for result := range results {
		if orderID == 0 {
			orderID = result.OrderID
		}
		if result.OrderID != orderID {
			t.Fatal("concurrent replay created multiple orders")
		}
	}
	balances, err := s.MallBalances(ctx, buyer.ID)
	if err != nil || balances.Points != 80 {
		t.Fatal(balances, err)
	}
}

func TestWebPurchaseConcurrentOverspend(t *testing.T) {
	s, buyer, _, _ := webShopFixture(t)
	ctx := context.Background()
	errs := make(chan error, 3)
	var wg sync.WaitGroup
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := s.WebPurchase(ctx, WebPurchaseRequest{
				AccountID: buyer.ID, CharacterID: buyer.CharacterID(1), Currency: "points",
				ItemID: 32176, ItemName: "Potion", ListingCount: 1, UnitCost: 40,
				Quantity: 1, IdempotencyKey: fmt.Sprintf("order-race-%d", i),
			})
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	success := 0
	for err := range errs {
		if err == nil {
			success++
		} else if !errors.Is(err, ErrMallFunds) {
			t.Fatal(err)
		}
	}
	balances, err := s.MallBalances(ctx, buyer.ID)
	if success != 2 || err != nil || balances.Points != 20 {
		t.Fatal(success, balances, err)
	}
	if rows, items, _ := webMailTotals(t, s, buyer.CharacterID(1)); rows != 2 || items != 2 {
		t.Fatal(rows, items)
	}
}

func TestWebGoldPurchase(t *testing.T) {
	s, buyer, giftee, _ := webShopFixture(t)
	ctx := context.Background()
	// 10 IM = 100 gold.
	result, err := s.WebGoldPurchase(ctx, WebGoldRequest{
		AccountID: buyer.ID, CharacterID: buyer.CharacterID(1), Currency: "im",
		Points: 20, IdempotencyKey: "gold-1",
	})
	if err != nil || result.Gold != 200 || result.IM != 80 || result.IMBonus != 30 {
		t.Fatal(result, err)
	}
	if rows, items, gold := webMailTotals(t, s, buyer.CharacterID(1)); rows != 1 || items != 0 || gold != 200 {
		t.Fatal(rows, items, gold)
	}
	// 10 bonus = 100 gold, gifted.
	result, err = s.WebGoldPurchase(ctx, WebGoldRequest{
		AccountID: buyer.ID, RecipientName: "Giftee", Currency: "bonus",
		Points: 10, IdempotencyKey: "gold-2",
	})
	if err != nil || result.Gold != 100 || result.IMBonus != 20 ||
		result.RecipientCharacterID != giftee.CharacterID(1) {
		t.Fatal(result, err)
	}
	// Replay does not double-debit or double-mail.
	replay, err := s.WebGoldPurchase(ctx, WebGoldRequest{
		AccountID: buyer.ID, CharacterID: buyer.CharacterID(1), Currency: "im",
		Points: 20, IdempotencyKey: "gold-1",
	})
	if err != nil || !replay.Replayed || replay.Gold != 200 || replay.IM != 80 {
		t.Fatal(replay, err)
	}
	// Invalid amounts and insufficient funds change nothing.
	for i, req := range []WebGoldRequest{
		{AccountID: buyer.ID, CharacterID: buyer.CharacterID(1), Currency: "im", Points: 0, IdempotencyKey: "gold-bad-0"},
		{AccountID: buyer.ID, CharacterID: buyer.CharacterID(1), Currency: "im", Points: 15, IdempotencyKey: "gold-bad-1"},
		{AccountID: buyer.ID, CharacterID: buyer.CharacterID(1), Currency: "im", Points: -10, IdempotencyKey: "gold-bad-2"},
		{AccountID: buyer.ID, CharacterID: buyer.CharacterID(1), Currency: "points", Points: 10, IdempotencyKey: "gold-bad-3"},
		{AccountID: buyer.ID, CharacterID: buyer.CharacterID(1), Currency: "im", Points: 100000, IdempotencyKey: "gold-bad-4"},
	} {
		if _, err := s.WebGoldPurchase(ctx, req); !errors.Is(err, ErrWebOrder) {
			t.Fatal(i, err)
		}
	}
	if _, err := s.WebGoldPurchase(ctx, WebGoldRequest{
		AccountID: buyer.ID, CharacterID: buyer.CharacterID(1), Currency: "im",
		Points: 90, IdempotencyKey: "gold-bad-5",
	}); !errors.Is(err, ErrMallFunds) {
		t.Fatal(err)
	}
	balances, err := s.MallBalances(ctx, buyer.ID)
	if err != nil || balances.Points != 80 || balances.Bonus != 20 {
		t.Fatal(balances, err)
	}
	orders, err := s.WebOrders(ctx, buyer.ID, 0)
	if err != nil || len(orders) != 2 || orders[0].Kind != "gold" ||
		orders[0].Currency != "bonus" || orders[0].Gold != 100 || orders[0].PointsCost != 10 ||
		orders[1].Currency != "im" || orders[1].Gold != 200 || orders[1].Quantity != 0 {
		t.Fatal(orders, err)
	}
	var audits int
	if err := s.db.QueryRow(
		"SELECT count(*) FROM audit WHERE action='web_gold_purchase' AND subject LIKE '%\"actor\":\"web:buyer\"%'",
	).Scan(&audits); err != nil || audits != 2 {
		t.Fatal(audits, err)
	}
}

func TestWebShopMigrationFromV26(t *testing.T) {
	s, buyer, _, path := webShopFixture(t)
	ctx := context.Background()
	// Simulate a v26 database: drop the v27 tables and stamp the old version.
	if _, err := s.db.Exec("DROP TABLE web_orders; DROP TABLE web_sessions; PRAGMA user_version=26;"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	migrated, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer migrated.Close()
	var version int
	if err := migrated.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 27 {
		t.Fatal(version, err)
	}
	// Existing data survives and the new tables work.
	account, err := migrated.Authenticate(ctx, "buyer", "password")
	if err != nil || account.IM != 100 {
		t.Fatal(account, err)
	}
	if _, _, err := migrated.CreateWebSession(ctx, buyer.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := migrated.WebPurchase(ctx, WebPurchaseRequest{
		AccountID: buyer.ID, CharacterID: buyer.CharacterID(1), Currency: "points",
		ItemID: 32176, ItemName: "Potion", ListingCount: 1, UnitCost: 10,
		Quantity: 1, IdempotencyKey: "order-after-migration",
	}); err != nil {
		t.Fatal(err)
	}
	// Constraints hold: duplicate idempotency key and bad kind are refused.
	if _, err := migrated.db.Exec(
		"INSERT INTO web_orders(account_id,recipient_character_name,kind,currency,points_cost,idempotency_key,created_at) VALUES(?,'Buyer','item','points',1,'order-after-migration','2026-01-01T00:00:00Z')",
		buyer.ID); err == nil {
		t.Fatal("duplicate idempotency key accepted")
	}
	if _, err := migrated.db.Exec(
		"INSERT INTO web_orders(account_id,recipient_character_name,kind,currency,points_cost,idempotency_key,created_at) VALUES(?,'Buyer','bogus','points',1,'other','2026-01-01T00:00:00Z')",
		buyer.ID); err == nil {
		t.Fatal("invalid order kind accepted")
	}
}

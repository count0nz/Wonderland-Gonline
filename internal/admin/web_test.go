package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"wonderland-gonline/internal/assets"
	"wonderland-gonline/internal/config"
	"wonderland-gonline/internal/game"
	"wonderland-gonline/internal/server"
	"wonderland-gonline/internal/store"
)

type webFixture struct {
	handler http.Handler
	db      *store.Store
	buyer   store.Account
	giftee  store.Account
}

func newWebFixture(t *testing.T) *webFixture {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "web.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ctx := context.Background()
	buyer, err := db.Register(ctx, "buyer", "password", "")
	if err != nil {
		t.Fatal(err)
	}
	giftee, err := db.Register(ctx, "giftee", "password", "giftee@example.com")
	if err != nil {
		t.Fatal(err)
	}
	multi, err := db.Register(ctx, "multiacct", "password", "multi@example.com")
	if err != nil {
		t.Fatal(err)
	}
	for _, fixture := range []struct {
		account store.Account
		slot    byte
		name    string
		level   byte
		gold    uint32
	}{
		{buyer, 1, "Buyer", 10, 500},
		{giftee, 1, "Giftee", 20, 0},
		{multi, 1, "MultiOne", 1, 0},
		{multi, 2, "MultiTwo", 2, 0},
	} {
		c := game.Character{
			ID: fixture.account.CharacterID(fixture.slot), Slot: fixture.slot,
			Name: fixture.name, Level: fixture.level, HP: 10, MaxHP: 10, Gold: fixture.gold,
		}
		if err := db.CreateCharacter(ctx, fixture.account, c); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.AdjustMallBalance(ctx, buyer.ID, false, 100, "test"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.AdjustMallBalance(ctx, buyer.ID, true, 30, "test"); err != nil {
		t.Fatal(err)
	}
	catalog := &assets.Catalog{
		Items: map[uint16]game.ItemDefinition{
			32176: {ID: 32176, Name: "Potion", Type: 23},
			32177: {ID: 32177, Name: "Elixir", Type: 23},
			32178: {ID: 32178, Name: "Hidden", Type: 23},
		},
		Mall: []assets.MallItem{
			{ID: 32176, Name: "Potion", Category: "Grocery", CategoryID: 3, Cost: 10, Count: 5, Order: 12, Hot: 1, OriginalPrice: 20, Discount: 50, Badge: 2},
			{ID: 32177, Category: "Grocery", CategoryID: 3, Cost: 6, Count: 3, Order: 30, Bonus: 1, New: 1},
			// Unknown item: mallEntries filtering must drop it, as in game.
			{ID: 9999, Name: "Ghost", Cost: 1, Count: 1, Order: 1},
			// Zero count: also dropped by the shared filter.
			{ID: 32178, Name: "Hidden", Cost: 1, Count: 0, Order: 2},
		},
	}
	s := server.New(config.Default(), db, catalog, slog.New(slog.NewTextHandler(io.Discard, nil)))
	handler, err := New(s, "test-only-administrator-token")
	if err != nil {
		t.Fatal(err)
	}
	return &webFixture{handler: handler, db: db, buyer: buyer, giftee: giftee}
}

func (f *webFixture) request(t *testing.T, method, path, body string, cookie *http.Cookie, csrf string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	r.RemoteAddr = "192.0.2.10:12345"
	if cookie != nil {
		r.AddCookie(cookie)
	}
	if csrf != "" {
		r.Header.Set(webCSRFHeader, csrf)
	}
	w := httptest.NewRecorder()
	f.handler.ServeHTTP(w, r)
	return w
}

type webLoginBody struct {
	Username   string `json:"username"`
	IM         int64  `json:"im"`
	IMBonus    int64  `json:"im_bonus"`
	Characters []struct {
		ID    uint32 `json:"id"`
		Name  string `json:"name"`
		Level int    `json:"level"`
		Gold  uint32 `json:"gold"`
	} `json:"characters"`
	CSRFToken string `json:"csrf_token"`
}

func (f *webFixture) login(t *testing.T, username, password string) (*http.Cookie, webLoginBody, *httptest.ResponseRecorder) {
	t.Helper()
	body := fmt.Sprintf(`{"username":%q,"password":%q}`, username, password)
	w := f.request(t, http.MethodPost, "/api/web/login", body, nil, "")
	var parsed webLoginBody
	if w.Code == http.StatusOK {
		if err := json.Unmarshal(w.Body.Bytes(), &parsed); err != nil {
			t.Fatal(err)
		}
	}
	var cookie *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == webSessionCookie {
			cookie = c
		}
	}
	return cookie, parsed, w
}

func TestWebLoginMeLogout(t *testing.T) {
	f := newWebFixture(t)
	// Bad credentials and unknown accounts share one generic 401.
	for _, body := range []string{
		`{"username":"buyer","password":"wrongpass"}`,
		`{"username":"nobody","password":"password"}`,
		`{"username":"buyer","password":"x"}`,
	} {
		w := f.request(t, http.MethodPost, "/api/web/login", body, nil, "")
		if w.Code != http.StatusUnauthorized || !strings.Contains(w.Body.String(), "invalid username or password") {
			t.Fatal(body, w.Code, w.Body.String())
		}
	}
	cookie, login, w := f.login(t, "Buyer", "password")
	if w.Code != http.StatusOK || cookie == nil {
		t.Fatal(w.Code, w.Body.String())
	}
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode || cookie.Path != "/" || cookie.Secure {
		t.Fatal("cookie flags", cookie)
	}
	if login.Username != "buyer" || login.IM != 100 || login.IMBonus != 30 ||
		len(login.Characters) != 1 || login.Characters[0].Name != "Buyer" ||
		login.Characters[0].Level != 10 || login.Characters[0].Gold != 500 ||
		login.Characters[0].ID != f.buyer.CharacterID(1) || login.CSRFToken == "" {
		t.Fatal(login)
	}
	if strings.Contains(w.Body.String(), "password") || strings.Contains(w.Body.String(), "@") {
		t.Fatal("login response leaks credentials or email", w.Body.String())
	}
	// /me without a cookie is 401; with it, the same shape and CSRF token.
	if w := f.request(t, http.MethodGet, "/api/web/me", "", nil, ""); w.Code != http.StatusUnauthorized {
		t.Fatal(w.Code)
	}
	w = f.request(t, http.MethodGet, "/api/web/me", "", cookie, "")
	var me webLoginBody
	if err := json.Unmarshal(w.Body.Bytes(), &me); err != nil || w.Code != http.StatusOK ||
		me.CSRFToken != login.CSRFToken || me.IM != 100 {
		t.Fatal(w.Code, w.Body.String(), err)
	}
	// Logout requires CSRF, then kills the session.
	if w := f.request(t, http.MethodPost, "/api/web/logout", "", cookie, ""); w.Code != http.StatusForbidden {
		t.Fatal("logout without CSRF", w.Code)
	}
	if w := f.request(t, http.MethodPost, "/api/web/logout", "", cookie, "wrong-token"); w.Code != http.StatusForbidden {
		t.Fatal("logout with wrong CSRF", w.Code)
	}
	w = f.request(t, http.MethodPost, "/api/web/logout", "", cookie, login.CSRFToken)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"ok":true`) {
		t.Fatal(w.Code, w.Body.String())
	}
	cleared := false
	for _, c := range w.Result().Cookies() {
		if c.Name == webSessionCookie && c.MaxAge < 0 {
			cleared = true
		}
	}
	if !cleared {
		t.Fatal("logout did not clear the cookie")
	}
	if w := f.request(t, http.MethodGet, "/api/web/me", "", cookie, ""); w.Code != http.StatusUnauthorized {
		t.Fatal("session survived logout", w.Code)
	}
	// Banned accounts get the same generic 401.
	if err := f.db.SetBanned(context.Background(), f.buyer.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, _, w := f.login(t, "buyer", "password"); w.Code != http.StatusUnauthorized {
		t.Fatal("banned login", w.Code, w.Body.String())
	}
}

func TestWebMallCatalog(t *testing.T) {
	f := newWebFixture(t)
	if w := f.request(t, http.MethodGet, "/api/web/mall?currency=points", "", nil, ""); w.Code != http.StatusUnauthorized {
		t.Fatal("mall without auth", w.Code)
	}
	cookie, _, _ := f.login(t, "buyer", "password")
	if w := f.request(t, http.MethodGet, "/api/web/mall", "", cookie, ""); w.Code != http.StatusBadRequest {
		t.Fatal("mall without currency", w.Code)
	}
	if w := f.request(t, http.MethodGet, "/api/web/mall?currency=gold", "", cookie, ""); w.Code != http.StatusBadRequest {
		t.Fatal("mall with bad currency", w.Code)
	}
	type mallBody struct {
		Items []webMallItem `json:"items"`
	}
	w := f.request(t, http.MethodGet, "/api/web/mall?currency=points", "", cookie, "")
	var points mallBody
	if err := json.Unmarshal(w.Body.Bytes(), &points); err != nil || w.Code != http.StatusOK {
		t.Fatal(w.Code, w.Body.String(), err)
	}
	if len(points.Items) != 1 || points.Items[0].ItemID != 32176 ||
		points.Items[0].Name != "Potion" || points.Items[0].Category != "Grocery" ||
		points.Items[0].CategoryID != 3 || points.Items[0].PointCost != 10 ||
		points.Items[0].Count != 5 || points.Items[0].Order != 12 ||
		!points.Items[0].Hot || points.Items[0].New || points.Items[0].Badge != 2 ||
		points.Items[0].OriginalPrice != 20 || points.Items[0].Discount != 50 {
		t.Fatal(points.Items)
	}
	w = f.request(t, http.MethodGet, "/api/web/mall?currency=bonus", "", cookie, "")
	var bonus mallBody
	if err := json.Unmarshal(w.Body.Bytes(), &bonus); err != nil || w.Code != http.StatusOK {
		t.Fatal(w.Code, w.Body.String(), err)
	}
	// Name falls back to the item definition when the listing has none.
	if len(bonus.Items) != 1 || bonus.Items[0].ItemID != 32177 ||
		bonus.Items[0].Name != "Elixir" || bonus.Items[0].PointCost != 6 || !bonus.Items[0].New {
		t.Fatal(bonus.Items)
	}
}

func TestWebRecipientEndpoint(t *testing.T) {
	f := newWebFixture(t)
	cookie, _, _ := f.login(t, "buyer", "password")
	w := f.request(t, http.MethodGet, "/api/web/recipient?name=Giftee", "", cookie, "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"character_name":"Giftee"`) ||
		!strings.Contains(w.Body.String(), `"level":20`) {
		t.Fatal(w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "@") || strings.Contains(w.Body.String(), "giftee@example") {
		t.Fatal("recipient leaks email", w.Body.String())
	}
	// Account username with one character resolves to it.
	w = f.request(t, http.MethodGet, "/api/web/recipient?name=giftee", "", cookie, "")
	if w.Code != http.StatusOK {
		t.Fatal(w.Code, w.Body.String())
	}
	// Multi-character account: 409 with character names only.
	w = f.request(t, http.MethodGet, "/api/web/recipient?name=multiacct", "", cookie, "")
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "MultiOne") ||
		!strings.Contains(w.Body.String(), "MultiTwo") || strings.Contains(w.Body.String(), "@") {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := f.request(t, http.MethodGet, "/api/web/recipient?name=nobody", "", cookie, ""); w.Code != http.StatusNotFound {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := f.request(t, http.MethodGet, "/api/web/recipient", "", cookie, ""); w.Code != http.StatusBadRequest {
		t.Fatal(w.Code)
	}
	if w := f.request(t, http.MethodGet, "/api/web/recipient?name=Giftee", "", nil, ""); w.Code != http.StatusUnauthorized {
		t.Fatal(w.Code)
	}
}

func TestWebPurchaseAndGoldEndpoints(t *testing.T) {
	f := newWebFixture(t)
	cookie, login, _ := f.login(t, "buyer", "password")
	ownID := f.buyer.CharacterID(1)
	// CSRF is required for mutations.
	body := fmt.Sprintf(`{"character_id":%d,"currency":"points","item_id":32176,"category_id":3,"order":12,"quantity":2,"idempotency_key":"web-order-1"}`, ownID)
	if w := f.request(t, http.MethodPost, "/api/web/purchase", body, cookie, ""); w.Code != http.StatusForbidden {
		t.Fatal("purchase without CSRF", w.Code)
	}
	if w := f.request(t, http.MethodPost, "/api/web/purchase", body, nil, login.CSRFToken); w.Code != http.StatusUnauthorized {
		t.Fatal("purchase without session", w.Code)
	}
	w := f.request(t, http.MethodPost, "/api/web/purchase", body, cookie, login.CSRFToken)
	var purchase struct {
		OrderID   uint64 `json:"order_id"`
		Recipient string `json:"recipient_character_name"`
		IM        int64  `json:"im"`
		IMBonus   int64  `json:"im_bonus"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &purchase); err != nil || w.Code != http.StatusOK ||
		purchase.OrderID == 0 || purchase.Recipient != "Buyer" || purchase.IM != 80 || purchase.IMBonus != 30 {
		t.Fatal(w.Code, w.Body.String(), err)
	}
	// Idempotent replay: same key, no second debit.
	w = f.request(t, http.MethodPost, "/api/web/purchase", body, cookie, login.CSRFToken)
	var replay struct {
		OrderID uint64 `json:"order_id"`
		IM      int64  `json:"im"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &replay); err != nil || w.Code != http.StatusOK ||
		replay.OrderID != purchase.OrderID || replay.IM != 80 {
		t.Fatal(w.Code, w.Body.String(), err)
	}
	// Ownership: another account's character_id is not purchasable.
	body = fmt.Sprintf(`{"character_id":%d,"currency":"points","item_id":32176,"category_id":3,"order":12,"quantity":1,"idempotency_key":"web-order-2"}`, f.giftee.CharacterID(1))
	if w := f.request(t, http.MethodPost, "/api/web/purchase", body, cookie, login.CSRFToken); w.Code != http.StatusNotFound {
		t.Fatal("foreign character purchase", w.Code, w.Body.String())
	}
	// Gift by character name with bonus points.
	body = `{"recipient_name":"Giftee","currency":"bonus","item_id":32177,"category_id":3,"order":30,"quantity":1,"idempotency_key":"web-order-3"}`
	w = f.request(t, http.MethodPost, "/api/web/purchase", body, cookie, login.CSRFToken)
	if err := json.Unmarshal(w.Body.Bytes(), &purchase); err != nil || w.Code != http.StatusOK ||
		purchase.Recipient != "Giftee" || purchase.IMBonus != 24 {
		t.Fatal(w.Code, w.Body.String(), err)
	}
	// Gift to a multi-character account username: 409 with names.
	body = `{"recipient_name":"multiacct","currency":"points","item_id":32176,"category_id":3,"order":12,"quantity":1,"idempotency_key":"web-order-4"}`
	w = f.request(t, http.MethodPost, "/api/web/purchase", body, cookie, login.CSRFToken)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "MultiOne") {
		t.Fatal(w.Code, w.Body.String())
	}
	// Insufficient funds: 402, no debit. Wrong-currency listing and unknown
	// listing are 400. Both destinations / neither are 400.
	body = fmt.Sprintf(`{"character_id":%d,"currency":"points","item_id":32176,"category_id":3,"order":12,"quantity":9,"idempotency_key":"web-order-5"}`, ownID)
	if w := f.request(t, http.MethodPost, "/api/web/purchase", body, cookie, login.CSRFToken); w.Code != http.StatusPaymentRequired {
		t.Fatal("insufficient", w.Code, w.Body.String())
	}
	body = fmt.Sprintf(`{"character_id":%d,"currency":"bonus","item_id":32176,"category_id":3,"order":12,"quantity":1,"idempotency_key":"web-order-6"}`, ownID)
	if w := f.request(t, http.MethodPost, "/api/web/purchase", body, cookie, login.CSRFToken); w.Code != http.StatusBadRequest {
		t.Fatal("points listing bought with bonus", w.Code, w.Body.String())
	}
	body = fmt.Sprintf(`{"character_id":%d,"recipient_name":"Giftee","currency":"points","item_id":32176,"quantity":1,"idempotency_key":"web-order-7"}`, ownID)
	if w := f.request(t, http.MethodPost, "/api/web/purchase", body, cookie, login.CSRFToken); w.Code != http.StatusBadRequest {
		t.Fatal("both destinations", w.Code)
	}
	body = `{"currency":"points","item_id":32176,"quantity":1,"idempotency_key":"web-order-8"}`
	if w := f.request(t, http.MethodPost, "/api/web/purchase", body, cookie, login.CSRFToken); w.Code != http.StatusBadRequest {
		t.Fatal("no destination", w.Code)
	}
	// Client-supplied price fields are rejected outright.
	body = fmt.Sprintf(`{"character_id":%d,"currency":"points","item_id":32176,"quantity":1,"point_cost":0,"idempotency_key":"web-order-9"}`, ownID)
	if w := f.request(t, http.MethodPost, "/api/web/purchase", body, cookie, login.CSRFToken); w.Code != http.StatusBadRequest {
		t.Fatal("client price accepted", w.Code)
	}
	// Gold: 10 IM = 100 gold, 10 bonus = 100 gold.
	body = fmt.Sprintf(`{"character_id":%d,"currency":"im","points":20,"idempotency_key":"web-gold-1"}`, ownID)
	w = f.request(t, http.MethodPost, "/api/web/gold", body, cookie, login.CSRFToken)
	var gold struct {
		OrderID   uint64 `json:"order_id"`
		Recipient string `json:"recipient_character_name"`
		Gold      uint32 `json:"gold"`
		IM        int64  `json:"im"`
		IMBonus   int64  `json:"im_bonus"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &gold); err != nil || w.Code != http.StatusOK ||
		gold.Gold != 200 || gold.IM != 60 || gold.IMBonus != 24 || gold.Recipient != "Buyer" {
		t.Fatal(w.Code, w.Body.String(), err)
	}
	body = `{"recipient_name":"Giftee","currency":"bonus","points":10,"idempotency_key":"web-gold-2"}`
	w = f.request(t, http.MethodPost, "/api/web/gold", body, cookie, login.CSRFToken)
	if err := json.Unmarshal(w.Body.Bytes(), &gold); err != nil || w.Code != http.StatusOK ||
		gold.Gold != 100 || gold.IMBonus != 14 {
		t.Fatal(w.Code, w.Body.String(), err)
	}
	body = fmt.Sprintf(`{"character_id":%d,"currency":"im","points":15,"idempotency_key":"web-gold-3"}`, ownID)
	if w := f.request(t, http.MethodPost, "/api/web/gold", body, cookie, login.CSRFToken); w.Code != http.StatusBadRequest {
		t.Fatal("non-multiple gold points", w.Code)
	}
	// Orders history: four completed orders, newest first.
	w = f.request(t, http.MethodGet, "/api/web/orders", "", cookie, "")
	var orders struct {
		Orders []store.WebOrder `json:"orders"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &orders); err != nil || w.Code != http.StatusOK ||
		len(orders.Orders) != 4 {
		t.Fatal(w.Code, w.Body.String(), err)
	}
	if orders.Orders[0].Kind != "gold" || orders.Orders[0].Gold != 100 ||
		orders.Orders[3].Kind != "item" || orders.Orders[3].Quantity != 10 ||
		orders.Orders[3].PointsCost != 20 || orders.Orders[3].ItemName != "Potion" {
		t.Fatal(orders.Orders)
	}
	// Another account sees none of these orders.
	otherCookie, _, _ := f.login(t, "giftee", "password")
	w = f.request(t, http.MethodGet, "/api/web/orders", "", otherCookie, "")
	if err := json.Unmarshal(w.Body.Bytes(), &orders); err != nil || len(orders.Orders) != 0 ||
		!strings.Contains(w.Body.String(), `"orders":[]`) {
		t.Fatal(w.Code, w.Body.String(), err)
	}
}

func TestWebLoginRateLimit(t *testing.T) {
	f := newWebFixture(t)
	// Short passwords fail validation before hashing, keeping this fast;
	// attempts still count toward the per-IP+account limit.
	for i := 0; i < webLoginLimitPerAccount; i++ {
		w := f.request(t, http.MethodPost, "/api/web/login",
			`{"username":"buyer","password":"x"}`, nil, "")
		if w.Code != http.StatusUnauthorized {
			t.Fatal(i, w.Code)
		}
	}
	w := f.request(t, http.MethodPost, "/api/web/login",
		`{"username":"buyer","password":"password"}`, nil, "")
	if w.Code != http.StatusTooManyRequests {
		t.Fatal("rate limit not enforced", w.Code, w.Body.String())
	}
	// A different account from the same IP is not locked out by that key.
	if _, _, w := f.login(t, "giftee", "password"); w.Code != http.StatusOK {
		t.Fatal("unrelated account rate limited", w.Code)
	}
}

func TestWebSPARoutes(t *testing.T) {
	f := newWebFixture(t)
	for _, path := range []string{"/register", "/login", "/account", "/shop"} {
		w := f.request(t, http.MethodGet, path, "", nil, "")
		if w.Code != http.StatusOK || !bytes.Contains(w.Body.Bytes(), []byte(`id="app"`)) {
			t.Fatal(path, w.Code)
		}
	}
}

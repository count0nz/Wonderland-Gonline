package admin

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"wonderland-gonline/internal/assets"
	"wonderland-gonline/internal/store"
)

// Public website account + Item Mall API. Unlike the administrator endpoints
// these authenticate with a per-account session cookie (HttpOnly, SameSite
// Lax) plus a per-session CSRF header on mutations. Prices always come from
// the server catalog (Server.MallEntries, the in-game mall filtering); the
// client only identifies a listing. Delivery is admin mail via the store's
// atomic web order path.

const (
	webSessionCookie = "wonderland_session"
	webCSRFHeader    = "X-CSRF-Token"

	webLoginLimitPerAccount = 10
	webLoginLimitPerIP      = 30
	webLoginWindow          = 5 * time.Minute
	webRecipientLimit       = 30
	webRecipientWindow      = time.Minute
	webOrderLimit           = 60
	webOrderWindow          = time.Minute
	webDispatchTimeout      = 5 * time.Second
)

// webRateLimiter is a small sliding-window limiter for the public endpoints.
// Keys are pruned on access and swept when the map grows, so attacker-chosen
// usernames cannot grow it without bound.
type webRateLimiter struct {
	mu   sync.Mutex
	hits map[string][]time.Time
	now  func() time.Time
}

func newWebRateLimiter() *webRateLimiter {
	return &webRateLimiter{hits: map[string][]time.Time{}, now: time.Now}
}

// allow records an attempt and reports whether it is within limit per window.
func (l *webRateLimiter) allow(key string, limit int, window time.Duration) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if len(l.hits) > 4096 {
		for k, times := range l.hits {
			if len(times) == 0 || now.Sub(times[len(times)-1]) > webLoginWindow {
				delete(l.hits, k)
			}
		}
	}
	cutoff := now.Add(-window)
	times := l.hits[key]
	kept := times[:0]
	for _, at := range times {
		if at.After(cutoff) {
			kept = append(kept, at)
		}
	}
	if len(kept) >= limit {
		l.hits[key] = kept
		return false
	}
	l.hits[key] = append(kept, now)
	return true
}

func (a *API) webLimiter() *webRateLimiter {
	a.webOnce.Do(func() {
		if a.webLimits == nil {
			a.webLimits = newWebRateLimiter()
		}
	})
	return a.webLimits
}

func webClientIP(r *http.Request) string {
	// RemoteAddr only: no trusted-proxy configuration exists, so forwarding
	// headers would be attacker-controlled on a directly exposed port.
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

type webAccountResponse struct {
	Username   string               `json:"username"`
	IM         int64                `json:"im"`
	IMBonus    int64                `json:"im_bonus"`
	Characters []store.WebCharacter `json:"characters"`
	CSRFToken  string               `json:"csrf_token"`
}

func webAccountReply(info store.WebSessionInfo) webAccountResponse {
	characters := info.Characters
	if characters == nil {
		characters = []store.WebCharacter{}
	}
	return webAccountResponse{
		Username: info.Username, IM: info.IM, IMBonus: info.IMBonus,
		Characters: characters, CSRFToken: info.CSRFToken,
	}
}

func (a *API) setWebSessionCookie(w http.ResponseWriter, r *http.Request, token string) {
	http.SetCookie(w, &http.Cookie{
		Name: webSessionCookie, Value: token, Path: "/",
		HttpOnly: true, SameSite: http.SameSiteLaxMode,
		// Secure only on HTTPS so LAN HTTP deployments keep working.
		Secure: r.TLS != nil,
		MaxAge: int(store.WebSessionAbsoluteTTL / time.Second),
	})
}

func (a *API) clearWebSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name: webSessionCookie, Value: "", Path: "/",
		HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: r.TLS != nil, MaxAge: -1,
	})
}

// webAuth resolves the session cookie. With csrf set, the X-CSRF-Token header
// must match the session's token. It writes the failure response itself.
func (a *API) webAuth(w http.ResponseWriter, r *http.Request, csrf bool) (store.WebSessionInfo, bool) {
	cookie, err := r.Cookie(webSessionCookie)
	if err != nil || cookie.Value == "" {
		fail(w, http.StatusUnauthorized, "not signed in")
		return store.WebSessionInfo{}, false
	}
	info, err := a.Server.Store.WebSession(r.Context(), cookie.Value)
	if errors.Is(err, store.ErrWebSession) {
		fail(w, http.StatusUnauthorized, "not signed in")
		return store.WebSessionInfo{}, false
	}
	if err != nil {
		a.Server.Log.Error("web session lookup failed", "error", err)
		fail(w, http.StatusInternalServerError, "could not load account")
		return store.WebSessionInfo{}, false
	}
	if csrf {
		provided := r.Header.Get(webCSRFHeader)
		if subtle.ConstantTimeCompare([]byte(provided), []byte(info.CSRFToken)) != 1 {
			fail(w, http.StatusForbidden, "invalid CSRF token")
			return store.WebSessionInfo{}, false
		}
	}
	return info, true
}

func (a *API) webLogin(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if decode(w, r, &in) != nil {
		fail(w, http.StatusBadRequest, "invalid request")
		return
	}
	limiter := a.webLimiter()
	ip := webClientIP(r)
	username := strings.ToLower(strings.TrimSpace(in.Username))
	if len(username) > 64 {
		username = username[:64]
	}
	if !limiter.allow("login-ip:"+ip, webLoginLimitPerIP, webLoginWindow) ||
		!limiter.allow("login:"+ip+"\x00"+username, webLoginLimitPerAccount, webLoginWindow) {
		fail(w, http.StatusTooManyRequests, "too many login attempts; try again later")
		return
	}
	// Password verification is deliberately expensive; bound concurrency the
	// same way registration does.
	select {
	case a.authSlots <- struct{}{}:
		defer func() { <-a.authSlots }()
	default:
		fail(w, http.StatusTooManyRequests, "login is busy")
		return
	}
	account, err := a.Server.Store.Authenticate(r.Context(), in.Username, in.Password)
	if errors.Is(err, store.ErrCredentials) {
		fail(w, http.StatusUnauthorized, "invalid username or password")
		return
	}
	if err != nil {
		a.Server.Log.Error("web login failed", "error", err)
		fail(w, http.StatusInternalServerError, "login failed")
		return
	}
	token, info, err := a.Server.Store.CreateWebSession(r.Context(), account.ID)
	if errors.Is(err, store.ErrCredentials) {
		fail(w, http.StatusUnauthorized, "invalid username or password")
		return
	}
	if err != nil {
		a.Server.Log.Error("web session creation failed", "error", err)
		fail(w, http.StatusInternalServerError, "login failed")
		return
	}
	a.setWebSessionCookie(w, r, token)
	reply(w, http.StatusOK, webAccountReply(info))
}

func (a *API) webLogout(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.webAuth(w, r, true); !ok {
		return
	}
	if cookie, err := r.Cookie(webSessionCookie); err == nil {
		if err := a.Server.Store.DeleteWebSession(r.Context(), cookie.Value); err != nil {
			a.Server.Log.Error("web logout failed", "error", err)
			fail(w, http.StatusInternalServerError, "logout failed")
			return
		}
	}
	a.clearWebSessionCookie(w, r)
	reply(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *API) webMe(w http.ResponseWriter, r *http.Request) {
	info, ok := a.webAuth(w, r, false)
	if !ok {
		return
	}
	reply(w, http.StatusOK, webAccountReply(info))
}

type webMallItem struct {
	ItemID        uint16 `json:"item_id"`
	Name          string `json:"name"`
	Category      string `json:"category"`
	CategoryID    int    `json:"category_id"`
	PointCost     int    `json:"point_cost"`
	Count         int    `json:"count"`
	Order         int    `json:"order"`
	Hot           bool   `json:"hot"`
	New           bool   `json:"new"`
	Limited       bool   `json:"limited"`
	Badge         int    `json:"badge"`
	OriginalPrice int    `json:"original_price"`
	Discount      int    `json:"discount"`
}

func (a *API) webMall(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.webAuth(w, r, false); !ok {
		return
	}
	currency := r.URL.Query().Get("currency")
	if currency != "points" && currency != "bonus" {
		fail(w, http.StatusBadRequest, "currency must be points or bonus")
		return
	}
	entries := a.Server.MallEntries(currency == "bonus")
	snapshot := a.Server.AssetSnapshot()
	items := make([]webMallItem, 0, len(entries))
	for _, entry := range entries {
		name := strings.TrimSpace(entry.Name)
		if name == "" {
			if def, known := snapshot.Items[entry.ID]; known {
				name = strings.TrimSpace(def.Name)
			}
		}
		if name == "" {
			name = fmt.Sprintf("Item #%d", entry.ID)
		}
		items = append(items, webMallItem{
			ItemID: entry.ID, Name: name, Category: entry.Category,
			CategoryID: a.Server.MallEntryCategory(entry),
			PointCost:  entry.Cost, Count: int(entry.Count),
			Order: a.Server.MallEntryOrder(entry),
			Hot:   entry.Hot > 0, New: entry.New > 0, Limited: entry.Limited > 0,
			Badge: entry.Badge, OriginalPrice: entry.OriginalPrice,
			Discount: entry.Discount,
		})
	}
	reply(w, http.StatusOK, map[string]any{"items": items})
}

func (a *API) webRecipient(w http.ResponseWriter, r *http.Request) {
	info, ok := a.webAuth(w, r, false)
	if !ok {
		return
	}
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	if name == "" {
		fail(w, http.StatusBadRequest, "name is required")
		return
	}
	if !a.webLimiter().allow("recipient:"+strconv.FormatUint(uint64(info.AccountID), 10),
		webRecipientLimit, webRecipientWindow) {
		fail(w, http.StatusTooManyRequests, "too many recipient lookups; try again later")
		return
	}
	recipient, err := a.Server.Store.ResolveWebRecipient(r.Context(), name)
	if err != nil {
		a.webRecipientError(w, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{
		"character_name": recipient.CharacterName, "level": recipient.Level,
	})
}

// webRecipientError maps recipient resolution failures without revealing
// account details: names only for the multi-character ambiguity.
func (a *API) webRecipientError(w http.ResponseWriter, err error) bool {
	var ambiguous *store.AmbiguousRecipientError
	switch {
	case errors.As(err, &ambiguous):
		reply(w, http.StatusConflict, map[string]any{
			"error":      "account has multiple characters; use a character name",
			"characters": ambiguous.Characters,
		})
	case errors.Is(err, store.ErrRecipientNotFound):
		fail(w, http.StatusNotFound, "recipient not found")
	default:
		return false
	}
	return true
}

type webRecipientInput struct {
	CharacterID   *uint32 `json:"character_id"`
	RecipientName *string `json:"recipient_name"`
}

// recipient validates exactly one destination: an own character_id or a gift
// recipient_name. Ownership itself is enforced inside the store transaction.
func (in webRecipientInput) recipient() (uint32, string, bool) {
	own := in.CharacterID != nil && *in.CharacterID != 0
	gift := ""
	if in.RecipientName != nil {
		gift = strings.TrimSpace(*in.RecipientName)
	}
	if own == (gift != "") {
		return 0, "", false
	}
	if own {
		return *in.CharacterID, "", true
	}
	return 0, gift, true
}

func (a *API) webOrderAllowed(w http.ResponseWriter, accountID uint32) bool {
	if !a.webLimiter().allow("order:"+strconv.FormatUint(uint64(accountID), 10),
		webOrderLimit, webOrderWindow) {
		fail(w, http.StatusTooManyRequests, "too many orders; try again later")
		return false
	}
	return true
}

// webOrderError maps store order failures to the contract's statuses.
func (a *API) webOrderError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrMallFunds):
		fail(w, http.StatusPaymentRequired, "insufficient points")
	case errors.Is(err, store.ErrWebOrder):
		fail(w, http.StatusBadRequest, "invalid order")
	case errors.Is(err, store.ErrCredentials):
		fail(w, http.StatusUnauthorized, "not signed in")
	case a.webRecipientError(w, err):
		// Already answered.
	default:
		a.Server.Log.Error("web order failed", "error", err)
		fail(w, http.StatusInternalServerError, "order failed")
	}
}

// webDispatch delivers committed mail to an online recipient. Failure never
// fails the purchase: login delivery covers it.
func (a *API) webDispatch(r *http.Request, result store.WebOrderResult) {
	if result.RecipientCharacterID == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), webDispatchTimeout)
	defer cancel()
	if err := a.Server.DispatchPendingAdminMail(ctx, result.RecipientCharacterID); err != nil {
		a.Server.Log.Warn("web order mail dispatch deferred",
			"order", result.OrderID, "character", result.RecipientCharacterID, "error", err)
	}
}

func (a *API) webPurchase(w http.ResponseWriter, r *http.Request) {
	info, ok := a.webAuth(w, r, true)
	if !ok {
		return
	}
	var in struct {
		webRecipientInput
		Currency       string `json:"currency"`
		ItemID         uint16 `json:"item_id"`
		CategoryID     *int   `json:"category_id"`
		Order          *int   `json:"order"`
		Quantity       *int   `json:"quantity"`
		IdempotencyKey string `json:"idempotency_key"`
	}
	if decode(w, r, &in) != nil {
		fail(w, http.StatusBadRequest, "invalid request")
		return
	}
	characterID, recipientName, valid := in.recipient()
	currency := in.Currency
	if currency == "im" {
		currency = "points"
	}
	quantity := 1
	if in.Quantity != nil {
		quantity = *in.Quantity
	}
	if !valid || (currency != "points" && currency != "bonus") ||
		in.ItemID == 0 || quantity < 1 || quantity > store.WebPurchaseMaxQuantity ||
		in.IdempotencyKey == "" {
		fail(w, http.StatusBadRequest, "invalid order")
		return
	}
	if !a.webOrderAllowed(w, info.AccountID) {
		return
	}
	// Server-side pricing only: identify the listing in the same filtered
	// catalog the in-game mall sells from. Category/order disambiguate
	// duplicate item listings; when omitted, the first listing wins.
	var listing *assets.MallItem
	for _, entry := range a.Server.MallEntries(currency == "bonus") {
		if entry.ID != in.ItemID {
			continue
		}
		if in.CategoryID != nil && a.Server.MallEntryCategory(entry) != *in.CategoryID {
			continue
		}
		if in.Order != nil && a.Server.MallEntryOrder(entry) != *in.Order {
			continue
		}
		found := entry
		listing = &found
		break
	}
	if listing == nil {
		fail(w, http.StatusBadRequest, "item is not available")
		return
	}
	name := strings.TrimSpace(listing.Name)
	if name == "" {
		if def, known := a.Server.AssetSnapshot().Items[in.ItemID]; known {
			name = strings.TrimSpace(def.Name)
		}
	}
	result, err := a.Server.Store.WebPurchase(r.Context(), store.WebPurchaseRequest{
		AccountID: info.AccountID, CharacterID: characterID,
		RecipientName: recipientName, Currency: currency,
		ItemID: in.ItemID, ItemName: name,
		ListingCount: int(listing.Count), UnitCost: int64(listing.Cost),
		Quantity: quantity, IdempotencyKey: in.IdempotencyKey,
	})
	if err != nil {
		a.webOrderError(w, err)
		return
	}
	a.webDispatch(r, result)
	reply(w, http.StatusOK, map[string]any{
		"order_id":                 result.OrderID,
		"recipient_character_name": result.RecipientCharacterName,
		"im":                       result.IM, "im_bonus": result.IMBonus,
	})
}

func (a *API) webGold(w http.ResponseWriter, r *http.Request) {
	info, ok := a.webAuth(w, r, true)
	if !ok {
		return
	}
	var in struct {
		webRecipientInput
		Currency       string `json:"currency"`
		Points         *int64 `json:"points"`
		IdempotencyKey string `json:"idempotency_key"`
	}
	if decode(w, r, &in) != nil {
		fail(w, http.StatusBadRequest, "invalid request")
		return
	}
	characterID, recipientName, valid := in.recipient()
	currency := in.Currency
	if currency == "points" {
		currency = "im"
	}
	if !valid || (currency != "im" && currency != "bonus") ||
		in.Points == nil || in.IdempotencyKey == "" {
		fail(w, http.StatusBadRequest, "invalid order")
		return
	}
	if !a.webOrderAllowed(w, info.AccountID) {
		return
	}
	result, err := a.Server.Store.WebGoldPurchase(r.Context(), store.WebGoldRequest{
		AccountID: info.AccountID, CharacterID: characterID,
		RecipientName: recipientName, Currency: currency,
		Points: *in.Points, IdempotencyKey: in.IdempotencyKey,
	})
	if err != nil {
		a.webOrderError(w, err)
		return
	}
	a.webDispatch(r, result)
	reply(w, http.StatusOK, map[string]any{
		"order_id":                 result.OrderID,
		"recipient_character_name": result.RecipientCharacterName,
		"gold":                     result.Gold, "im": result.IM, "im_bonus": result.IMBonus,
	})
}

func (a *API) webOrders(w http.ResponseWriter, r *http.Request) {
	info, ok := a.webAuth(w, r, false)
	if !ok {
		return
	}
	limit := 0
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 {
			fail(w, http.StatusBadRequest, "invalid limit")
			return
		}
		limit = parsed
	}
	orders, err := a.Server.Store.WebOrders(r.Context(), info.AccountID, limit)
	if err != nil {
		a.Server.Log.Error("web orders lookup failed", "error", err)
		fail(w, http.StatusInternalServerError, "could not load orders")
		return
	}
	if orders == nil {
		orders = []store.WebOrder{}
	}
	reply(w, http.StatusOK, map[string]any{"orders": orders})
}

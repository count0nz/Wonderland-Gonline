package store

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"wonderland-gonline/internal/game"
)

// Web account sessions and Item Mall orders for the public website. Balances
// are only ever granted by an administrator (AdjustMallBalance); the website
// spends them and delivers through admin_mail, exactly like a GM gift, so a
// purchase commits debit + mail + order + audit in one transaction and the
// recipient claims it in game (immediately when online and idle, otherwise
// on login).

const (
	// WebSessionTokenBytes is the entropy of the opaque session cookie value.
	// Only its SHA-256 hash is stored.
	WebSessionTokenBytes = 32
	// WebGoldPointsUnit points (IM or bonus) buy WebGoldPerUnit gold:
	// 10 points = 100 gold for both currencies. These are compiled policy,
	// not a settings row: the admin settings endpoint rejects unknown keys,
	// so a seeded row would break its load/save round-trip, and the website
	// advertises this fixed rate.
	WebGoldPointsUnit = 10
	WebGoldPerUnit    = 100
	// WebPurchaseMaxQuantity bounds listings per order (and therefore the
	// admin_mail rows one order can create, including zero-cost listings).
	WebPurchaseMaxQuantity = 100

	WebSessionAbsoluteTTL   = 7 * 24 * time.Hour
	webSessionIdleTTL       = 24 * time.Hour
	webSessionTouchInterval = 5 * time.Minute
	webSessionMaxPerAccount = 10
	webMailMaxItemsPerRow   = 255 // admin_mail.count is one byte on the wire.
	webIdempotencyKeyMax    = 128
	webRecipientNameMax     = 64
	webOrderNameMaxRunes    = 100
	webOrderListDefault     = 50
	webOrderListMax         = 100
)

var (
	ErrWebSession        = errors.New("web session is invalid or expired")
	ErrRecipientNotFound = errors.New("recipient not found")
	ErrWebOrder          = errors.New("invalid web order")
)

// AmbiguousRecipientError reports that an account username matched an account
// with several characters. It carries character names only, never account or
// contact details.
type AmbiguousRecipientError struct {
	Characters []string
}

func (e *AmbiguousRecipientError) Error() string {
	return "account has multiple characters; use a character name"
}

// WebCharacter is the website's view of one character.
type WebCharacter struct {
	ID    uint32 `json:"id"`
	Name  string `json:"name"`
	Level int    `json:"level"`
	Gold  uint32 `json:"gold"`
}

// WebSessionInfo is the authenticated website account snapshot. CSRFToken is
// derived from the session token (HMAC), so it is stable for the life of the
// session and never stored.
type WebSessionInfo struct {
	AccountID  uint32
	Username   string
	IM         int64
	IMBonus    int64
	Characters []WebCharacter
	CSRFToken  string
}

// WebRecipient is a resolved gift destination. It deliberately exposes only
// the character identity the sender needs to confirm.
type WebRecipient struct {
	CharacterID   uint32
	CharacterName string
	Level         int
}

// WebOrder is one completed website purchase, as listed in order history.
// Quantity is the total items delivered for item orders (listing count times
// listings bought) and zero for gold orders.
type WebOrder struct {
	ID                     uint64 `json:"id"`
	Kind                   string `json:"kind"`
	Currency               string `json:"currency"`
	ItemID                 uint16 `json:"item_id"`
	ItemName               string `json:"item_name"`
	Quantity               int    `json:"quantity"`
	PointsCost             int64  `json:"points_cost"`
	Gold                   uint32 `json:"gold"`
	RecipientCharacterName string `json:"recipient_character_name"`
	CreatedAt              string `json:"created_at"`
}

// WebOrderResult is the outcome of a purchase, including an idempotent replay
// of an earlier identical key (Replayed, with current balances).
type WebOrderResult struct {
	OrderID                uint64
	RecipientCharacterID   uint32
	RecipientCharacterName string
	Gold                   uint32
	IM                     int64
	IMBonus                int64
	Replayed               bool
}

type webSessionRow struct {
	TokenHash  string `gorm:"primaryKey"`
	AccountID  uint32
	CreatedAt  int64
	ExpiresAt  int64
	LastSeenAt int64
}

func (webSessionRow) TableName() string { return "web_sessions" }

type webOrderRow struct {
	ID                     uint64 `gorm:"primaryKey"`
	AccountID              uint32
	CharacterID            *uint32
	RecipientCharacterName string
	Kind                   string
	Currency               string
	ItemID                 uint16
	ItemName               string
	Quantity               int
	PointsCost             int64
	Gold                   uint32
	IdempotencyKey         string
	CreatedAt              string `gorm:"autoCreateTime:false"`
}

func (webOrderRow) TableName() string { return "web_orders" }

func (r webOrderRow) order() WebOrder {
	return WebOrder{
		ID: r.ID, Kind: r.Kind, Currency: r.Currency, ItemID: r.ItemID,
		ItemName: r.ItemName, Quantity: r.Quantity, PointsCost: r.PointsCost,
		Gold: r.Gold, RecipientCharacterName: r.RecipientCharacterName,
		CreatedAt: r.CreatedAt,
	}
}

func webTokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// webCSRFToken derives the per-session CSRF token from the raw session token.
// A cross-site attacker can read neither the HttpOnly cookie nor the /me
// response, so derivation does not weaken the check, and no CSRF secret needs
// storage or rotation (which would break parallel tabs).
func webCSRFToken(token string) (string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(raw) != WebSessionTokenBytes {
		return "", ErrWebSession
	}
	mac := hmac.New(sha256.New, raw)
	mac.Write([]byte("wonderland-gonline web csrf v1"))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil)), nil
}

func webCharacters(tx *gorm.DB, accountID uint32) ([]WebCharacter, error) {
	characters := []WebCharacter{}
	err := tx.Raw(`SELECT c.id AS id, c.name AS name,
		COALESCE(cs.level, 0) AS level, COALESCE(cs.gold, 0) AS gold
		FROM characters c
		LEFT JOIN character_state cs ON cs.character_id = c.id
		WHERE c.account_id = ? ORDER BY c.slot`, accountID).Scan(&characters).Error
	return characters, err
}

func webSessionInfo(tx *gorm.DB, account accountRow, csrf string) (WebSessionInfo, error) {
	characters, err := webCharacters(tx, account.ID)
	if err != nil {
		return WebSessionInfo{}, err
	}
	return WebSessionInfo{
		AccountID: account.ID, Username: account.Username,
		IM: account.IM, IMBonus: account.IMBonus,
		Characters: characters, CSRFToken: csrf,
	}, nil
}

// CreateWebSession starts a website session for an authenticated, unbanned
// account and returns the cookie value plus the account snapshot.
func (s *Store) CreateWebSession(ctx context.Context, accountID uint32) (string, WebSessionInfo, error) {
	raw := make([]byte, WebSessionTokenBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", WebSessionInfo{}, err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	csrf, err := webCSRFToken(token)
	if err != nil {
		return "", WebSessionInfo{}, err
	}
	now := time.Now().UTC()
	var info WebSessionInfo
	err = s.transaction(ctx, func(tx *gorm.DB) error {
		var account accountRow
		if err := tx.Where(map[string]any{"id": accountID}).Take(&account).Error; err != nil {
			return err
		}
		if account.Banned {
			return ErrCredentials
		}
		// Prune this account's dead sessions, then cap live ones so a stolen
		// password cannot accumulate unbounded sessions.
		if err := tx.Where("account_id = ? AND (expires_at <= ? OR last_seen_at <= ?)",
			accountID, now.Unix(), now.Add(-webSessionIdleTTL).Unix()).
			Delete(&webSessionRow{}).Error; err != nil {
			return err
		}
		row := webSessionRow{
			TokenHash: webTokenHash(token), AccountID: accountID,
			CreatedAt: now.Unix(), ExpiresAt: now.Add(WebSessionAbsoluteTTL).Unix(),
			LastSeenAt: now.Unix(),
		}
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
		var count int64
		if err := tx.Model(&webSessionRow{}).Where(map[string]any{"account_id": accountID}).Count(&count).Error; err != nil {
			return err
		}
		if excess := count - webSessionMaxPerAccount; excess > 0 {
			var oldest []webSessionRow
			if err := tx.Select("token_hash").Where(map[string]any{"account_id": accountID}).
				Order("created_at ASC, token_hash ASC").Limit(int(excess)).Find(&oldest).Error; err != nil {
				return err
			}
			for _, stale := range oldest {
				if err := tx.Where(map[string]any{"token_hash": stale.TokenHash}).Delete(&webSessionRow{}).Error; err != nil {
					return err
				}
			}
		}
		var err error
		info, err = webSessionInfo(tx, account, csrf)
		return err
	})
	if err != nil {
		return "", WebSessionInfo{}, err
	}
	return token, info, nil
}

// WebSession validates a cookie value against absolute and idle expiry and
// the account's ban state, returning the fresh account snapshot. Expired or
// banned sessions are deleted. ErrWebSession covers every rejection so the
// handler can answer a generic 401.
func (s *Store) WebSession(ctx context.Context, token string) (WebSessionInfo, error) {
	csrf, err := webCSRFToken(token)
	if err != nil {
		return WebSessionInfo{}, err
	}
	now := time.Now().UTC()
	var info WebSessionInfo
	rejected := false
	err = s.transaction(ctx, func(tx *gorm.DB) error {
		var row webSessionRow
		if err := tx.Where(map[string]any{"token_hash": webTokenHash(token)}).Take(&row).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				rejected = true
				return nil
			}
			return err
		}
		// Delete and commit before reporting rejection; returning the
		// sentinel from the transaction would roll the deletion back.
		reject := func() error {
			rejected = true
			return tx.Where(map[string]any{"token_hash": row.TokenHash}).Delete(&webSessionRow{}).Error
		}
		if now.Unix() >= row.ExpiresAt || now.Unix()-row.LastSeenAt > int64(webSessionIdleTTL/time.Second) {
			return reject()
		}
		var account accountRow
		if err := tx.Where(map[string]any{"id": row.AccountID}).Take(&account).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return reject()
			}
			return err
		}
		if account.Banned {
			return reject()
		}
		if now.Unix()-row.LastSeenAt >= int64(webSessionTouchInterval/time.Second) {
			if err := tx.Model(&webSessionRow{}).Where(map[string]any{"token_hash": row.TokenHash}).
				Update("last_seen_at", now.Unix()).Error; err != nil {
				return err
			}
		}
		var err error
		info, err = webSessionInfo(tx, account, csrf)
		return err
	})
	if err != nil {
		return WebSessionInfo{}, err
	}
	if rejected {
		return WebSessionInfo{}, ErrWebSession
	}
	return info, nil
}

// DeleteWebSession revokes one session (logout). Unknown tokens are a no-op.
func (s *Store) DeleteWebSession(ctx context.Context, token string) error {
	if _, err := webCSRFToken(token); err != nil {
		return nil
	}
	return s.orm.WithContext(ctx).Where(map[string]any{"token_hash": webTokenHash(token)}).
		Delete(&webSessionRow{}).Error
}

// RevokeWebSessions deletes every website session for an account. Ban and
// password-reset hooks call the transaction-local form directly.
func (s *Store) RevokeWebSessions(ctx context.Context, accountID uint32) error {
	return s.orm.WithContext(ctx).Where(map[string]any{"account_id": accountID}).
		Delete(&webSessionRow{}).Error
}

func revokeWebSessions(tx *gorm.DB, accountID uint32) error {
	return tx.Where(map[string]any{"account_id": accountID}).Delete(&webSessionRow{}).Error
}

type webRecipientRow struct {
	ID    uint32
	Name  string
	Level int
}

func (r webRecipientRow) recipient() WebRecipient {
	return WebRecipient{CharacterID: r.ID, CharacterName: r.Name, Level: r.Level}
}

// resolveRecipientTx matches an exact character name first, then an account
// username (its sole character, or an ambiguity listing character names).
func resolveRecipientTx(tx *gorm.DB, name string) (WebRecipient, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > webRecipientNameMax {
		return WebRecipient{}, ErrRecipientNotFound
	}
	var rows []webRecipientRow
	err := tx.Raw(`SELECT c.id AS id, c.name AS name, COALESCE(cs.level, 0) AS level
		FROM characters c
		LEFT JOIN character_state cs ON cs.character_id = c.id
		WHERE c.name COLLATE NOCASE = ?`, name).Scan(&rows).Error
	if err != nil {
		return WebRecipient{}, err
	}
	if len(rows) == 1 {
		return rows[0].recipient(), nil
	}
	var account accountRow
	err = tx.Select("id").Where("username COLLATE NOCASE = ?", name).Take(&account).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return WebRecipient{}, ErrRecipientNotFound
	}
	if err != nil {
		return WebRecipient{}, err
	}
	rows = nil
	err = tx.Raw(`SELECT c.id AS id, c.name AS name, COALESCE(cs.level, 0) AS level
		FROM characters c
		LEFT JOIN character_state cs ON cs.character_id = c.id
		WHERE c.account_id = ? ORDER BY c.slot`, account.ID).Scan(&rows).Error
	if err != nil {
		return WebRecipient{}, err
	}
	switch len(rows) {
	case 0:
		return WebRecipient{}, ErrRecipientNotFound
	case 1:
		return rows[0].recipient(), nil
	default:
		names := make([]string, len(rows))
		for i, row := range rows {
			names[i] = row.Name
		}
		return WebRecipient{}, &AmbiguousRecipientError{Characters: names}
	}
}

// ResolveWebRecipient resolves a gift destination by character name or
// account username, revealing only the character name and level.
func (s *Store) ResolveWebRecipient(ctx context.Context, name string) (WebRecipient, error) {
	var recipient WebRecipient
	err := s.transaction(ctx, func(tx *gorm.DB) error {
		var err error
		recipient, err = resolveRecipientTx(tx, name)
		return err
	})
	return recipient, err
}

func validIdempotencyKey(key string) bool {
	if key == "" || len(key) > webIdempotencyKeyMax {
		return false
	}
	for _, b := range []byte(key) {
		if b < 33 || b > 126 {
			return false
		}
	}
	return true
}

type webOrderInput struct {
	accountID      uint32
	characterID    uint32 // own character; zero when recipientName is a gift
	recipientName  string
	kind           string // "item" or "gold"
	currency       string // "points"/"bonus" for items, "im"/"bonus" for gold
	bonus          bool
	itemID         uint16
	itemName       string
	quantity       int // total items delivered; zero for gold
	pointsCost     int64
	gold           uint32
	idempotencyKey string
}

// executeWebOrder is the single atomic purchase path: replay check, recipient
// resolution, conditional debit, order row, admin_mail delivery rows and the
// audit entry commit or roll back together.
func (s *Store) executeWebOrder(ctx context.Context, in webOrderInput) (WebOrderResult, error) {
	if in.accountID == 0 || !validIdempotencyKey(in.idempotencyKey) ||
		(in.characterID == 0) == (strings.TrimSpace(in.recipientName) == "") ||
		in.pointsCost < 0 || in.pointsCost > game.MaxMallPoints {
		return WebOrderResult{}, ErrWebOrder
	}
	var result WebOrderResult
	err := s.transaction(ctx, func(tx *gorm.DB) error {
		var account accountRow
		if err := tx.Where(map[string]any{"id": in.accountID}).Take(&account).Error; err != nil {
			return err
		}
		if account.Banned {
			return ErrCredentials
		}
		var existing webOrderRow
		err := tx.Where(map[string]any{"account_id": in.accountID, "idempotency_key": in.idempotencyKey}).
			Take(&existing).Error
		if err == nil {
			result = WebOrderResult{
				OrderID: existing.ID, RecipientCharacterName: existing.RecipientCharacterName,
				Gold: existing.Gold, IM: account.IM, IMBonus: account.IMBonus, Replayed: true,
			}
			if existing.CharacterID != nil {
				result.RecipientCharacterID = *existing.CharacterID
			}
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}

		var recipient WebRecipient
		if in.characterID != 0 {
			var rows []webRecipientRow
			if err := tx.Raw(`SELECT c.id AS id, c.name AS name, COALESCE(cs.level, 0) AS level
				FROM characters c
				LEFT JOIN character_state cs ON cs.character_id = c.id
				WHERE c.id = ? AND c.account_id = ?`, in.characterID, in.accountID).Scan(&rows).Error; err != nil {
				return err
			}
			if len(rows) != 1 {
				return ErrRecipientNotFound
			}
			recipient = rows[0].recipient()
		} else {
			var err error
			recipient, err = resolveRecipientTx(tx, in.recipientName)
			if err != nil {
				return err
			}
		}

		// Conditional debit: the balance check and deduction are one statement,
		// so concurrent orders cannot overspend even across processes.
		column := "im"
		if in.bonus {
			column = "im_bonus"
		}
		debit := tx.Exec("UPDATE accounts SET "+column+" = "+column+" - ? WHERE id = ? AND "+column+" >= ?",
			in.pointsCost, in.accountID, in.pointsCost)
		if debit.Error != nil {
			return debit.Error
		}
		if debit.RowsAffected != 1 {
			return ErrMallFunds
		}
		var balances accountRow
		if err := tx.Select("im", "im_bonus").Where(map[string]any{"id": in.accountID}).Take(&balances).Error; err != nil {
			return err
		}

		recipientID := recipient.CharacterID
		order := webOrderRow{
			AccountID: in.accountID, CharacterID: &recipientID,
			RecipientCharacterName: recipient.CharacterName,
			Kind:                   in.kind, Currency: in.currency, ItemID: in.itemID,
			ItemName: in.itemName, Quantity: in.quantity,
			PointsCost: in.pointsCost, Gold: in.gold,
			IdempotencyKey: in.idempotencyKey,
			CreatedAt:      time.Now().UTC().Format(time.RFC3339),
		}
		if err := tx.Create(&order).Error; err != nil {
			return err
		}

		now := time.Now().UTC().UnixMilli()
		mail := func(gold uint32, itemID uint16, count byte, subject, body string) error {
			return tx.Create(&AdminMail{
				ReceiverID: recipient.CharacterID, Subject: subject, Body: body,
				Gold: gold, ItemID: itemID, Count: count, At: now,
			}).Error
		}
		if in.kind == "gold" {
			body := fmt.Sprintf("Your gold purchase (order #%d) is attached to this mail.", order.ID)
			if err := mail(in.gold, 0, 0, "Item Mall gold delivery", body); err != nil {
				return err
			}
		} else {
			body := fmt.Sprintf("Your Item Mall order #%d is attached to this mail.", order.ID)
			for remaining := in.quantity; remaining > 0; {
				count := min(remaining, webMailMaxItemsPerRow)
				if err := mail(0, in.itemID, byte(count), "Item Mall delivery", body); err != nil {
					return err
				}
				remaining -= count
			}
		}

		subject, err := json.Marshal(struct {
			Actor                  string `json:"actor"`
			OrderID                uint64 `json:"order_id"`
			RecipientCharacterID   uint32 `json:"recipient_character_id"`
			RecipientCharacterName string `json:"recipient_character_name"`
			Currency               string `json:"currency"`
			PointsCost             int64  `json:"points_cost"`
			ItemID                 uint16 `json:"item_id,omitempty"`
			Quantity               int    `json:"quantity,omitempty"`
			Gold                   uint32 `json:"gold,omitempty"`
		}{
			Actor: "web:" + account.Username, OrderID: order.ID,
			RecipientCharacterID:   recipient.CharacterID,
			RecipientCharacterName: recipient.CharacterName,
			Currency:               in.currency, PointsCost: in.pointsCost,
			ItemID: in.itemID, Quantity: in.quantity, Gold: in.gold,
		})
		if err != nil {
			return fmt.Errorf("web order audit: %w", err)
		}
		action := "web_purchase"
		if in.kind == "gold" {
			action = "web_gold_purchase"
		}
		if err := tx.Create(&auditRow{
			At: time.Now().UTC().Format(time.RFC3339), Action: action, Subject: string(subject),
		}).Error; err != nil {
			return err
		}

		result = WebOrderResult{
			OrderID: order.ID, RecipientCharacterID: recipient.CharacterID,
			RecipientCharacterName: recipient.CharacterName, Gold: in.gold,
			IM: balances.IM, IMBonus: balances.IMBonus,
		}
		return nil
	})
	if err != nil {
		return WebOrderResult{}, err
	}
	return result, nil
}

// WebPurchaseRequest is a priced Item Mall listing. UnitCost, ListingCount
// and ItemName must come from the server catalog, never the client.
type WebPurchaseRequest struct {
	AccountID      uint32
	CharacterID    uint32 // own character, or zero with RecipientName for a gift
	RecipientName  string
	Currency       string // "points" or "bonus"
	ItemID         uint16
	ItemName       string
	ListingCount   int
	UnitCost       int64
	Quantity       int // listings bought
	IdempotencyKey string
}

// WebPurchase buys a mall listing for an own character or a gift recipient.
func (s *Store) WebPurchase(ctx context.Context, req WebPurchaseRequest) (WebOrderResult, error) {
	if req.Currency != "points" && req.Currency != "bonus" ||
		req.ItemID == 0 || req.ListingCount < 1 || req.ListingCount > webMailMaxItemsPerRow ||
		req.UnitCost < 0 || req.UnitCost > game.MaxMallPoints ||
		req.Quantity < 1 || req.Quantity > WebPurchaseMaxQuantity {
		return WebOrderResult{}, ErrWebOrder
	}
	name := strings.TrimSpace(req.ItemName)
	if name == "" {
		name = fmt.Sprintf("Item #%d", req.ItemID)
	}
	if runes := []rune(name); len(runes) > webOrderNameMaxRunes {
		name = string(runes[:webOrderNameMaxRunes])
	}
	return s.executeWebOrder(ctx, webOrderInput{
		accountID: req.AccountID, characterID: req.CharacterID,
		recipientName: req.RecipientName, kind: "item", currency: req.Currency,
		bonus: req.Currency == "bonus", itemID: req.ItemID, itemName: name,
		quantity:       req.ListingCount * req.Quantity,
		pointsCost:     req.UnitCost * int64(req.Quantity),
		idempotencyKey: req.IdempotencyKey,
	})
}

// WebGoldRequest exchanges points for gold at WebGoldPointsUnit points per
// WebGoldPerUnit gold, delivered by admin mail.
type WebGoldRequest struct {
	AccountID      uint32
	CharacterID    uint32
	RecipientName  string
	Currency       string // "im" or "bonus"
	Points         int64
	IdempotencyKey string
}

// WebGoldPurchase buys gold for an own character or a gift recipient. Points
// must be a positive multiple of WebGoldPointsUnit and the gold must fit one
// mail under the character gold cap.
func (s *Store) WebGoldPurchase(ctx context.Context, req WebGoldRequest) (WebOrderResult, error) {
	if req.Currency != "im" && req.Currency != "bonus" ||
		req.Points <= 0 || req.Points%WebGoldPointsUnit != 0 ||
		req.Points/WebGoldPointsUnit*WebGoldPerUnit > game.MaxGold {
		return WebOrderResult{}, ErrWebOrder
	}
	gold := uint32(req.Points / WebGoldPointsUnit * WebGoldPerUnit)
	return s.executeWebOrder(ctx, webOrderInput{
		accountID: req.AccountID, characterID: req.CharacterID,
		recipientName: req.RecipientName, kind: "gold", currency: req.Currency,
		bonus: req.Currency == "bonus", pointsCost: req.Points, gold: gold,
		idempotencyKey: req.IdempotencyKey,
	})
}

// WebOrders lists an account's website orders, newest first.
func (s *Store) WebOrders(ctx context.Context, accountID uint32, limit int) ([]WebOrder, error) {
	if limit <= 0 {
		limit = webOrderListDefault
	}
	limit = min(limit, webOrderListMax)
	var rows []webOrderRow
	err := s.orm.WithContext(ctx).Where(map[string]any{"account_id": accountID}).
		Order("id DESC").Limit(limit).Find(&rows).Error
	if err != nil {
		return nil, err
	}
	orders := make([]WebOrder, 0, len(rows))
	for _, row := range rows {
		orders = append(orders, row.order())
	}
	return orders, nil
}

package server

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"wonderland-gonline/internal/game"
	"wonderland-gonline/internal/protocol"
	serverwire "wonderland-gonline/internal/server/wire"
	"wonderland-gonline/internal/store"
)

func (s *Server) gmRedeemCode(ctx context.Context, c *Session, _ string, args []string) error {
	const usage = "Usage: /redeemcode <code> <itemID:count|-> <gold> <IM> [TTL]"
	if len(args) < 4 || len(args) > 5 {
		return s.chatFeedback(c, usage)
	}
	var reward store.RedeemReward
	if args[1] != "-" {
		parts := strings.Split(args[1], ":")
		if len(parts) != 2 {
			return s.chatFeedback(c, usage)
		}
		id, err := strconv.ParseUint(parts[0], 10, 16)
		count, countErr := strconv.ParseUint(parts[1], 10, 16)
		if err != nil || countErr != nil || id == 0 || count == 0 || count > uint64(game.BagSize*game.MaxItemStack) {
			return s.chatFeedback(c, usage)
		}
		definition, ok := s.Assets.Items[uint16(id)]
		if !ok || definition.StackLimit() == 0 {
			return s.chatFeedback(c, "Unknown reward item.")
		}
		reward.ItemID, reward.ItemCount = uint16(id), int(count)
	}
	gold, err := strconv.ParseUint(args[2], 10, 32)
	if err != nil || gold > game.MaxGold {
		return s.chatFeedback(c, usage)
	}
	im, err := strconv.ParseInt(args[3], 10, 64)
	if err != nil || im < 0 || im > game.MaxMallPoints {
		return s.chatFeedback(c, usage)
	}
	reward.Gold, reward.IM = uint32(gold), im
	var expires time.Time
	if len(args) == 5 && !strings.EqualFold(args[4], "never") {
		ttl, err := time.ParseDuration(args[4])
		if err != nil || ttl <= 0 || ttl > 10*365*24*time.Hour {
			return s.chatFeedback(c, usage)
		}
		expires = time.Now().Add(ttl)
	}
	if err := s.Store.CreateRedeemCode(ctx, c.account.ID, args[0], reward, expires); errors.Is(err, store.ErrRedeemCodeExists) {
		return s.chatFeedback(c, "That redemption code already exists.")
	} else if errors.Is(err, store.ErrRedeemCodeInvalid) || errors.Is(err, store.ErrRedeemReward) {
		return s.chatFeedback(c, usage)
	} else if err != nil {
		return err
	}
	return s.chatFeedback(c, "Redemption code created. Each character can redeem it once.")
}

func (s *Server) redeemCodeCommand(ctx context.Context, c *Session, p []byte) error {
	if len(p) < 3 || p[1] != protocol.RedeemCodeSubmit {
		return protocol.ErrMalformed
	}
	r := protocol.NewReader(p[2:])
	code := r.String()
	if r.Err() != nil || r.Remaining() != 0 {
		return protocol.ErrMalformed
	}
	result, err := s.Store.RedeemCode(ctx, store.CharacterRef{Account: c.account.ID, ID: c.character.ID}, code, func(character *game.Character, reward store.RedeemReward) ([]game.Addition, error) {
		if err := game.PreserveItemLocks(*c.character, character); err != nil {
			return nil, err
		}
		if reward.ItemID == 0 {
			return nil, nil
		}
		definition, ok := s.Assets.Items[reward.ItemID]
		if !ok {
			return nil, game.ErrInvalidItem
		}
		return character.Bag.Grant(game.Item{ID: reward.ItemID}, reward.ItemCount, definition.StackLimit(), s.Assets.Items)
	})
	switch {
	case errors.Is(err, store.ErrRedeemCodeInvalid):
		return c.send(serverwire.HeadBanner("Invalid redemption code."))
	case errors.Is(err, store.ErrRedeemCodeExpired):
		return c.send(serverwire.HeadBanner("This redemption code has expired."))
	case errors.Is(err, store.ErrRedeemCodeUsed):
		return c.send(serverwire.HeadBanner("This character has already redeemed that code."))
	case errors.Is(err, game.ErrInventoryFull), errors.Is(err, game.ErrInvalidItem), errors.Is(err, store.ErrRedeemReward):
		return c.send(serverwire.HeadBanner("Unable to deliver redemption rewards. No rewards were granted."))
	case err != nil:
		return err
	}
	s.adoptSavedCharacter(c, result.Character)
	c.account.IM, c.account.IMBonus = result.Balances.Points, result.Balances.Bonus
	if len(result.Additions) != 0 {
		if err := c.send(result.Character.Bag.AdditionPacket(result.Additions)); err != nil {
			return err
		}
	}
	if err := c.send(protocol.Builder{protocol.CommandGold, protocol.GoldBalance}.U32(result.Character.Gold)); err != nil {
		return err
	}
	if err := s.sendAll(c, serverwire.MallBalancePackets(result.Balances)); err != nil {
		return err
	}
	return c.send(serverwire.HeadBanner("Redemption successful."))
}

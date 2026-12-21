package server

import (
	"context"
	"fmt"
	"sort"

	"wonderland-gonline/internal/assets"
	"wonderland-gonline/internal/protocol"
)

const (
	tentManufactureCatalogOK          = protocol.TentManufactureCatalogOK
	tentManufactureCatalogUnavailable = protocol.TentManufactureCatalogUnavailable
)

func (s *Server) tentManufactureWithCatalogCommand(ctx context.Context, c *Session, p []byte) error {
	if len(p) >= 2 && p[1] == protocol.TentManufactureCatalogRequest {
		return s.tentManufactureCatalogCommand(ctx, c, p)
	}
	return s.tentManufactureCommand(ctx, c, p)
}

func (s *Server) tentManufactureCatalogCommand(ctx context.Context, c *Session, p []byte) error {
	if len(p) != 4 {
		return protocol.ErrMalformed
	}
	bench := uint16(p[2]) | uint16(p[3])<<8
	if bench == 0 || c.character == nil || !gmIdle(c) || c.tentOwner != c.character.ID {
		packet, err := tentManufactureCatalogPacket(bench, tentManufactureCatalogUnavailable, nil)
		if err != nil {
			return err
		}
		return c.send(packet)
	}

	tent, err := s.Store.Tent(ctx, c.character.ID)
	if err != nil {
		return err
	}
	index := int(bench) - 1
	if index < 0 || index >= len(tent.Items) || tent.Items[index].Floor != c.tentFloor {
		packet, err := tentManufactureCatalogPacket(bench, tentManufactureCatalogUnavailable, nil)
		if err != nil {
			return err
		}
		return c.send(packet)
	}

	tools := map[uint16]struct{}{tent.Items[index].ItemID: {}}
	for _, tool := range tent.Items[index].Tools {
		tools[tool.ItemID] = struct{}{}
	}
	formulas := make([]assets.ManufacturingFormula, 0)
	for _, formula := range s.Assets.Manufacturing {
		if formula.ToolID == 0 {
			continue
		}
		if _, ok := tools[formula.ToolID]; ok {
			formulas = append(formulas, formula)
		}
	}
	sort.Slice(formulas, func(i, j int) bool { return formulas[i].ID < formulas[j].ID })
	packet, err := tentManufactureCatalogPacket(bench, tentManufactureCatalogOK, formulas)
	if err != nil {
		return err
	}
	return c.send(packet)
}

func tentManufactureCatalogPacket(bench uint16, status byte, formulas []assets.ManufacturingFormula) ([]byte, error) {
	if len(formulas) > 0xffff {
		return nil, fmt.Errorf("manufacturing catalog has too many recipes: %d", len(formulas))
	}
	b := protocol.Builder{protocol.CommandTentManufacture, protocol.TentManufactureCatalogResponse}.
		U16(bench).U8(status).U16(uint16(len(formulas)))
	for _, formula := range formulas {
		inputCount := byte(0)
		for _, input := range formula.Inputs {
			if input.ItemID != 0 {
				inputCount++
			}
		}
		b = b.U16(formula.ID).U16(formula.Output.ItemID).U8(formula.Output.Count).
			U16(formula.PlanID).U32(formula.DurationSeconds).U8(inputCount)
		for _, input := range formula.Inputs {
			if input.ItemID != 0 {
				b = b.U16(input.ItemID).U8(input.Count)
			}
		}
	}
	if len(b) > protocol.MaxPayload {
		return nil, fmt.Errorf("manufacturing catalog exceeds protocol payload limit: %d", len(b))
	}
	return b, nil
}

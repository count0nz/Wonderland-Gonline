package server

import (
	"context"
	"testing"

	"wonderland-gonline/internal/assets"
	"wonderland-gonline/internal/game"
	"wonderland-gonline/internal/protocol"
	serverwire "wonderland-gonline/internal/server/wire"
	"wonderland-gonline/internal/store"
)

func TestNativeTentManufactureStartWithPlacementTail(t *testing.T) {
	s, c, wire := nativeManufactureFixture(t)
	ctx := context.Background()
	c.character.TentReturn = &game.Location{Map: 12000, X: 10, Y: 20}
	if err := s.commit(ctx, c, c.character.Clone()); err != nil {
		t.Fatal(err)
	}
	packet := []byte{64, 1, 1, 0, 12, 0, 1, 0, 0, 0, 0, 0, 0, 1, 10, 1, 0, 0, 0, 0, 0, 0, 0, 0}
	if err := s.dispatch(ctx, c, packet); err != nil {
		t.Fatal(err)
	}
	if c.manufacturing == nil || c.character.Bag[0].Count != 5 {
		t.Fatal("native start with tail did not consume the recipe", c.manufacturing)
	}
	if !contains(wire.packets(t), []byte{64, 1, 1, 177, 125, 10, 0, 0, 0, 1}) {
		t.Fatal("native start reply", wire.packets(t))
	}
}

func TestNativeTentManufactureControlPacket(t *testing.T) {
	s, c, wire := nativeManufactureFixture(t)
	ctx := context.Background()
	c.character.TentReturn = &game.Location{Map: 12000, X: 10, Y: 20}
	if err := s.commit(ctx, c, c.character.Clone()); err != nil {
		t.Fatal(err)
	}
	if err := s.dispatch(ctx, c, []byte{64, 1, 1, 0, 12, 0, 1}); err != nil || c.manufacturing == nil {
		t.Fatal(err)
	}
	wire.Reset()
	if err := s.dispatch(ctx, c, []byte{64, 3, 1, 0, 3, 0, 0, 0, 0, 0, 0, 0}); err != nil {
		t.Fatal(err)
	}
	if c.manufacturing != nil {
		t.Fatal("twelve-byte stop packet did not cancel the native job")
	}
	if c.character.Bag[0].Count != 10 {
		t.Fatalf("cancel refunded %d materials", c.character.Bag[0].Count)
	}
	if !contains(wire.packets(t), []byte{64, 3, 1}) {
		t.Fatal("cancel reply", wire.packets(t))
	}
}

func TestNativeTentManufactureRejectsTruncatedPlacement(t *testing.T) {
	for _, size := range []int{0, 2, 4, 8, 12, 23, 25, 27} {
		packet := make([]byte, size)
		if _, _, _, _, err := parseTentManufactureStart(packet); err == nil {
			t.Fatalf("accepted unsupported start length %d", size)
		}
	}
}

func TestNativeTentManufactureStart26ByteWorkbenchPacket(t *testing.T) {
	packet := []byte{64, 1, 1, 0, 12, 0, 1, 0, 0, 0, 0, 0, 0, 1, 10, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}
	bench, id, batch, native, err := parseTentManufactureStart(packet)
	if err != nil || bench != 1 || id != 12 || batch != 1 || !native {
		t.Fatalf("26-byte workbench start parsed as bench=%d id=%d batch=%d native=%v err=%v", bench, id, batch, native, err)
	}
}

func TestEnsurePlayerTentRestoresMissingWorkbench(t *testing.T) {
	s, players, _ := chatFixture(t)
	c := players[0]
	ctx := context.Background()
	const workbenchID = 38049
	s.Assets.Tents = assets.TentRules{Floor: 39062, Wallpaper: 39064, Furniture: []assets.TentFurnitureDefault{{ItemID: workbenchID, X: 37, Y: 42}}}
	s.Assets.Items[workbenchID] = game.ItemDefinition{ID: workbenchID, Type: game.ItemTypeAppliance, CellWidth: 3, CellHeight: 2}
	s.Assets.Manufacturing = map[uint16]assets.ManufacturingFormula{1: {ID: 1, ToolID: workbenchID}}
	ref := store.CharacterRef{Account: c.account.ID, ID: c.character.ID}
	if _, err := s.Store.EnsureTent(ctx, ref, 39062, 39064, nil); err != nil {
		t.Fatal(err)
	}
	home, err := s.ensurePlayerTent(ctx, c)
	if err != nil || len(home.Items) != 1 || home.Items[0].ItemID != workbenchID {
		t.Fatal("opening an existing tent did not restore its missing Work Platform", home, err)
	}
}

func TestInstantTentFurnitureManufactureUsesIncrementalUpdate(t *testing.T) {
	s, c, wire := nativeManufactureFixture(t)
	ctx := context.Background()
	c.character.TentReturn = &game.Location{Map: 12000, X: 10, Y: 20}
	if err := s.commit(ctx, c, c.character.Clone()); err != nil {
		t.Fatal(err)
	}
	s.Assets.Items[38027] = game.ItemDefinition{ID: 38027, Type: game.ItemTypeAppliance, CellWidth: 2, CellHeight: 1}
	formula := s.Assets.Manufacturing[12]
	formula.Output = assets.ManufacturingInput{ItemID: 38027, Count: 1}
	formula.DurationSeconds = 0
	s.Assets.Manufacturing[12] = formula
	wire.Reset()
	if err := s.dispatch(ctx, c, []byte{protocol.CommandTentManufacture, protocol.TentManufactureStart, 1, 0, 12, 0}); err != nil {
		t.Fatal(err)
	}
	home, err := s.Store.Tent(ctx, c.character.ID)
	if err != nil || len(home.Items) != 2 || home.Items[1].ItemID != 38027 {
		t.Fatal("instant furniture output was not stored in the tent", home, err)
	}
	row := home.Items[1]
	want := protocol.Builder{protocol.CommandTentFurniture, protocol.TentPlaceFurniture}.Bytes(
		serverwire.TentTreeRecord(2, row.ItemID, uint32(row.X), uint32(row.Y), 1, row.Rotation, 0, nil, row.Floor),
	)
	packets := wire.packets(t)
	if !contains(packets, want) {
		t.Fatal("instant output did not use the incremental furniture packet", packets)
	}
	for _, packet := range packets {
		if len(packet) >= 2 && (packet[0] == protocol.CommandTent && packet[1] == protocol.TentInteriorLayout || packet[0] == protocol.CommandTentFurniture && packet[1] == protocol.TentFurnitureTree) {
			t.Fatal("manufacturing replayed the full tent scene", packets)
		}
	}
}

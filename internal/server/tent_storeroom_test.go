package server

import (
	"context"
	"testing"

	"wonderland-gonline/internal/game"
	"wonderland-gonline/internal/protocol"
)

// A Storeroom placed in the owner's tent opens their character storage, and
// deposits into it stick. A guest in the same tent gets no access.
func TestTentStoreroomOpensOwnerStorage(t *testing.T) {
	s, players, wires := tentFixture(t)
	owner, guest := players[0], players[2]
	s.Assets.Items[tentStoreroomItemID] = game.ItemDefinition{ID: tentStoreroomItemID, Name: "Storeroom", Type: tentFurnitureType, CellWidth: 1, CellHeight: 1}
	tradeDo(t, s, owner, []byte{23, 96, 1})
	enterTestTent(t, s, owner, owner.character.ID)
	next := owner.character.Clone()
	next.Bag[2] = game.Item{ID: tentStoreroomItemID, Count: 1}
	next.Bag[3] = game.Item{ID: 38027, Count: 1}
	if err := s.commit(context.Background(), owner, next); err != nil {
		t.Fatal(err)
	}
	tradeDo(t, s, owner, protocol.Builder{62, 1, 3}.U32(40).U32(40).U32(0).U8(0))
	tent, err := s.Store.Tent(context.Background(), owner.character.ID)
	if err != nil {
		t.Fatal(err)
	}
	storeroom := uint16(len(tent.Items))
	if tent.Items[storeroom-1].ItemID != tentStoreroomItemID {
		t.Fatal("storeroom was not placed")
	}
	for _, w := range wires {
		w.Reset()
	}
	// Activating the Storeroom opens storage for the owner.
	tradeDo(t, s, owner, protocol.Builder{62, 14}.U16(storeroom))
	if owner.storageMap != owner.character.Map {
		t.Fatal("storeroom did not authorise owner storage")
	}
	if !contains(wires[0].packets(t), []byte{protocol.CommandStorage, protocol.StorageOpen}) {
		t.Fatal("storage opening packet missing")
	}
	// Depositing the bag item in slot 4 moves it into storage.
	tradeDo(t, s, owner, []byte{protocol.CommandStorage, protocol.StorageDeposit, 4})
	if !owner.character.Bag[3].Empty() || owner.character.Storage[0].ID != 38027 {
		t.Fatalf("deposit did not stick: bag %+v storage %+v", owner.character.Bag[3], owner.character.Storage[0])
	}
	// Dragging withdraws into a chosen bag slot and deposits back into a
	// chosen storage slot (AC30 subcommands 5 and 4).
	tradeDo(t, s, owner, []byte{protocol.CommandStorage, protocol.StorageWithdrawToSlot, 4, 1})
	if owner.character.Bag[3].ID != 38027 || !owner.character.Storage[0].Empty() {
		t.Fatalf("drag withdraw did not stick: bag %+v storage %+v", owner.character.Bag[3], owner.character.Storage[0])
	}
	tradeDo(t, s, owner, []byte{protocol.CommandStorage, protocol.StorageDepositToSlot, 2, 4})
	if !owner.character.Bag[3].Empty() || owner.character.Storage[1].ID != 38027 {
		t.Fatalf("drag deposit did not stick: bag %+v storage %+v", owner.character.Bag[3], owner.character.Storage[1])
	}
	// A guest activating the same Storeroom gets no storage access.
	enterTestTent(t, s, guest, owner.character.ID)
	guest.storageMap = 0
	tradeDo(t, s, guest, protocol.Builder{62, 14}.U16(storeroom))
	if guest.storageMap != 0 {
		t.Fatal("guest gained storage access from owner's storeroom")
	}
}

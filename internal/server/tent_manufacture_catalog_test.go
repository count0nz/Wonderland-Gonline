package server

import (
	"bytes"
	"context"
	"testing"

	"wonderland-gonline/internal/protocol"
)

func TestTentManufactureCatalogUsesOwnedWorkbench(t *testing.T) {
	s, c, wire := nativeManufactureFixture(t)
	request := []byte{protocol.CommandTentManufacture, protocol.TentManufactureCatalogRequest, 1, 0}
	if err := s.dispatch(context.Background(), c, request); err != nil {
		t.Fatal(err)
	}

	expected := protocol.Builder{protocol.CommandTentManufacture, protocol.TentManufactureCatalogResponse}.
		U16(1).U8(protocol.TentManufactureCatalogOK).U16(1).
		U16(12).U16(32177).U8(2).U16(0).U32(10).U8(5)
	for range 5 {
		expected = expected.U16(32176).U8(1)
	}
	packets := wire.packets(t)
	if len(packets) == 0 || !bytes.Equal(packets[len(packets)-1], expected) {
		t.Fatalf("catalog response = %v, want %v", packets, expected)
	}

	c.tentFloor = 1
	if err := s.dispatch(context.Background(), c, request); err != nil {
		t.Fatal(err)
	}
	packets = wire.packets(t)
	unavailable := protocol.Builder{protocol.CommandTentManufacture, protocol.TentManufactureCatalogResponse}.
		U16(1).U8(protocol.TentManufactureCatalogUnavailable).U16(0)
	if !bytes.Equal(packets[len(packets)-1], unavailable) {
		t.Fatalf("wrong-floor response = %v, want %v", packets[len(packets)-1], unavailable)
	}
}

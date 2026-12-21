package app

import (
	"testing"

	"wonderland-gonline/internal/protocol"
)

func TestParseTentManufactureCatalog(t *testing.T) {
	packet := protocol.Builder{protocol.CommandTentManufacture, protocol.TentManufactureCatalogResponse}.
		U16(3).U8(protocol.TentManufactureCatalogOK).U16(1).
		U16(17).U16(32177).U8(2).U16(9).U32(90).U8(2).
		U16(32176).U8(3).U16(32175).U8(1)
	bench, status, recipes, err := parseTentManufactureCatalog(packet)
	if err != nil || bench != 3 || status != protocol.TentManufactureCatalogOK || len(recipes) != 1 {
		t.Fatalf("parsed catalog = bench %d status %d recipes %v err %v", bench, status, recipes, err)
	}
	recipe := recipes[0]
	if recipe.id != 17 || recipe.outputID != 32177 || recipe.outputCount != 2 || recipe.planID != 9 || recipe.duration != 90 ||
		len(recipe.inputs) != 2 || recipe.inputs[0] != (tentManufactureInput{itemID: 32176, count: 3}) ||
		recipe.inputs[1] != (tentManufactureInput{itemID: 32175, count: 1}) {
		t.Fatalf("parsed recipe = %+v", recipe)
	}
}

func TestParseTentManufactureCatalogRejectsMalformedPackets(t *testing.T) {
	packet := protocol.Builder{protocol.CommandTentManufacture, protocol.TentManufactureCatalogResponse}.
		U16(3).U8(protocol.TentManufactureCatalogOK).U16(1).
		U16(17).U16(32177).U8(2).U16(0).U32(90).U8(1).U16(32176).U8(1)
	for _, malformed := range [][]byte{packet[:len(packet)-1], append(append([]byte(nil), packet...), 0)} {
		if _, _, _, err := parseTentManufactureCatalog(malformed); err == nil {
			t.Fatalf("accepted malformed catalog %v", malformed)
		}
	}
}

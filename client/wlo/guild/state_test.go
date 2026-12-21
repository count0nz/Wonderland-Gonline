package guild

import (
	"testing"

	"wonderland-gonline/internal/protocol"
)

func rosterPacket(t *testing.T) []byte {
	t.Helper()
	p := protocol.Builder{protocol.CommandGuild, protocol.GuildRoster}
	var err error
	if p, err = p.String("Test Guild"); err != nil {
		t.Fatal(err)
	}
	p = p.U32(7)
	if p, err = p.String("Leader"); err != nil {
		t.Fatal(err)
	}
	p = p.U8(2).U32(10)
	if p, err = p.String("Leader"); err != nil {
		t.Fatal(err)
	}
	p = p.U8(25).U8(2).U8(3).U8(rankLeader).U8(1).U32(11)
	if p, err = p.String("Member"); err != nil {
		t.Fatal(err)
	}
	p = p.U8(12).U8(4).U8(2).U8(rankMember).U8(0)
	if p, err = p.String("Welcome"); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestApplyGuildRosterAndMembership(t *testing.T) {
	var state State
	if !state.Apply(rosterPacket(t)) {
		t.Fatal("valid guild roster rejected")
	}
	if !state.InGuild() || state.Name != "Test Guild" || state.Leader != "Leader" || state.Icon != 7 || len(state.Members) != 2 || state.Notice != "Welcome" {
		t.Fatalf("unexpected guild state: %+v", state)
	}
	if state.Members[0].Rank != rankLeader || !state.Members[0].Online || state.Members[1].Rank != rankMember || state.Members[1].Online {
		t.Fatalf("unexpected member state: %+v", state.Members)
	}

	if !state.Apply([]byte{protocol.CommandGuild, protocol.GuildMemberList, 0}) || state.InGuild() || state.Name != "" || !state.Loaded {
		t.Fatalf("no-membership reply did not clear the roster: %+v", state)
	}
}

func TestMalformedGuildRosterDoesNotReplaceState(t *testing.T) {
	state := State{Name: "Existing Guild", Loaded: true}
	packet := rosterPacket(t)
	if state.Apply(packet[:len(packet)-1]) {
		t.Fatal("truncated roster accepted")
	}
	if state.Name != "Existing Guild" || !state.Loaded {
		t.Fatalf("malformed roster changed state: %+v", state)
	}
}

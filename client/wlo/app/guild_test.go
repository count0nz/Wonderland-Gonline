package app

import (
	"testing"

	"wonderland-gonline/client/wlo/guild"
	"wonderland-gonline/internal/protocol"
)

func TestGuildPacketsUpdateMembership(t *testing.T) {
	c := &Client{GuildState: &guild.State{}}
	packet := protocol.Builder{protocol.CommandGuild, protocol.GuildRoster}
	var err error
	if packet, err = packet.String("Test Guild"); err != nil {
		t.Fatal(err)
	}
	packet = packet.U32(3)
	if packet, err = packet.String("Dango"); err != nil {
		t.Fatal(err)
	}
	packet = packet.U8(1).U32(10)
	if packet, err = packet.String("Dango"); err != nil {
		t.Fatal(err)
	}
	packet = packet.U8(25).U8(2).U8(3).U8(2).U8(1)
	if packet, err = packet.String("Guild notice"); err != nil {
		t.Fatal(err)
	}
	if !c.guildPacket(packet) || !c.inGuild() || c.GuildState.Name != "Test Guild" {
		t.Fatalf("Guild roster was not applied: %+v", c.GuildState)
	}

	if !c.guildPacket([]byte{protocol.CommandGuild, protocol.GuildMemberList, 0}) || c.inGuild() {
		t.Fatalf("no-membership reply retained Guild state: %+v", c.GuildState)
	}
}

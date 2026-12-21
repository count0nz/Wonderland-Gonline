package app

import (
	"wonderland-gonline/client/wlo/guild"
	"wonderland-gonline/internal/protocol"
)

func (c *Client) initGuild() {
	c.GuildState = &guild.State{}
	c.Guild = guild.NewForm(c.Env, c.GuildState)
	c.Guild.Request = c.requestGuildRoster
	c.Guild.Notice = func(text string) {
		c.Notices.Show([]byte(text), inventoryWarningDuration, c.Now())
	}
	c.UI.Add(c.Guild)
	c.Social.OpenGuild = c.openGuild
}

func (c *Client) guildPacket(p []byte) bool {
	if c.GuildState == nil || !c.GuildState.Apply(p) {
		return false
	}
	if c.Guild != nil {
		c.Guild.Refresh()
	}
	return true
}

func (c *Client) openGuild() {
	if c.Guild != nil && c.canOpenModule() && c.UI.Modal == nil {
		c.Guild.Show()
	}
}

func (c *Client) requestGuildRoster() error {
	return c.Net.Send([]byte{protocol.CommandGuild, protocol.GuildMemberList})
}

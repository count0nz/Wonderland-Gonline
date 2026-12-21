package guild

import (
	"fmt"

	"wonderland-gonline/client/wlo/seui"
	"wonderland-gonline/internal/localization"
)

const (
	formWidth  = 0x164
	formHeight = 0x1ed
	memberRows = 5
	rowTop     = 0x60
	rowStep    = 0x41
	textColor  = 0x0841
)

type memberRow struct {
	name, level, rank, online *seui.Editor
}

type Form struct {
	seui.FixedForm
	State                     *State
	Request                   func() error
	Notice                    func(string)
	CloseCorner               *seui.FixedButton
	Previous, Next            *seui.FixedButton
	title, leader, noticeText *seui.Editor
	loading, empty, create    *seui.Editor
	nameHeader                *seui.Editor
	levelHeader               *seui.Editor
	rankHeader                *seui.Editor
	statusHeader              *seui.Editor
	rows                      [memberRows]memberRow
	page                      int
	pageText                  *seui.Editor
}

func NewForm(env *seui.Env, state *State) *Form {
	f := &Form{State: state, page: 1}
	f.InitFixedForm(f, env)
	f.Name = "TSe_ArmyForm"
	f.Init("Form_Friend_2", (seui.MainAreaW-formWidth)/2, 0, 0, 0, 0, false, formHeight, formWidth, (seui.MainAreaH-formHeight)/2)
	button := func(picture string, left, top, width, height int, click func()) *seui.FixedButton {
		b := seui.NewFixedButton(env, f)
		b.Init(picture, left, height, width, 0, 0, true, height, width, top)
		b.OnClick = click
		return b
	}
	f.CloseCorner = button("Btn_Close_s_1", 0x130, 0x18, 0x12, 0x12, f.Hide)
	f.Previous = button("Btn_ArrowL_8", 0x70, 0x188, 0x15, 0x15, func() { f.turn(-1) })
	f.Next = button("Btn_ArrowR_8", 0x9f, 0x188, 0x15, 0x15, func() { f.turn(1) })
	label := func(left, top, width, height int) *seui.Editor {
		e := seui.NewEditor(env, f)
		e.Init("", left, height, width, 0, 0, false, height, width, top)
		e.SetColor(textColor)
		e.ReadOnly = true
		e.Visible = false
		return e
	}
	f.title = label(0x10, 0x12, 0x130, 0x12)
	f.leader = label(0x10, 0x2a, 0x130, 0x10)
	f.noticeText = label(0x10, 0x3b, 0x140, 0x10)
	f.loading = label(0x20, 0x90, 0x124, 0x24)
	f.empty = label(0x10, 0x90, 0x144, 0x18)
	f.create = label(0x10, 0xa8, 0x144, 0x20)
	f.nameHeader = label(0x10, 0x4c, 0x70, 0x10)
	f.levelHeader = label(0x84, 0x4c, 0x28, 0x10)
	f.rankHeader = label(0xa6, 0x4c, 0x58, 0x10)
	f.statusHeader = label(0x100, 0x4c, 0x48, 0x10)
	for i := range f.rows {
		top := rowTop + i*rowStep
		f.rows[i] = memberRow{
			name:   label(0x10, top, 0x70, 0x12),
			level:  label(0x84, top, 0x28, 0x12),
			rank:   label(0xa6, top, 0x58, 0x12),
			online: label(0x100, top, 0x48, 0x12),
		}
	}
	f.pageText = label(0x88, 0x188, 0x40, 0x15)
	f.Refresh()
	return f
}

func (f *Form) Show() {
	f.page = 1
	f.FixedForm.Show()
	if f.Request != nil {
		if err := f.Request(); err != nil && f.Notice != nil {
			f.Notice(err.Error())
		}
	}
	f.Refresh()
}

func (f *Form) Reset() {
	f.Hide()
	f.page = 1
	if f.State != nil {
		f.State.Reset()
	}
	f.Refresh()
}

func (f *Form) turn(delta int) {
	if f.State == nil || !f.State.InGuild() {
		return
	}
	pages := (len(f.State.Members) + memberRows - 1) / memberRows
	f.page += delta
	if f.page < 1 {
		f.page = 1
	}
	if f.page > pages {
		f.page = pages
	}
	f.Refresh()
}

func (f *Form) Refresh() {
	for _, row := range f.rows {
		row.name.SetVisible(false)
		row.level.SetVisible(false)
		row.rank.SetVisible(false)
		row.online.SetVisible(false)
	}
	f.title.SetVisible(false)
	f.leader.SetVisible(false)
	f.noticeText.SetVisible(false)
	f.nameHeader.SetVisible(false)
	f.levelHeader.SetVisible(false)
	f.rankHeader.SetVisible(false)
	f.statusHeader.SetVisible(false)
	f.loading.SetVisible(false)
	f.empty.SetVisible(false)
	f.create.SetVisible(false)
	f.Previous.SetVisible(false)
	f.Next.SetVisible(false)
	f.pageText.SetVisible(false)

	if f.State == nil || !f.State.Loaded {
		f.loading.SetText([]byte(localization.UI("ui.guild.loading")))
		f.loading.SetVisible(true)
		return
	}
	if !f.State.InGuild() {
		f.empty.SetText([]byte(localization.UI("ui.guild.no_membership")))
		f.empty.SetVisible(true)
		f.create.SetText([]byte(localization.UI("ui.guild.create_hint")))
		f.create.SetVisible(true)
		return
	}

	f.title.SetText([]byte(fmt.Sprintf("%s: %s", localization.UI("ui.hud.guild_298ffc49"), f.State.Name)))
	f.title.SetVisible(true)
	f.leader.SetText([]byte(fmt.Sprintf("%s: %s", localization.UI("ui.guild.leader"), f.State.Leader)))
	f.leader.SetVisible(true)
	if f.State.Notice != "" {
		f.noticeText.SetText([]byte(fmt.Sprintf("%s: %s", localization.UI("ui.guild.notice"), f.State.Notice)))
		f.noticeText.SetVisible(true)
	}
	f.nameHeader.SetText([]byte(localization.UI("ui.guild.name")))
	f.nameHeader.SetVisible(true)
	f.levelHeader.SetText([]byte(localization.UI("ui.guild.level")))
	f.levelHeader.SetVisible(true)
	f.rankHeader.SetText([]byte(localization.UI("ui.guild.rank")))
	f.rankHeader.SetVisible(true)
	f.statusHeader.SetText([]byte(localization.UI("ui.guild.status")))
	f.statusHeader.SetVisible(true)

	pages := (len(f.State.Members) + memberRows - 1) / memberRows
	if f.page < 1 {
		f.page = 1
	}
	if f.page > pages {
		f.page = pages
	}
	first := (f.page - 1) * memberRows
	for i := range f.rows {
		index := first + i
		if index >= len(f.State.Members) {
			break
		}
		member := f.State.Members[index]
		status := localization.UI("ui.guild.offline")
		if member.Online {
			status = localization.UI("ui.guild.online")
		}
		rank := localization.UI("ui.guild.rank_member")
		switch member.Rank {
		case rankViceLeader:
			rank = localization.UI("ui.guild.rank_vice_leader")
		case rankLeader:
			rank = localization.UI("ui.guild.rank_leader")
		}
		f.rows[i].name.SetText([]byte(member.Name))
		f.rows[i].name.SetVisible(true)
		f.rows[i].level.SetText([]byte(fmt.Sprintf("%d", member.Level)))
		f.rows[i].level.SetVisible(true)
		f.rows[i].rank.SetText([]byte(rank))
		f.rows[i].rank.SetVisible(true)
		f.rows[i].online.SetText([]byte(status))
		f.rows[i].online.SetVisible(true)
	}
	if pages > 1 {
		f.Previous.SetVisible(true)
		f.Next.SetVisible(true)
		f.pageText.SetText([]byte(fmt.Sprintf("%d / %d", f.page, pages)))
		f.pageText.SetVisible(true)
	}
}

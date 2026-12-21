package app

import (
	"encoding/binary"
	"fmt"
	"image"
	"strings"
	"time"

	"wonderland-gonline/client/wlo/seui"
	"wonderland-gonline/internal/clientassets"
	"wonderland-gonline/internal/localization"
	"wonderland-gonline/internal/protocol"
)

const (
	tentWorkPlatformItemID = 38049
	tentManufactureRows    = 8
	tentManufactureTimeout = 5 * time.Second
)

type tentManufactureInput struct {
	itemID uint16
	count  byte
}

type tentManufactureRecipe struct {
	id, outputID, planID uint16
	outputCount          byte
	duration             uint32
	inputs               []tentManufactureInput
}

type tentManufactureForm struct {
	boardWindow
	c        *Client
	bench    uint16
	recipes  []tentManufactureRecipe
	selected int
	pending  time.Time
	running  bool
	status   string
	start    *seui.FixedButton
	stop     *seui.FixedButton
}

type tentManufactureRow struct {
	seui.Component
	form  *tentManufactureForm
	index int
}

func (r *tentManufactureRow) Paint() {}
func (r *tentManufactureRow) LeftUp(_ byte, _, _ int) {
	if r.index >= len(r.form.recipes) || !r.form.pending.IsZero() || r.form.running {
		return
	}
	r.form.selected = r.index
	r.form.refreshButtons()
}

func (c *Client) initTentManufacture() {
	f := &tentManufactureForm{c: c, selected: -1}
	f.InitForm(f, c.Env)
	f.Name = "TentManufacture"
	f.Init("Notice", (ScreenWidth-boardWidth)/2, 0, 0, 0, 0, false, boardHeight, boardWidth, (ScreenHeight-boardHeight)/2)
	f.Dockable = false
	boardButton(c, f, "Btn_Close_S_1", 603, 24, c.closeTentManufacture).Init("Btn_Close_S_1", 603, 18, 18, 0, 0, true, 18, 18, 24)
	f.start = boardButton(c, f, "Btn_confirm_1", 200, 320, f.startSelected)
	f.start.SetCaption(clientassets.Big5Text(localization.UI("ui.tent_manufacture.start")))
	f.stop = boardButton(c, f, "Btn_Close_1", 380, 320, f.stopSelected)
	f.stop.SetCaption(clientassets.Big5Text(localization.UI("ui.tent_manufacture.stop")))
	for i := 0; i < tentManufactureRows; i++ {
		row := &tentManufactureRow{form: f, index: i}
		row.InitComponent(row, c.Env, f)
		row.Left, row.Top, row.Width, row.Height = boardListLeft, boardListTop+i*boardRowHeight, boardListWidth, boardRowHeight
		row.Visible = true
	}
	c.UI.Add(f)
	c.tentManufacture = f
	f.refreshButtons()
}

func (c *Client) openTentManufacture(bench uint16) {
	if c.UI == nil || c.World == nil || c.housing.Owner != c.World.Player.ID {
		return
	}
	if f := c.tentManufacture; f != nil && f.running && f.bench != bench {
		c.Notices.Show(clientassets.Big5Text(localization.UI("ui.tent_manufacture.other_active")), serviceNoticeDuration, c.Now())
		return
	}
	if c.tentManufacture == nil {
		c.loadPictures("Notice", "Btn_Close_S_1", "Btn_Close_1", "Btn_confirm_1")
		c.initTentManufacture()
	}
	f := c.tentManufacture
	f.bench = bench
	f.recipes = nil
	f.selected = -1
	f.pending = c.Now()
	f.status = localization.UI("ui.tent_manufacture.loading")
	f.refreshButtons()
	f.Show()
	c.UI.Modal = f
	c.World.StopWalk()
	c.Net.Send(protocol.Builder{protocol.CommandTentManufacture, protocol.TentManufactureCatalogRequest}.U16(bench))
}

func (c *Client) closeTentManufacture() {
	if f := c.tentManufacture; f != nil {
		f.Hide()
		f.pending = time.Time{}
		f.refreshButtons()
		if c.UI != nil && c.UI.Modal == f {
			c.UI.Modal = nil
		}
	}
}

func (f *tentManufactureForm) startSelected() {
	if !f.pending.IsZero() || f.running || f.selected < 0 || f.selected >= len(f.recipes) {
		return
	}
	f.pending = f.c.Now()
	f.status = localization.UI("ui.tent_manufacture.loading")
	f.refreshButtons()
	f.c.Net.Send(protocol.Builder{protocol.CommandTentManufacture, protocol.TentManufactureStart}.
		U16(f.bench).U16(f.recipes[f.selected].id))
}

func (f *tentManufactureForm) stopSelected() {
	if !f.running || !f.pending.IsZero() || f.bench == 0 || f.bench > 255 {
		return
	}
	f.pending = f.c.Now()
	f.refreshButtons()
	f.c.Net.Send([]byte{protocol.CommandTentManufacture, protocol.TentManufactureStop, byte(f.bench)})
}

func (f *tentManufactureForm) refreshButtons() {
	if f.start != nil {
		f.start.Enabled = f.pending.IsZero() && !f.running && f.selected >= 0 && f.selected < len(f.recipes)
	}
	if f.stop != nil {
		f.stop.Enabled = f.pending.IsZero() && f.running && f.bench <= 255
	}
}

func (f *tentManufactureForm) KeyDown(key uint16, shift byte) {
	if key == escapeKey {
		f.c.closeTentManufacture()
		return
	}
	f.Form.KeyDown(key, shift)
}

func (f *tentManufactureForm) Paint() {
	f.Form.Paint()
	at := f.Abs()
	scr := f.c.Screen
	list := image.Rect(at.X+15, at.Y+77, at.X+635, at.Y+237)
	scr.Fill(list, boardGreen)
	for i := 0; i < tentManufactureRows && i < len(f.recipes); i++ {
		if i == f.selected {
			scr.Fill(image.Rect(list.Min.X, at.Y+79+i*boardRowHeight, list.Max.X, at.Y+79+(i+1)*boardRowHeight), 0x4210)
		}
		recipe := f.recipes[i]
		label := fmt.Sprintf("%s x%d", f.itemName(recipe.outputID), recipe.outputCount)
		f.c.Env.Text.Draw(at.X+19, at.Y+79+i*boardRowHeight, 0, false, true, scr, clientassets.Big5Text(label), 0, boardListWidth-8, 0, 0xffff, 2)
	}
	if f.selected >= 0 && f.selected < len(f.recipes) {
		recipe := f.recipes[f.selected]
		output := localization.UI("ui.tent_manufacture.output") + fmt.Sprintf("%s x%d", f.itemName(recipe.outputID), recipe.outputCount)
		f.c.Env.Text.Draw(at.X+20, at.Y+244, 0, false, true, scr, clientassets.Big5Text(output), 0, 610, 0, 0xffff, 2)
		materials := make([]string, 0, len(recipe.inputs))
		for _, input := range recipe.inputs {
			materials = append(materials, fmt.Sprintf("%s x%d", f.itemName(input.itemID), input.count))
		}
		line := localization.UI("ui.tent_manufacture.materials") + strings.Join(materials, ", ")
		if recipe.planID != 0 {
			line += "   " + localization.UI("ui.tent_manufacture.plan") + f.itemName(recipe.planID)
		}
		f.c.Env.Text.Draw(at.X+20, at.Y+263, 0, false, true, scr, clientassets.Big5Text(line), 0, 610, 0, 0xffff, 2)
		duration := time.Duration(recipe.duration) * time.Second
		timing := fmt.Sprintf("%s%02d:%02d:%02d", localization.UI("ui.tent_manufacture.duration"), int(duration.Hours()), int(duration.Minutes())%60, int(duration.Seconds())%60)
		f.c.Env.Text.Draw(at.X+20, at.Y+282, 0, false, true, scr, clientassets.Big5Text(timing), 0, 610, 0, 0xffff, 2)
	}
	if f.status != "" {
		f.c.Env.Text.Draw(at.X+20, at.Y+302, 0, false, true, scr, clientassets.Big5Text(f.status), 0, 610, 0, 0xffe0, 2)
	}
}

func (f *tentManufactureForm) itemName(id uint16) string {
	if item := f.c.items[id]; item.Definition.Name != "" {
		return item.Definition.Name
	}
	return fmt.Sprintf("#%d", id)
}

func parseTentManufactureCatalog(p []byte) (bench uint16, status byte, recipes []tentManufactureRecipe, err error) {
	const header = 7
	if len(p) < header || p[0] != protocol.CommandTentManufacture || p[1] != protocol.TentManufactureCatalogResponse {
		return 0, 0, nil, fmt.Errorf("invalid manufacturing catalog header")
	}
	bench = binary.LittleEndian.Uint16(p[2:4])
	status = p[4]
	count := int(binary.LittleEndian.Uint16(p[5:7]))
	if bench == 0 || (status != protocol.TentManufactureCatalogOK && status != protocol.TentManufactureCatalogUnavailable) ||
		(status != protocol.TentManufactureCatalogOK && count != 0) || count > (len(p)-header)/12 {
		return 0, 0, nil, fmt.Errorf("invalid manufacturing catalog metadata")
	}
	at := header
	recipes = make([]tentManufactureRecipe, 0, count)
	for i := 0; i < count; i++ {
		if len(p)-at < 12 {
			return 0, 0, nil, fmt.Errorf("truncated manufacturing recipe")
		}
		r := tentManufactureRecipe{
			id:          binary.LittleEndian.Uint16(p[at : at+2]),
			outputID:    binary.LittleEndian.Uint16(p[at+2 : at+4]),
			outputCount: p[at+4],
			planID:      binary.LittleEndian.Uint16(p[at+5 : at+7]),
			duration:    binary.LittleEndian.Uint32(p[at+7 : at+11]),
		}
		inputCount := int(p[at+11])
		at += 12
		if r.id == 0 || r.outputID == 0 || r.outputCount == 0 || inputCount == 0 || inputCount > 5 || len(p)-at < inputCount*3 {
			return 0, 0, nil, fmt.Errorf("invalid manufacturing recipe")
		}
		r.inputs = make([]tentManufactureInput, 0, inputCount)
		for j := 0; j < inputCount; j++ {
			input := tentManufactureInput{itemID: binary.LittleEndian.Uint16(p[at : at+2]), count: p[at+2]}
			if input.itemID == 0 || input.count == 0 {
				return 0, 0, nil, fmt.Errorf("invalid manufacturing ingredient")
			}
			r.inputs = append(r.inputs, input)
			at += 3
		}
		recipes = append(recipes, r)
	}
	if at != len(p) {
		return 0, 0, nil, fmt.Errorf("unexpected manufacturing catalog data")
	}
	return bench, status, recipes, nil
}

func (c *Client) tentManufacturePacket(p []byte) bool {
	if len(p) < 2 || p[0] != protocol.CommandTentManufacture {
		return false
	}
	f := c.tentManufacture
	switch p[1] {
	case protocol.TentManufactureCatalogResponse:
		bench, status, recipes, err := parseTentManufactureCatalog(p)
		if err != nil {
			if f != nil {
				f.pending = time.Time{}
				f.status = localization.UI("ui.tent_manufacture.invalid")
				f.refreshButtons()
			}
			return true
		}
		if f == nil || bench != f.bench {
			return true
		}
		f.pending = time.Time{}
		f.recipes = recipes
		f.selected = -1
		if f.running {
			f.status = localization.UI("ui.tent_manufacture.started")
		} else if status != protocol.TentManufactureCatalogOK {
			f.status = localization.UI("ui.tent_manufacture.unavailable")
		} else if len(recipes) == 0 {
			f.status = localization.UI("ui.tent_manufacture.no_recipes")
		} else {
			f.status = localization.UI("ui.tent_manufacture.select_recipe")
		}
		f.refreshButtons()
		return true
	case protocol.TentManufactureStart:
		if f == nil || len(p) != 10 || uint16(p[2]) != f.bench {
			return true
		}
		f.pending = time.Time{}
		f.running = true
		f.status = localization.UI("ui.tent_manufacture.started")
		f.refreshButtons()
		return true
	case protocol.TentManufactureContinue:
		if f != nil && len(p) == 3 && uint16(p[2]) == f.bench {
			f.pending = time.Time{}
			f.running = true
			f.status = localization.UI("ui.tent_manufacture.started")
			f.refreshButtons()
		}
		return true
	case protocol.TentManufactureStopped:
		if f != nil && len(p) == 3 && uint16(p[2]) == f.bench {
			f.pending = time.Time{}
			f.running = false
			f.status = localization.UI("ui.tent_manufacture.stopped")
			f.refreshButtons()
		}
		return true
	case protocol.TentManufactureBagComplete:
		if f != nil && len(p) == 2 {
			f.pending = time.Time{}
			f.running = false
			f.status = localization.UI("ui.tent_manufacture.completed")
			f.refreshButtons()
		}
		return true
	default:
		return false
	}
}

func (c *Client) tentManufactureTick() {
	if f := c.tentManufacture; f != nil && !f.pending.IsZero() && c.Now().Sub(f.pending) >= tentManufactureTimeout {
		f.pending = time.Time{}
		f.status = localization.UI("ui.tent_manufacture.timeout")
		f.refreshButtons()
	}
}

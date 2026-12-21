// Package app is the client's main form (TForm1): startup (FormCreate,
// 0x493fb0), the frame (DXTimer1Timer, 0x4a1d60) and the window's input
// handlers, running the login phase.
package app

import (
	"encoding/binary"
	"fmt"
	"image"
	"net"
	"os"
	"path/filepath"
	"time"
	"wonderland-gonline/client/wlo/viewer"
	"wonderland-gonline/internal/game"
	"wonderland-gonline/internal/localization"

	"wonderland-gonline/client/debuglog"
	"wonderland-gonline/client/wlo/cursor"
	"wonderland-gonline/client/wlo/guild"
	"wonderland-gonline/client/wlo/housing"
	"wonderland-gonline/client/wlo/hud"
	"wonderland-gonline/client/wlo/inventory"
	"wonderland-gonline/client/wlo/login"
	"wonderland-gonline/client/wlo/lottery"
	"wonderland-gonline/client/wlo/mall"
	"wonderland-gonline/client/wlo/notebook"
	"wonderland-gonline/client/wlo/picdb"
	"wonderland-gonline/client/wlo/role"
	"wonderland-gonline/client/wlo/settings"
	"wonderland-gonline/client/wlo/seui"
	"wonderland-gonline/client/wlo/skills"
	"wonderland-gonline/client/wlo/sprites"
	"wonderland-gonline/client/wlo/surface"
	"wonderland-gonline/client/wlo/team"
	"wonderland-gonline/client/wlo/weather"
	"wonderland-gonline/client/wlo/world"
	"wonderland-gonline/client/wlo/worldpk"
	"wonderland-gonline/internal/assets"
	"wonderland-gonline/internal/protocol"
)

// Display and timing constants.
const (
	ScreenWidth  = 800
	ScreenHeight = 600
	// skinColor is the white skin's colour in Skins.Flst (2113).
	skinColor = 0x841
	// loginTimeout is _DAT_004a2e3c, measured from the login send.
	loginTimeout = 30000 * time.Millisecond
	// timeoutNotice is the duration given with "Can't reach login server".
	timeoutNotice = 2000 * time.Millisecond
	// wrongPasswordNotice is the duration of "Password wrong" (1/6).
	wrongPasswordNotice = 2000 * time.Millisecond
)

var (
	noticeTimeout       = []byte(localization.UI("ui.app.can_t_reach_login_server_4b5afe9e")) // 0x4a2e48
	noticeWrongPassword = []byte(localization.UI("ui.app.password_wrong_4f29668a"))           // 0x2f02c8
	noticeConnection    = []byte(localization.UI("ui.app.connection_lost_6c44751e"))          // 0x4988d4
)

// Client is the running login phase.
type Client struct {
	agentUI           agentUIRuntime
	agent             agentRuntime
	native            *nativeRecording
	replica           *nativeReplica
	replaying         bool
	spectator         *viewer.Connection
	spectatorBlocked  bool
	options           Options
	Root              string
	Assets            login.Assets
	resources         *Resources
	backgroundSession bool
	afk               afkRuntime
	afkWorkspace      *Workspace
	profileAccount    string

	Screen  *surface.Surface
	Pics    *picdb.DB
	Cursors *cursor.Cursors
	Env     *seui.Env
	UI      *seui.Manager
	Input   *seui.Input
	G       *login.Globals
	Net     *login.Net
	Servers *login.SelectServer
	Login   *login.IDPassword
	Chars   *login.SelectCharacter
	// Create is character creation (PTR_DAT_004ca398) and Password its
	// password dialog (DAT_006c6f40).
	Create   *login.CreateCharacter
	Password *login.InputPassword
	Sprites  *sprites.Manager
	Notices  Notices
	// World is the in-game view, set by AC3.
	World              *world.World
	Settings           *settings.Form
	SettingsState      *settings.State
	settingsPromptForm *seui.Form
	settingsPath       string
	// debugLog records this session's transcript while the window rule is on;
	// screenSuffix keeps concurrent windows in separate files.
	debugLog             *debuglog.Log
	diagnostics          *debuglog.Recorder
	debugLogOn           bool
	debugLogCap          int
	screenSuffix         string
	Inventory            *inventory.Form
	Compound             *inventory.CompoundForm
	Team                 *team.Form
	TeamState            *team.State
	Guild                *guild.Form
	GuildState           *guild.State
	teamAppearances      map[uint32]*world.Peer // Known appearances across maps, reused by team, battle and chat portraits.
	teamTransferLeader   uint32
	teamTransferDeadline time.Time
	teamTransferClose    func()
	joinTeamTarget       bool
	pkTarget             bool
	battleEntryTarget    byte
	friendStatuses       map[uint32]byte // AC14:9 presence survives map changes.
	friendTarget         bool            // Make Friends' target mode 5 (friends.go)
	tradeTarget          bool            // Trade Items' target mode 9 (trade.go)
	tradeAllowed         bool            // the player's +0x5791, set by 25/44 2
	Business             *hud.Business
	LuckyDraw            *lottery.Form
	WorldPK              *worldpk.Form
	Mall                 *mall.Form
	Notebook             *notebook.Form
	notebookState        notebook.State
	notebookLanguage     string
	notebookOwner        uint32
	starBook             *starBookForm
	Trade                *inventory.TradeForm
	Services             *inventory.ServiceForm
	clinicPrompt         *clinicPrompt
	clinicUntil          time.Time
	clinicSleepGlyph     *surface.Surface
	friendAsk            *friendAsk // the open friend question
	remote               remoteRuntime
	timedStatus          timedStatus
	battle               battleView
	battleResults        battleResultsRuntime
	combat               combatRuntime // Per-connection opt-in; never shared between sessions.
	InventoryState       *inventory.State
	Stats                *world.Stats     // the player's values (5/3, 8/1, 26/4)
	MainStatus           *hud.MainStatus  // the status panel over the world
	FuncButtons          *hud.FuncBtnForm // the toolbar at the top right
	MainButtons          *hud.MainBtnForm // the menu at the bottom right
	inventoryPoints      inventoryPointAlert
	messageBoard         *messageBoardForm
	tentManufacture      *tentManufactureForm
	HotKeys              *hud.HotKeyForm // the F1–F8 bar
	ChatBar              *hud.InputBar   // the chat bar
	groundHeld           bool            // the left button went down on the ground
	movementMode         bool            // cursor-follow walking latched after a long hold
	groundSince          time.Time       // when it went down
	uiHovered            bool            // a control was under the pointer last frame
	nextWalk             time.Time       // next re-plan while a button or arrow is held
	Chat                 *hud.ChatLog    // the chat log over the map
	npcTemplates         map[uint32]world.NPCTemplate
	Talk                 *hud.Talk // the event talk window
	MiniMap              *hud.MiniMap
	Social               *hud.Social
	MailSend             *hud.MailSend
	Mailbox              *hud.Mailbox
	MailRead             *hud.MailRead
	MailCompose          *hud.MailCompose
	talkConfirm          func()
	gmFace               *role.NPC
	friendFaces          map[uint32]*role.Human
	Music                *Music // background music, nil without audio
	movie                *moviePlay
	sport                *sportPlay // the running minigame
	sceneMusic           map[uint16]string
	eventMusic           string // event kind 15's track (+0x732c)
	constellation        *constellationRun
	constellations       [constellationLimit]bool
	talks                map[uint32]string
	event                eventState
	eventTimers          map[uint16]time.Time // Native per-character cooldowns; server remains authoritative.

	vacuum                  vacuumRuntime
	gonlineCollectionTiming bool // Per-connection capability, independent of combat mode.
	backdrops               backdropRuntime
	connection              connectionRuntime

	petAnnouncements [][]byte
	petAnnouncement  bool
	pendingNPC       *world.NPC // clicked out of reach, sent on arrival
	areas            areaWatch
	sounds           []string // the sound table (soundtable.go)
	sfx              *Sounds  // the effects player (set by Run)
	ambient          ambience
	// Independent of the server's next event step.
	minigameResultAckPending bool
	// mapReady is +0x133d0: cleared by the player's AC12, set by 5/4 after
	// the map load is acknowledged. Until then prop sounds and area
	// triggers stay silent, so the arrival's replay of opened props does
	// not sound.
	mapReady bool
	held     bool // 6/2: the server holds the player

	lib                *role.Library
	items              map[uint16]assets.NativeItem
	Skills             *skills.Form
	BattleSkills       *skills.BattleForm
	floorItems         map[uint16]floorItem
	floorMap           uint16
	floorPendingPickup uint16
	floorHovered       uint16
	itemFlights        []battleItemFlight
	worldItemFlights   []worldItemFlight
	acquisitionActor   uint16
	SkillState         *skills.State
	hotbar             hotbarRuntime
	waterTravel        waterTravelState
	placedVehicles     map[vehicleKey]placedVehicle
	housing            housing.State
	tentPending        uint32
	tentSprites        map[uint32]*role.Tent
	tentKind           byte
	tentRoomKinds      [5]byte
	tentLeaving        bool
	tentBackdrop       *surface.Surface
	tentBackdropStyle  tentStyle
	tentDrag           *tentDrag
	tentFloorSwitch    uint16
	openTentItem       uint16
	vehicleEffects     vehicleEffectState
	logoutPrompt       *logoutForm
	// Scene names (SceneData.dat) and each map's scene (eve.Emg), read on
	// first entry.
	sceneNames map[uint16]string
	mapScenes  map[uint16]uint16
	areaTitle  areaTitle
	worldZoom  worldZoomState
	// The weather layer (PTR_DAT_004ca2b0), shared by the maps and the
	// movies, and each scene's weather byte.
	weather      *weather.Layer
	quietWhisper bool              // +0x1b4: a portrait press, so no "Whisp to" line
	players      map[uint32][]byte // known online players by ID (chat.go)
	sceneWeather map[uint16]byte

	background *surface.Surface // login background object (0x40c27c)
	logo       int              // its Icon_LoginLogo_1
	// disconnectText is DAT_00828128 +0x18, left by an action-0 packet.
	disconnectText []byte
	// Now is the frame clock; tests replace it.
	Now func() time.Time
	// Exit is set by the Leave button.
	Exit bool
	// Lost is the message form a lost connection shows; fade darkens and
	// freezes the scene behind it (lost.go).
	Lost *LostForm
	fade fadeState
	// sceneFade is the battle entry/exit transition (transition.go).
	sceneFade  sceneFade
	mapLoading mapLoading
	// Unhandled receives packets the login phase does not handle.
	Unhandled func(p []byte)
}

// Options configure New.
type Options struct {
	Language        string // en or zh-TW; empty uses the saved local preference.
	DefaultLanguage string // First-launch choice, used only when no Settings language exists.
	Renderer        string // auto (default), gpu rasterization, or cpu compatibility rendering
	// SpritesRoot is an optional directory of sprite packs or of the
	// editable export, searched before the decompiled data root's sprites/.
	Shared       *Resources // workspace-owned immutable assets and decoded caches
	UserRoot     string     // writable preferences for this session
	SpritesRoot  string
	Root         string // the asset directory (login.Assets)
	SettingsPath string // optional local preference file override
	ServerINI    string // SERVER.INI override
	FallbackINI  []byte // used when SERVER.INI cannot be read
	// Dial replaces the TCP dialer for login sockets (the browser build uses a WebSocket). Nil means TCP.
	Dial func(network, address string) (net.Conn, error)
	// ContentLevel overrides the create-character layout (1..5). Zero derives it from the 001 archive size.
	ContentLevel byte
}

// New is the login part of FormCreate: the picture database with the
// default and white skins, the font, the form manager in the white skin's
// colour, the login background and the two login forms.
func New(o Options) (*Client, error) {
	r := o.Shared
	if r == nil {
		r = &Resources{}
	}
	c := &Client{Root: o.Root, Assets: login.NewAssets(o.Root), Now: time.Now, resources: r, options: o}
	c.Assets.UserRoot = o.UserRoot
	language := o.Language
	if language == "" {
		if prefs, err := loadDisplaySettings(applicationSettingsPath(o, c.Assets)); err == nil {
			language = prefs.Language
		}
		if r.ready {
			language = r.language
		}
		if language == "" {
			language = o.DefaultLanguage
		}
	}
	language, err := localization.Normalize(language)
	if err != nil {
		return nil, err
	}
	if r.ready && r.language != language {
		return nil, fmt.Errorf("%s", localization.UI("ui.app.shared_resources_cannot_mix_languages_92b353fe"))
	}
	catalog, err := localization.Load(o.Root, language)
	if err != nil {
		return nil, err
	}
	localization.Install(catalog)
	r.language = language
	a := c.Assets
	if err := r.prepare(a, o.SpritesRoot); err != nil {
		return nil, err
	}
	os.MkdirAll(filepath.Dir(a.UserPath("save.dat")), 0o755)
	c.Screen = surface.New(ScreenWidth, ScreenHeight)
	c.Pics = r.pics
	c.Cursors = &cursor.Cursors{Shapes: r.cursors}
	c.Cursors.Set(cursor.ShapeNormal, c.Now())
	c.Input = &seui.Input{}
	c.Env = &seui.Env{Pics: c.Pics, Screen: c.Screen, Text: r.textRenderer}
	c.UI = seui.NewManager(c.Env, c.Input)
	c.UI.SetColor(skinColor)
	c.background = r.background
	c.logo = -1

	c.G = login.NewGlobals()
	c.Net = login.NewNet()
	c.diagnostics = &debuglog.Recorder{}
	c.Net.SetDiagnostic(c.diagnostics.Printf)
	if o.Dial != nil {
		c.Net.Dial = o.Dial
	}
	c.Servers = login.NewSelectServer(c.Env, c.G, c.Net, a)
	c.Servers.INI, c.Servers.FallbackINI = o.ServerINI, o.FallbackINI
	c.Servers.OnExit = func() { c.Exit = true }
	c.Lost = newLostForm(c.Env)
	c.Notices.Now = func() time.Time { return c.Now() }
	c.Lost.AnimateMessage(func() time.Time { return c.Now() })
	c.UI.Add(c.Lost)
	c.Lost.Leave.OnClick = func() { c.Exit = true }
	c.Lost.Prev.OnClick = c.lostPrev
	c.Servers.OnConnecting = func() {
		if c.agentHosted() {
			c.agent.serverPermission.Store(agentPermissionUnknown)
			c.agent.serverAttached.Store(true)
		}
		c.agentReset()
		c.afk = afkRuntime{}
		c.combat = combatRuntime{}
		c.vacuum = vacuumRuntime{}
		c.gonlineCollectionTiming = false
		c.backdrops = backdropRuntime{}
		c.connection = connectionRuntime{}
		c.clearProfileAccount()
		c.Net.Send(login.Discovery())
	}
	c.UI.Add(c.Servers)
	c.Login = login.NewIDPassword(c.Env, c.G, c.Net, a)
	c.Login.Account.Clipboard = loginClipboardText
	c.Login.Password.Clipboard = loginClipboardText
	c.Login.OnLogout = c.clearProfileAccount
	c.Login.Servers = c.Servers
	c.Login.Notify = func(text []byte, d time.Duration) { c.Notices.Show(text, d, c.Now()) }
	c.UI.Add(c.Login)
	formula := r.formula
	c.Sprites = r.sprites
	var jma001 int64
	if a, err := c.Sprites.Archive("001"); err == nil {
		jma001 = a.SourceBytes
	}
	content := login.ContentLevel(jma001)
	if o.ContentLevel != 0 {
		content = o.ContentLevel
	}
	c.Chars = login.NewSelectCharacter(c.Env, c.G, c.Net, a, login.NewStatus(c.Env, formula), content)
	c.Stats = &world.Stats{Formula: formula}
	c.MainStatus = hud.NewMainStatus(c.Env, formula, c.Stats)
	c.UI.Add(c.MainStatus)
	c.FuncButtons = hud.NewFuncBtnForm(c.Env)
	c.UI.Add(c.FuncButtons)
	c.MainButtons = hud.NewMainBtnForm(c.Env)
	c.UI.Add(c.MainButtons)
	c.HotKeys = hud.NewHotKeyForm(c.Env, ScreenWidth, ScreenHeight)
	c.UI.Add(c.HotKeys)
	c.newMiniMap()
	c.newSocial(formula)
	c.initGuild()
	c.ChatBar = hud.NewInputBar(c.Env)
	c.UI.Add(c.ChatBar)
	c.ChatBar.Message.OnEnter = c.sendChat
	c.ChatBar.Message.Now = func() time.Time { return c.Now() }
	c.ChatBar.Whisper.OnEnter = c.whisperEnter
	c.ChatBar.Whisper.OnBlur = c.whisperBlur
	c.ChatBar.OnWhisperName = c.whisperEnter
	c.ChatBar.Pointer = func() (int, int) { return c.Input.X, c.Input.Y }
	c.ChatBar.Now = func() time.Time { return c.Now() }
	c.ChatBar.OpenMailbox = c.Mailbox.Toggle
	c.ChatBar.Focus = func(f seui.Control) { c.Input.Focused = f }
	c.ChatBar.InTeam, c.ChatBar.InGuild = c.inTeam, c.inGuild
	c.Chat = hud.NewChatLog(c.Env)
	c.Chat.Now = func() time.Time { return c.Now() }
	c.Chat.Faces = c.chatFace
	c.Chat.SelfID = func() uint32 {
		if c.World == nil {
			return 0
		}
		return c.World.Player.ID
	}
	c.Chat.OnSpeaker = func(id uint32) {
		c.quietWhisper = true
		c.whisperTo(id)
		c.quietWhisper = false
	}
	c.Chat.Pointer = c.ChatBar.Pointer
	c.ChatBar.Notice = c.Chat.Notice
	c.UI.Add(c.Chat)
	c.Talk = hud.NewTalk(c.Env)
	c.Talk.Now = func() time.Time { return c.Now() }
	c.Talk.OnHide = func() {
		if c.sfx != nil {
			c.sfx.StopVoice()
		}
	}
	c.Talk.Pointer = func() (int, int) { return c.Input.X, c.Input.Y }
	c.Talk.Sound = func(path string) {
		if c.Env.Sound != nil {
			c.Env.Sound(path)
		}
	}
	c.Chars.Login = c.Login
	c.Password = login.NewInputPassword(c.Env, a)
	c.Password.Notify = c.Login.Notify
	c.Create = login.NewCreateCharacter(c.Env, c.G, c.Net, a, content)
	c.Create.Select, c.Create.Password = c.Chars, c.Password
	c.Chars.Password = c.Password
	c.Create.Notify = c.Login.Notify
	c.lib, c.items = r.library, r.items
	if c.items != nil {
		for i := range c.Chars.Roles {
			c.Chars.Roles[i] = role.NewHuman(c.lib, c.items)
		}
		c.Create.Role.Painter = role.NewCreator(c.lib, c.items)
	}
	c.initInventory()
	c.initNotebook()
	c.initCompound()
	c.initSkills()
	c.initTeam()
	c.initPetStatus()
	c.initVehicleStatus()
	c.initTrade()
	c.initServices()
	c.initMessageBoard()
	c.initLuckyDraw()
	c.initWorldPK()
	c.initPK()
	c.initMall()
	c.initSettings(o.SettingsPath)
	c.Chars.Notify = c.Login.Notify
	c.UI.Add(c.Chars)
	c.UI.Add(c.Create)
	c.UI.Add(c.Password)
	c.Servers.Show()
	return c, nil
}

// Frame is the login phase of DXTimer1Timer.
func (c *Client) Frame() { c.frame(true) }

// frame always pumps networking, simulation and automation; background
// thumbnails render at a lower rate. Movies/minigames retain their own clocks.
func (c *Client) frame(draw bool) {
	if c.spectator != nil && !c.replaying {
		c.spectatorFrame(draw)
		return
	}
	c.beginNativeFrame()
	defer c.endNativeFrame()
	draw = draw || c.agentFrameRequested()
	requestedDraw := draw
	draw = draw || c.movie != nil || c.sport != nil || c.constellation != nil || c.fade.step > 0
	c.handleNet()
	c.agentTick()
	c.afkTick()
	if c.afk.active || c.afk.resync && !c.afk.sceneReceived {
		draw = false
	}
	// Story cinematics take ownership immediately; do not play their opening
	// seconds behind a decorative loading screen.
	if c.mapLoading.active && c.movie != nil {
		c.stopMapLoading()
	}
	if draw {
		c.Screen.Fill(image.Rect(0, 0, ScreenWidth, ScreenHeight), 0)
	}
	c.Input.Hovered = nil // FUN_0040f97c
	c.sceneFadeTick(c.Now())
	c.friendAskTick(c.Now())
	c.luckyDrawTick()
	c.inventoryPointTick()
	c.messageBoardTick()
	c.tentManufactureTick()
	c.clinicTick()
	c.teamTransferTick()
	dialogueOverlay := false
	if c.World != nil && c.fade.frozen == nil {
		c.syncWorldZoom()
		c.World.JoinTeamSelection = c.battleEntryTarget != 0 || c.pkTarget || c.joinTeamTarget || c.friendTarget || c.tradeTarget
		c.World.TeamFollowingPaused = c.battle.state.Active
		c.World.Step(c.Now())
		if !c.afk.active && !c.afk.resync {
			world.PrefetchStep(c.Assets, c.World.Walking(), c.Now())
		}
		c.waterTravelTick()
		c.remoteTick()
		c.updateFloorHover()
		if c.floorHovered != 0 || c.uiHovered || c.Talk.Contains(c.Input.X, c.Input.Y) {
			c.World.Hover(-1, -1)
		} else {
			x, y := c.World.ScenePoint(c.Input.X, c.Input.Y)
			c.World.Hover(x, y)
		}
		c.reachNPC()
		c.reachFloorItem()
		c.tentTick()
		if !c.afk.active && !c.afk.resync {
			c.syncMiniMap()
		}
		c.constellationTick(c.Now())
		c.eventTick()
		c.vacuumTick()
		c.areaTick()
		c.areaTitleTick(c.Now())
		if !c.afk.active && !c.afk.resync {
			c.ambientTick()
		}
		// The lost connection's snapshot is taken before the names and the
		// location line are drawn, so the frozen scene has neither.
		fading := c.fade.step > 0
		c.World.HideNames = c.Talk.Drawn() || fading || !c.clinicUntil.IsZero()
		c.World.Cinematic = fading
		if c.battleFrame(draw) {
			// Battle owns the scene while the map and networking keep ticking.
		} else if !c.movieFrame() && draw {
			hide := c.World.HidePlayer
			if !c.clinicUntil.IsZero() {
				c.World.HidePlayer = true
			}
			c.drawWorldScene()
			c.World.HidePlayer = hide
			c.drawClinicRest()
			c.drawFloorItemName()
			c.drawAreaTitle(c.Now())
			dialogueOverlay = true
		}
		c.sportFrame()
	} else if c.fade.frozen == nil && draw {
		c.drawBackground()
	}
	now := c.Now()
	c.battleResultsTick(now)
	c.layoutRewardNotices()
	if draw {
		c.drawSceneFade()
	}
	c.drawFade(now)
	if !c.Login.LoginTime.IsZero() && now.Sub(c.Login.LoginTime) > loginTimeout {
		c.Notices.Show(noticeTimeout, timeoutNotice, now)
		c.Login.Previous()
	}
	// Web01 (TForm1 +0x4a0) is looked up by name and is missing from this
	// client's pictures, so the original draws nothing at (0, 555).
	// A movie's game mode hides the HUD (and every other form).
	if c.movie == nil {
		c.UI.Tick()
		if draw {
			settingsVisible := c.Settings.Visible
			if c.logoutPrompt != nil {
				c.Settings.Visible = false
			}
			c.UI.Draw()
			c.Settings.Visible = settingsVisible
			if c.logoutPrompt != nil && c.logoutPrompt.Visible {
				c.Screen.FillAlpha(image.Rect(0, 0, ScreenWidth, ScreenHeight), 0, logoutShadeAlpha)
				c.logoutPrompt.Update(c.Input)
			}
			if c.Inventory != nil {
				c.Inventory.DrawDragged()
				c.Compound.DrawDragged()
				c.Services.DrawDragged()
				c.drawHotbarDrag()
				c.Social.DrawDragged()
			}
		}
	}
	if draw && c.movie != nil {
		c.UI.DrawMessageExits()
	}
	if dialogueOverlay {
		// Dialogue and confirmations cover ordinary forms, including the
		// window that opened them. Movie dialogue retains its zoomed scene pass.
		c.Talk.Draw()
		if c.Talk.Contains(c.Input.X, c.Input.Y) {
			// Let the existing dialogue click handler receive the press instead
			// of a panel control that was hit-tested underneath the overlay.
			c.Input.Hovered = nil
		}
	}
	if draw {
		c.battleOverlay()
		c.remoteInformation()
		c.Notices.Draw(c.Env, now)
		c.UI.DrawOverlayMessageExits()
	}
	c.uiHovered = c.Input.Hovered != nil
	if draw {
		c.drawConstellation(c.Now())
		c.drawMapLoading(now)
	} else {
		c.tickMapLoading(now)
	}
	c.updateCursor(now)
	if requestedDraw {
		if draw && c.afk.resync && c.afk.sceneReceived {
			c.afk.prepared = true
		}
		c.drawAFK()
	}
	c.agentCaptureFrame()
}

// drawBackground is 0x40c3c8: LogPic1.jpg through the canvas, then the
// logo against the right edge.
func (c *Client) drawBackground() {
	if c.background != nil {
		c.Screen.Draw(0, 0, c.background, false)
	}
	if c.logo == -1 {
		c.logo = c.Pics.Find("Icon_LoginLogo_1")
	}
	if c.logo != -1 {
		w, _ := c.Pics.Size(c.logo)
		c.Pics.Draw(c.Screen, c.logo, ScreenWidth-w, 0, true)
	}
}

// handleNet runs the socket events and the received packets.
func (c *Client) handleNet() {
	for _, e := range c.Net.Poll() {
		c.recordNativeNet(e)
		switch e.Kind {
		case login.StatusData:
			c.Servers.StatusReceived(e.Data)
		case login.Packet:
			c.dispatch(e.Data)
		case login.Disconnected:
			c.agentReset()
			c.disconnected()
		case login.ConnectFailed:
			c.agentReset()
			c.connectFailed()
		}
	}
}

// dispatch is the part of the packet dispatcher (FUN_002dde1c) the login
// phase reaches.
func (c *Client) dispatchNative(p []byte) {
	if c.timedStatusPacket(p) {
		return
	}
	if c.deferBattleTransitionPacket(p) {
		return
	}
	defer c.recordBattleResultsPacket(p)
	defer c.afkRecordPacket(p)
	if len(p) == 0 {
		return
	}
	if c.friendsPacket(p) {
		return
	}
	if c.guildPacket(p) {
		return
	}
	if c.servicePacket(p) {
		return
	}
	if c.tradePacket(p) {
		return
	}
	if c.teamPacket(p) {
		return
	}
	if c.hotbarPacket(p) {
		return
	}
	if c.skillPacket(p) {
		return
	}
	if c.World != nil && c.World.ApplyBattlePresence(p, c.Now()) {
		return
	}
	if c.remoteBattlePacket(p) {
		return
	}
	if c.mallPacket(p) {
		return
	}
	if c.messageBoardPacket(p) {
		return
	}
	s := p[1:]
	sub := byte(0)
	if len(s) > 0 {
		sub = s[0]
	}
	switch {
	case p[0] == protocol.CommandEventTimers && sub == protocol.EventTimersUpdate:
		c.eventTimerPacket(p)
	case p[0] == protocol.CommandLuckyDraw:
		c.luckyDrawPacket(p)
	case p[0] == protocol.CommandDiscovery:
		c.disconnectText = login.DisconnectReason(sub, 0)
	case p[0] == protocol.CommandHandshake && sub == protocol.HandshakeServerDescription:
		c.Login.ServerDescription(s)
	case p[0] == protocol.CommandHandshake && sub == handshakeWrongPassword:
		c.wrongPassword()
	case p[0] == protocol.CommandLogin && sub == protocol.LoginRoster:
		c.roster(s)
	case p[0] == protocol.CommandHandshake && sub == protocol.HandshakeWireCode3:
		// 1/3 (0x2ded1a) opens character creation; the byte after the
		// subcommand says the account already has a secret code.
		c.rememberProfileAccount()
		c.Create.Open(len(s) > 1 && s[1] != 0)
	case p[0] == protocol.CommandMapLoad:
		// AC3 (0x2dfdb3) is the player's own character: the world opens.
		c.enterWorld(s)
	case p[0] == protocol.CommandCharacterState && sub == protocol.CharacterStateWireCode3:
		// 5/3 (FUN_004381c4) fills the player's values.
		if !c.SkillState.Snapshot(p) {
			if c.Unhandled != nil {
				c.Unhandled(p)
			}
			return
		}
		c.Stats.ParseBaseStats(s)
		c.Skills.Refresh()
		c.BattleSkills.Refresh()
	case p[0] == protocol.CommandSettings:
		c.settingsPacket(p)
	case p[0] == protocol.CommandQuest || p[0] == protocol.CommandMonsterBook:
		if !c.notebookState.Apply(p) && c.Unhandled != nil {
			c.Unhandled(p)
		}
	case p[0] == protocol.CommandStoryConstellation && sub == protocol.StoryConstellationList:
		c.receiveConstellations(p)
	case p[0] == protocol.CommandStoryConstellation && sub == protocol.StoryConstellationAcquire:
		c.startConstellation(p)
	case p[0] == protocol.CommandPetControl && sub == protocol.PetControlVehiclePlaced:
		c.placeVehiclePacket(p)
	case p[0] == protocol.CommandPetControl && sub == protocol.PetControlVehicleProgress:
		c.vehicleProgress(p)
	case p[0] == protocol.CommandPetControl && (sub == protocol.PetControlVehicleMount || sub == protocol.PetControlWireCode11 || sub == protocol.PetControlRemoveVehicle || sub == protocol.PetControlVehiclePosition):
		c.vehiclePacket(p)
	case p[0] == protocol.CommandPetControl && sub == protocol.PetControlWireCode8:
		if c.World != nil {
			before := c.InventoryState.Pets
			if c.InventoryState.ApplyPetList(p) {
				c.announceNewPets(before)
				c.assignPetSkills()
				c.Skills.Refresh()
				c.BattleSkills.Refresh()
			} else if c.Unhandled != nil {
				c.Unhandled(p)
			}
		}
	case p[0] == protocol.CommandPetControl && sub == protocol.PetControlPetSlot:
		if c.World != nil && len(p) == 7 && binary.LittleEndian.Uint32(p[2:]) == c.World.Player.ID && p[6] >= 1 && p[6] <= game.MaxPets {
			c.InventoryState.Pets[p[6]-1] = inventory.UsePet{}
			c.Skills.Refresh()
			c.BattleSkills.Refresh()
		}
	case p[0] == protocol.CommandInventory:
		c.inventoryPacket(p)
	case p[0] == protocol.CommandStats && sub == protocol.StatsWireCode2:
		if c.World != nil {
			if c.InventoryState.ApplyPetStat(p) {
				c.Skills.Refresh()
				c.BattleSkills.Refresh()
			} else if c.Unhandled != nil {
				c.Unhandled(p)
			}
		}
	case p[0] == protocol.CommandStats && sub == protocol.StatsStatUpdate && len(s) >= statUpdateBytes && (len(s) < statTargetEnd || binary.LittleEndian.Uint32(s[statTargetOffset:]) == 0):
		// 8/1 (FUN_00416ebc): stat ID, a kind byte, then the value.
		c.Stats.Apply(s[1], binary.LittleEndian.Uint32(s[3:]))
		if s[1] == world.StatPoints && c.Inventory != nil {
			c.Inventory.AllocationReply()
		}
	case p[0] == protocol.CommandGold && sub == protocol.GoldBalance && len(s) >= 5:
		c.Stats.Gold = binary.LittleEndian.Uint32(s[1:])
	case p[0] == protocol.CommandChat && sub <= protocol.ChatAllyMessage:
		c.receiveChat(sub, s)
	case p[0] == protocol.CommandChat && sub == protocol.ChatHeadBanner:
		// 2/16 (0x2dfd44): an ID, then text for the notice board.
		if len(s) > chatIDEnd {
			c.Notices.Show(s[chatIDEnd:], chatNoticeFor, c.Now())
			c.luckyDrawNotice(s[chatIDEnd:])
		}
	case p[0] == protocol.CommandPresence:
		c.receivePresence(s)
	case p[0] == protocol.CommandPose:
		c.receivePose(s)
	case p[0] == protocol.CommandCharacterState && sub == protocol.CharacterStateModelTransform:
		c.receiveModelTransform(p)
	case p[0] == protocol.CommandCharacterState && sub == protocol.CharacterStateShapeshift:
		c.receiveShapeshift(p)
	case p[0] == protocol.CommandCharacterState && sub == protocol.CharacterStateEquipmentSnapshot:
		if c.World != nil {
			c.World.ApplyPeerEquipment(s[1:])
		}
	case p[0] == protocol.CommandCharacterState && sub == protocol.CharacterStateSpriteRefresh:
		if len(s) == 6 && c.World != nil {
			if peer := c.World.Peers[binary.LittleEndian.Uint32(s[1:])]; peer != nil {
				world.Dress(peer.Role, peer.Player)
			}
		}
	case p[0] == protocol.CommandAppearance:
		c.peerAppears(s)
	case p[0] == protocol.CommandMovement && sub == protocol.MovementMove:
		if id, _, _, ok := world.ParseMove(s); ok && c.World != nil && id != c.World.Player.ID {
			c.World.ApplyPeerMovement(s, c.Now())
		}
	case p[0] == protocol.CommandMovement && sub == protocol.MovementMovementLock && len(s) >= 2:
		c.held = s[1] != 0
		if c.held && c.World != nil {
			c.World.StopWalk()
		}
	case p[0] == protocol.CommandEvent && sub >= protocol.EventActorClick && sub <= eventLastFrame:
		c.eventFrame(s)
	case p[0] == protocol.CommandEvent && sub == protocol.EventClose:
		c.eventClose()
	case p[0] == protocol.CommandEvent && sub == protocol.EventResume:
		c.eventResume()
	case p[0] == protocol.CommandEvent && stepDone(sub):
		// 20/10 and its twins finish the step (+0x7108): the frame loop
		// acknowledges it with 20/6, which moves server-driven sequences
		// such as the beach rescue along.
		c.event.done = true
	case p[0] == protocol.CommandMovie:
		if !c.moviePacket(p) && c.Unhandled != nil {
			c.Unhandled(p)
		}
	case p[0] == protocol.CommandMinigame && sub == protocol.MinigameStart:
		c.startSport(s)
	case p[0] == protocol.CommandArcadeGame:
		if c.sport != nil {
			if g, ok := c.sport.game.(interface{ Receive([]byte, time.Time) bool }); ok {
				g.Receive(s, c.Now())
			}
		}
	case p[0] == protocol.CommandMinigame && sub == protocol.MinigameEnd:
		c.endSport()
	case p[0] == protocol.CommandCharacterSelection && sub == protocol.CharacterSelectionMallBalance && c.sport != nil:
		c.sportBalance(s)
	case p[0] == protocol.CommandTent || p[0] == protocol.CommandTentFurniture:
		if !c.tentPacket(p) && c.Unhandled != nil {
			c.Unhandled(p)
		}
	case p[0] == protocol.CommandTentManufacture:
		if !c.tentManufacturePacket(p) && c.Unhandled != nil {
			c.Unhandled(p)
		}
	case p[0] == protocol.CommandPosition:
		c.tentFloorPacket(s)
		if id, mapID, x, y, ok := world.ParsePlace(s); ok && c.World != nil {
			if id == c.World.Player.ID && mapID == c.World.Player.Map {
				c.rememberVehiclePosition(id)
				c.waterTravel = waterTravelState{}
				c.World.Relocate(image.Pt(x, y))
				c.resetGroundHold()
			} else if id != c.World.Player.ID {
				c.rememberVehiclePosition(id)
				c.World.PlacePeer(id, x, y)
			}
		}
	case p[0] == protocol.CommandMapAcknowledgment:
		// AC12 (0x2e20cf) places the player on a map.
		c.warp(s)
	case p[0] == protocol.CommandCharacterState && sub == protocol.CharacterStateRefresh:
		// 5/4 (FUN_002dde1c's 5/4 case) marks the map ready.
		c.mapReady = true
	case p[0] == protocol.CommandScene && sub == protocol.SceneActorState:
		// AC22:1 (FUN_00408054) sets an NPC's frame; an opening prop sounds
		// once the map is ready.
		if c.World != nil {
			if snd := c.World.ApplyActorState(s[1:]); snd != 0 && c.mapReady && c.Env.Sound != nil {
				c.Env.Sound(numberedSound(int(snd)))
			}
		}
	case p[0] == protocol.CommandScene && sub == protocol.SceneActorWalk:
		// Native AC22:2, dispatch 0x002e55fc -> FUN_0041869c.
		if c.World != nil && !c.World.ApplyActorWalk(s[1:], c.Now()) && c.Unhandled != nil {
			c.Unhandled(p)
		}
	case p[0] == protocol.CommandScene && (sub == protocol.SceneActorExpression || sub == protocol.SceneActorAnimation):
		if c.World != nil && !c.World.ApplyNPCPresentation(sub, s[1:], c.Now()) && c.Unhandled != nil {
			c.Unhandled(p)
		}
	case p[0] == protocol.CommandScene && sub == protocol.SceneActorAction:
		// AC22:12 (FUN_00459d88) sets a minimap sign.
		if c.World != nil && !c.World.ApplySign(s[1:]) && c.Unhandled != nil {
			c.Unhandled(p)
		}
	case p[0] == protocol.CommandScene && sub == protocol.SceneActorPosition:
		// AC22:4 (FUN_0038cf30) moves, shows and hides map NPCs.
		if c.World != nil {
			c.World.ApplyActorPositions(s[1:])
		}
	case p[0] == protocol.CommandScene && sub == protocol.SceneActorPose:
		if c.World != nil && !c.World.ApplyActorPose(s[1:]) && c.Unhandled != nil {
			c.Unhandled(p)
		}
	case p[0] == protocol.CommandCharacterSelection && sub == protocol.CharacterSelectionDelete:
		// 35/2 (0x2eab55) reports a deletion.
		c.Chars.DeleteResult(s[1:])
	case p[0] == protocol.CommandCharacterCreation && sub == protocol.CharacterCreationCheckName:
		// 9/3 (0x2e1884) answers the name check.
		if len(s) > 1 {
			c.Create.NameResult(s[1])
		}
	default:
		if c.Unhandled != nil {
			c.Unhandled(p)
		}
	}
}

// enterWorld loads the player's map and replaces the login screens with
// the world view.
func (c *Client) enterWorld(p []byte) {
	c.resetTentScene()
	c.openTentItem = 0
	c.mapReady = false
	c.placedVehicles = nil
	c.floorItems = nil
	c.floorPendingPickup = 0
	c.floorHovered = 0
	c.worldItemFlights = nil
	c.acquisitionActor = 0
	c.vehicleEffects = vehicleEffectState{}
	c.waterTravel = waterTravelState{}
	pl, err := world.ParseSelf(p)
	if err != nil {
		c.Notices.Show([]byte(err.Error()), 3*time.Second, c.Now())
		return
	}
	if c.sceneNames == nil {
		c.resources.loadScenes(c.Assets)
		c.sceneNames, c.mapScenes = c.resources.sceneNames, c.resources.mapScenes
	}
	var body login.RoleView
	if c.lib != nil {
		body = role.NewHuman(c.lib, c.items)
	}
	w, err := world.New(c.Env, c.Assets, pl, body, c.sceneNames, func(m uint16) uint16 { return c.mapScenes[m] })
	if err != nil {
		c.Notices.Show([]byte(err.Error()), 3*time.Second, c.Now())
		return
	}
	c.loadNPCs(w)
	c.attachWeather(w)
	w.OnLeg = c.sendLeg
	w.Now = func() time.Time { return c.Now() }
	c.MainStatus.Portrait = w.Body
	c.G.InGame = true
	c.UI.HideAll()
	c.World = w
	c.resetInventory(pl)
	c.queueAreaTitle()
	c.playMapMusic()
	c.MainStatus.Show()
	c.FuncButtons.Show()
	c.MainButtons.Show()
	c.HotKeys.Show()
	c.ChatBar.Show()
	c.Chat.Show()
	c.setupMiniMap()
	c.welcome()
}

// shadowArchive holds the ground shadow pictures (pic\images.BMg).
const shadowArchive = "images"

// itemExport is the extracted Item.Dat (data/item_data.json).
const itemExport = "item_data.json"

// handshakeWrongPassword is 1/6 (case at 0x2deded). It is not yet named in
// internal/protocol.
const handshakeWrongPassword = 6

// wrongPassword is 1/6: the account form returns with both fields
// cleared. The login timer keeps running, as in the original.
func (c *Client) wrongPassword() {
	c.clearProfileAccount()
	if c.G.InGame {
		return
	}
	c.Login.Show()
	c.Login.Account.SetText(nil)
	c.Login.Password.SetText(nil)
	c.Notices.Show(noticeWrongPassword, wrongPasswordNotice, c.Now())
}

// roster is 63/1 (0x2ed7ec): the character selection opens
// (FUN_00402468) and a remembered account is saved.
func (c *Client) roster(s []byte) {
	c.eventTimers = nil
	c.rememberProfileAccount()
	c.Chars.Roster(s)
	if c.Login.Remember {
		c.Login.Account.AddItem(c.Login.Account.Text)
		c.Login.Account.Save(c.Login.Account.Entries())
	}
}

// connectFailed is ClientSocket1Error (0x49887c).
func (c *Client) connectFailed() {
	c.Net.Close()
	if !c.Servers.Visible {
		c.Notices.Show(noticeConnection, 3*time.Second, c.Now())
		c.Servers.Show()
	}
}

const statTargetOffset, statTargetEnd = 7, 11 // AC8:1 target after stat, kind and value; zero denotes self.

func init() {
	localization.Register(func() {
		noticeConnection = []byte(localization.UI("ui.app.connection_lost_6c44751e"))
		noticeTimeout = []byte(localization.UI("ui.app.can_t_reach_login_server_4b5afe9e"))
		noticeWrongPassword = []byte(localization.UI("ui.app.password_wrong_4f29668a"))
	})
}

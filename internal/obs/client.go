// Package obs a bridge és az OBS közötti obs-websocket v5 kapcsolatot kezeli,
// és az OBS eseményei alapján gyorsítótárazza az OBS állapotát.
package obs

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/andreykaipov/goobs"
	"github.com/andreykaipov/goobs/api/requests/scenes"
	"github.com/andreykaipov/goobs/api/typedefs"
)

var (
	// ErrNotConnected: nincs élő kapcsolat az OBS-hez.
	ErrNotConnected = errors.New("nincs kapcsolat az OBS-hez")
	// ErrUnknownScene: a megadott UUID-val nincs jelenet az OBS-ben.
	ErrUnknownScene = errors.New("ismeretlen jelenet")
	// ErrStudioModeOff: a művelet csak Stúdió módban értelmezhető.
	ErrStudioModeOff = errors.New("az OBS nincs Stúdió módban")
)

// RequestError: az OBS elutasította a kérést.
type RequestError struct{ Err error }

func (e *RequestError) Error() string { return "az OBS elutasította a kérést: " + e.Err.Error() }
func (e *RequestError) Unwrap() error { return e.Err }

// Scene egy OBS jelenet.
type Scene struct {
	UUID string `json:"uuid"`
	Name string `json:"name"`
	// Hidden: a Beállításokban elrejtett jelenet; a vezérlő oldal nem mutatja.
	Hidden bool `json:"hidden"`
}

// ErrorCode a kapcsolat hiányának géppel feldolgozható oka.
type ErrorCode string

// A kapcsolat hiányának okai.
const (
	CodeNotConfigured         ErrorCode = "not_configured"
	CodeConnecting            ErrorCode = "connecting"
	CodeUnreachable           ErrorCode = "unreachable"
	CodeAuthFailed            ErrorCode = "auth_failed"
	CodeUnsupportedVersion    ErrorCode = "unsupported_version"
	CodePasswordUndecryptable ErrorCode = "password_undecryptable"
	CodeDisconnected          ErrorCode = "disconnected"
	CodeClosed                ErrorCode = "closed"
)

// Target a csatlakozás célja.
type Target struct {
	// Address az OBS címe host:port formában; üres, ha nincs beállítva.
	Address  string
	Password string
	// PasswordUndecryptable igaz, ha a tárolt jelszó nem fejthető vissza;
	// ilyenkor a kliens nem próbál csatlakozni.
	PasswordUndecryptable bool
}

// State az OBS gyorsítótárazott állapota.
type State struct {
	Connected bool `json:"connected"`
	// Error a kapcsolat hiányának magyar nyelvű oka, ha Connected=false.
	Error string `json:"error,omitempty"`
	// ErrorCode a kapcsolat hiányának oka géppel feldolgozható formában.
	ErrorCode ErrorCode `json:"errorCode,omitempty"`
	// Scenes az OBS jelenetlistájának sorrendjében (felülről lefelé).
	Scenes           []Scene `json:"scenes"`
	ProgramSceneUUID string  `json:"programSceneUuid"`
	// StudioMode igaz, ha az OBS Stúdió módban van.
	StudioMode bool `json:"studioMode"`
	// PreviewSceneUUID az előnézeti jelenet; Stúdió mód nélkül üres.
	PreviewSceneUUID string `json:"previewSceneUuid"`
	// ItemsSceneUUID annak a (szerkesztett) jelenetnek a UUID-ja, amelynek az
	// elemeit az Items tartalmazza.
	ItemsSceneUUID string      `json:"itemsSceneUuid"`
	Items          []SceneItem `json:"items"`
	// Inputs az audio források, az OBS inputlistájának sorrendjében.
	Inputs []Input     `json:"inputs"`
	Stream OutputState `json:"stream"`
	Record RecordState `json:"record"`
}

// Client az OBS kapcsolatot és az állapot-gyorsítótárat fogja össze.
// Párhuzamos használatra biztonságos.
type Client struct {
	timeout time.Duration

	// MinBackoff és MaxBackoff az újracsatlakozási szünetek határai (Run).
	MinBackoff time.Duration
	MaxBackoff time.Duration
	// SyncInterval: aktív stream vagy felvétel esetén ilyen gyakran
	// szinkronizálja az időtartamot az OBS-sel.
	SyncInterval time.Duration

	mu         sync.Mutex
	target     Target
	reconfig   chan struct{} // SetTarget jelez rajta a Run-nak
	conn       *goobs.Client
	lastErr    string
	lastCode   ErrorCode
	scenes     []Scene
	program    string
	studioMode bool
	preview    string
	stream     outputCache
	record     outputCache
	recordFile string // az aktuális vagy utolsó felvétel fájlneve
	inputs     []Input
	// hiddenScenes és hiddenInputs az elrejtett UUID-k (a konfigból).
	hiddenScenes map[string]bool
	hiddenInputs map[string]bool
	itemsScene   string
	items        []SceneItem
	subscribers  map[chan struct{}]struct{}
}

// New létrehoz egy jelszó nélküli klienst a megadott címhez.
func New(addr string) *Client {
	return NewWithTarget(Target{Address: addr})
}

// NewWithTarget létrehoz egy klienst a megadott célhoz. A csatlakozást a Run
// (folyamatos újrapróbálással) vagy a Connect (egyetlen kísérlet) végzi.
func NewWithTarget(t Target) *Client {
	c := &Client{
		timeout:      5 * time.Second,
		MinBackoff:   2 * time.Second,
		MaxBackoff:   30 * time.Second,
		SyncInterval: 10 * time.Second,
		target:       t,
		reconfig:     make(chan struct{}, 1),
		subscribers:  map[chan struct{}]struct{}{},
	}
	c.lastCode, c.lastErr = targetProblem(t)
	if c.lastCode == "" {
		c.lastCode, c.lastErr = CodeConnecting, "csatlakozás az OBS-hez…"
	}
	return c
}

// SetTarget új célt állít be. A Run bontja a meglévő kapcsolatot, és azonnal
// az új adatokkal csatlakozik.
func (c *Client) SetTarget(t Target) {
	c.mu.Lock()
	c.target = t
	c.mu.Unlock()
	select {
	case c.reconfig <- struct{}{}:
	default:
	}
}

func (c *Client) currentTarget() Target {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.target
}

// targetProblem megmondja, miért nem lehet a céllal csatlakozni (üres, ha lehet).
func targetProblem(t Target) (ErrorCode, string) {
	switch {
	case t.Address == "":
		return CodeNotConfigured, "Az OBS címe nincs beállítva."
	case t.PasswordUndecryptable:
		return CodePasswordUndecryptable, "A tárolt OBS jelszó ezen a gépen nem fejthető vissza; add meg újra a Beállításokban."
	}
	return "", ""
}

// Subscribe értesítést kér az állapot minden változásáról. A csatornán érkező
// jelzés csak annyit jelent, hogy érdemes újra lekérni a State-et; a gyors
// egymásutáni változások egy jelzésbe olvadhatnak. A visszaadott függvény
// leiratkozik.
func (c *Client) Subscribe() (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	c.mu.Lock()
	c.subscribers[ch] = struct{}{}
	c.mu.Unlock()
	return ch, func() {
		c.mu.Lock()
		delete(c.subscribers, ch)
		c.mu.Unlock()
	}
}

// notify minden feliratkozónak jelez, blokkolás nélkül.
func (c *Client) notify() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for ch := range c.subscribers {
		select {
		case ch <- struct{}{}:
		default: // már van függő jelzés
		}
	}
}

func (c *Client) current() *goobs.Client {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.conn
}

// State a gyorsítótárazott állapot másolatát adja vissza.
func (c *Client) State() State {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := State{
		Connected: c.conn != nil,
		Scenes:    append([]Scene{}, c.scenes...),
		Inputs:    append([]Input{}, c.inputs...),
		Items:     append([]SceneItem{}, c.items...),
	}
	for i := range s.Scenes {
		s.Scenes[i].Hidden = c.hiddenScenes[s.Scenes[i].UUID]
	}
	for i := range s.Inputs {
		s.Inputs[i].Hidden = c.hiddenInputs[s.Inputs[i].UUID]
	}
	if s.Connected {
		now := time.Now()
		s.ProgramSceneUUID = c.program
		s.ItemsSceneUUID = c.itemsScene
		s.StudioMode = c.studioMode
		if c.studioMode {
			s.PreviewSceneUUID = c.preview
		}
		s.Stream = c.stream.state(now)
		s.Record = c.recordStateLocked(now)
	} else {
		s.Error = c.lastErr
		s.ErrorCode = c.lastCode
		s.Scenes = []Scene{}
		s.Inputs = []Input{}
		s.Items = []SceneItem{}
	}
	return s
}

// Refresh újra lekéri a jelenetlistát és az élő jelenetet az OBS-től.
func (c *Client) Refresh() error {
	conn := c.current()
	if conn == nil {
		return ErrNotConnected
	}
	return c.refresh(conn)
}

// refresh a megadott kapcsolaton kéri le a jelenetlistát és a Stúdió mód
// állapotát; a csatlakozás még azelőtt használja, hogy a kapcsolat aktuálissá
// válna.
func (c *Client) refresh(conn *goobs.Client) error {
	studio, err := conn.Ui.GetStudioModeEnabled()
	if err != nil {
		return c.requestErr(err)
	}
	resp, err := conn.Scenes.GetSceneList()
	if err != nil {
		return c.requestErr(err)
	}

	c.mu.Lock()
	c.scenes = sceneList(resp.Scenes)
	c.program = resp.CurrentProgramSceneUuid
	c.studioMode = studio.StudioModeEnabled
	c.preview = resp.CurrentPreviewSceneUuid
	c.mu.Unlock()
	c.notify()
	return nil
}

// sceneList az OBS jelenetlistáját a felület sorrendjére alakítja: az OBS
// alulról felfelé indexel, a felület felülről lefelé mutatja a jeleneteket.
func sceneList(in []*typedefs.Scene) []Scene {
	sorted := append(in[:0:0], in...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].SceneIndex > sorted[j].SceneIndex })
	list := make([]Scene, 0, len(sorted))
	for _, s := range sorted {
		list = append(list, Scene{UUID: s.SceneUuid, Name: s.SceneName})
	}
	return list
}

// SelectScene kiválasztja a megadott UUID-jú jelenetet: Stúdió mód nélkül
// élőbe küldi, Stúdió módban az előnézeti jelenetet állítja be.
func (c *Client) SelectScene(uuid string) error {
	conn := c.current()
	if conn == nil {
		return ErrNotConnected
	}
	// A jelenetlista és a Stúdió mód friss állapota alapján döntünk, hogy egy
	// elavult gyorsítótár ne küldje élőbe a jelenetet Stúdió módban.
	if err := c.refresh(conn); err != nil {
		return err
	}
	if !c.hasScene(uuid) {
		return ErrUnknownScene
	}

	c.mu.Lock()
	studio := c.studioMode
	c.mu.Unlock()

	if studio {
		if _, err := conn.Scenes.SetCurrentPreviewScene(
			scenes.NewSetCurrentPreviewSceneParams().WithSceneUuid(uuid),
		); err != nil {
			return c.requestErr(err)
		}
		c.setPreview(uuid)
		c.refreshItemsIfEditedChanged()
		return nil
	}

	if _, err := conn.Scenes.SetCurrentProgramScene(
		scenes.NewSetCurrentProgramSceneParams().WithSceneUuid(uuid),
	); err != nil {
		return c.requestErr(err)
	}
	// Az OBS eseményt is küld a váltásról; a gyorsítótárat azonnal frissítjük,
	// hogy a válasz már az új állapotot tükrözze.
	c.setProgram(uuid)
	c.refreshItemsIfEditedChanged()
	return nil
}

// Transition Stúdió módban az OBS aktuális átmenetével élőbe küldi az
// előnézeti jelenetet. Stúdió mód nélkül ErrStudioModeOff-ot ad.
func (c *Client) Transition() error {
	conn := c.current()
	if conn == nil {
		return ErrNotConnected
	}
	studio, err := conn.Ui.GetStudioModeEnabled()
	if err != nil {
		return c.requestErr(err)
	}
	if !studio.StudioModeEnabled {
		c.setStudioMode(false)
		return ErrStudioModeOff
	}
	if _, err := conn.Transitions.TriggerStudioModeTransition(); err != nil {
		return c.requestErr(err)
	}
	// Az élő (és az előnézeti) jelenet változását az OBS eseményei jelzik.
	return nil
}

func (c *Client) setPreview(uuid string) {
	c.mu.Lock()
	changed := c.preview != uuid
	c.preview = uuid
	c.mu.Unlock()
	if changed {
		c.notify()
	}
}

func (c *Client) setStudioMode(enabled bool) {
	c.mu.Lock()
	changed := c.studioMode != enabled
	c.studioMode = enabled
	if !enabled {
		c.preview = ""
	}
	c.mu.Unlock()
	if changed {
		c.notify()
	}
}

func (c *Client) setProgram(uuid string) {
	c.mu.Lock()
	changed := c.program != uuid
	c.program = uuid
	c.mu.Unlock()
	if changed {
		c.notify()
	}
}

func (c *Client) hasScene(uuid string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, s := range c.scenes {
		if s.UUID == uuid {
			return true
		}
	}
	return false
}

// requestErr eldönti, hogy egy sikertelen kérés a kapcsolat megszakadása vagy
// az OBS elutasítása miatt hiúsult-e meg.
func (c *Client) requestErr(err error) error {
	// A goobs a lezárt kapcsolaton küldött kérésre "already disconnected" hibát ad,
	// még mielőtt a figyelő goroutine nil-re állítaná a kapcsolatot.
	if c.current() == nil || strings.Contains(err.Error(), "disconnected") {
		return fmt.Errorf("%w: %v", ErrNotConnected, err)
	}
	return &RequestError{Err: err}
}

// SetHidden beállítja az elrejtett jelenetek és audio források UUID-jait.
func (c *Client) SetHidden(scenes, inputs []string) {
	toSet := func(list []string) map[string]bool {
		m := make(map[string]bool, len(list))
		for _, u := range list {
			m[u] = true
		}
		return m
	}
	c.mu.Lock()
	c.hiddenScenes = toSet(scenes)
	c.hiddenInputs = toSet(inputs)
	c.mu.Unlock()
	c.notify()
}

// Notify értesíti a feliratkozókat; akkor kell, ha az állapotot a kliensen
// kívüli adat (pl. a konfig) változtatja meg.
func (c *Client) Notify() { c.notify() }

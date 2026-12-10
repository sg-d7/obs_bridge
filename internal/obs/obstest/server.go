// Package obstest egy hamis obs-websocket v5 szervert ad a tesztekhez, így a
// bridge valódi OBS nélkül is ellenőrizhető.
package obstest

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math"
	"net"
	"net/http"
	"sync"
	"testing"

	"github.com/gorilla/websocket"
)

// obs-websocket kérésállapot-kódok.
const (
	StatusSuccess              = 100
	StatusUnknownRequestType   = 204
	StatusOutputRunning        = 500
	StatusOutputNotRunning     = 501
	StatusOutputPaused         = 502
	StatusOutputNotPaused      = 503
	StatusStudioModeNotActive  = 506
	StatusResourceNotFound     = 600
	StatusInvalidResourceState = 604
)

// Scene egy hamis jelenet.
type Scene struct {
	UUID string
	Name string
}

// Input egy hamis OBS input. A HasAudio=false inputokra (pl. képforrás) a
// hangerő-lekérdezés hibát ad, mint a valódi OBS-ben.
type Input struct {
	UUID     string
	Name     string
	HasAudio bool
	Muted    bool
	VolumeDb float64
}

// Item egy hamis jelenetelem. Ha Children nem nil, az elem csoport; ha
// IsScene igaz, beágyazott jelenet (amelynek elemeit a bridge nem bontja ki).
type Item struct {
	ID       int
	Name     string
	Enabled  bool
	IsScene  bool
	Children []Item
}

// Request egy, a szerverhez beérkezett kérés.
type Request struct {
	Type string
	Data json.RawMessage
}

type failure struct {
	code    int
	comment string
}

// conn egy kliens kapcsolata; az írásokat zár védi, mert a kérések válaszai és
// az események különböző goroutine-okból mennek ki.
type conn struct {
	ws *websocket.Conn
	mu sync.Mutex
}

func (c *conn) send(op int, d any) error {
	raw, err := json.Marshal(d)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ws.WriteJSON(message{Op: op, D: raw})
}

// Server a hamis OBS. Párhuzamos használatra biztonságos.
type Server struct {
	addr string

	mu       sync.Mutex
	listener net.Listener
	httpSrv  *http.Server
	scenes   []Scene // az OBS felületén látható sorrendben, felülről lefelé
	program  string
	studio   bool   // Stúdió mód
	preview  string // előnézeti jelenet (csak Stúdió módban)
	inputs   []Input
	items    map[string][]Item // jelenet UUID → elemek (felülről lefelé)
	// lastItem az utoljára módosított elem helye (az eseményhez).
	lastItem struct {
		sceneUUID, sceneName string
		id                   int
		enabled              bool
	}
	// lastInput az utoljára módosított input UUID-ja (az eseményekhez).
	lastInput string
	requests  []Request
	failures  map[string]failure
	conns     map[*conn]struct{}
	password  string // üres: nincs hitelesítés
	wsVer     string // a jelentett obs-websocket verzió
	attempts  int    // a beérkezett WebSocket kapcsolatok száma

	stream output
	record output
	// recordPath a következő felvétel fájlútvonala; üres esetén az OBS nem
	// küld útvonalat az indítási eseményben.
	recordPath string
}

// output egy hamis kimenet (stream vagy felvétel) állapota.
type output struct {
	active     bool
	paused     bool
	durationMs float64
}

// event egy, a kérésre adott válasz után kiküldendő esemény.
type event struct {
	typ  string
	data any
}

// New elindít egy hamis OBS szervert; a teszt végén automatikusan leáll.
func New(t testing.TB) *Server {
	t.Helper()
	s := &Server{failures: map[string]failure{}, conns: map[*conn]struct{}{}, wsVer: "5.5.0"}
	if err := s.listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Stop)
	return s
}

func (s *Server) listen(addr string) error {
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: http.HandlerFunc(s.handle)}
	s.mu.Lock()
	s.addr = l.Addr().String()
	s.listener = l
	s.httpSrv = srv
	s.mu.Unlock()
	go srv.Serve(l)
	return nil
}

// Addr a szerver címe host:port formában; Stop és Start után is ugyanaz.
func (s *Server) Addr() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.addr
}

// Stop leállítja a szervert, és bontja a kapcsolatokat (mintha az OBS leállna).
func (s *Server) Stop() {
	s.mu.Lock()
	srv := s.httpSrv
	s.httpSrv = nil
	conns := s.conns
	s.conns = map[*conn]struct{}{}
	s.mu.Unlock()
	if srv != nil {
		srv.Close()
	}
	for c := range conns {
		c.ws.Close()
	}
}

// Start a Stop után ugyanazon a címen újraindítja a szervert.
func (s *Server) Start(t testing.TB) {
	t.Helper()
	if err := s.listen(s.Addr()); err != nil {
		t.Fatal(err)
	}
}

// SetPassword hitelesítést kér a kliensektől a megadott jelszóval (üres: nincs hitelesítés).
func (s *Server) SetPassword(password string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.password = password
}

// SetWebSocketVersion beállítja a jelentett obs-websocket verziót.
func (s *Server) SetWebSocketVersion(v string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.wsVer = v
}

// ConnectionAttempts a szerverhez eddig beérkezett WebSocket kapcsolatok száma.
func (s *Server) ConnectionAttempts() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.attempts
}

// SetScenes beállítja a jelenetlistát (felülről lefelé), és az élő jelenetet az elsőre állítja.
func (s *Server) SetScenes(scenes ...Scene) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.scenes = append([]Scene{}, scenes...)
	s.program = ""
	if len(scenes) > 0 {
		s.program = scenes[0].UUID
	}
}

// ProgramScene az élő jelenet UUID-ja.
func (s *Server) ProgramScene() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.program
}

// SwitchProgramScene úgy váltja az élő jelenetet, mintha az OBS-ben váltották
// volna, és elküldi a CurrentProgramSceneChanged eseményt.
func (s *Server) SwitchProgramScene(uuid string) {
	s.mu.Lock()
	s.program = uuid
	name := s.sceneNameLocked(uuid)
	s.mu.Unlock()
	s.Emit("CurrentProgramSceneChanged", map[string]any{"sceneName": name, "sceneUuid": uuid})
}

// AddScene a lista tetejére vesz fel egy jelenetet, és elküldi a SceneCreated eseményt.
func (s *Server) AddScene(sc Scene) {
	s.mu.Lock()
	s.scenes = append([]Scene{sc}, s.scenes...)
	s.mu.Unlock()
	s.Emit("SceneCreated", map[string]any{"sceneName": sc.Name, "sceneUuid": sc.UUID, "isGroup": false})
}

// RenameScene átnevez egy jelenetet, és elküldi a SceneNameChanged eseményt.
func (s *Server) RenameScene(uuid, name string) {
	s.mu.Lock()
	old := s.sceneNameLocked(uuid)
	for i := range s.scenes {
		if s.scenes[i].UUID == uuid {
			s.scenes[i].Name = name
		}
	}
	s.mu.Unlock()
	s.Emit("SceneNameChanged", map[string]any{"oldSceneName": old, "sceneName": name, "sceneUuid": uuid})
}

func (s *Server) sceneNameLocked(uuid string) string {
	for _, sc := range s.scenes {
		if sc.UUID == uuid {
			return sc.Name
		}
	}
	return ""
}

// Emit egy OBS eseményt küld minden kapcsolódott kliensnek.
func (s *Server) Emit(eventType string, data any) {
	s.mu.Lock()
	conns := make([]*conn, 0, len(s.conns))
	for c := range s.conns {
		conns = append(conns, c)
	}
	s.mu.Unlock()
	for _, c := range conns {
		_ = c.send(5, map[string]any{"eventType": eventType, "eventIntent": 1 << 2, "eventData": data})
	}
}

// Fail beállítja, hogy a megadott típusú kérések a kóddal és üzenettel hiúsuljanak meg.
func (s *Server) Fail(requestType string, code int, comment string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failures[requestType] = failure{code, comment}
}

// Requests a beérkezett kéréseket adja vissza érkezési sorrendben.
func (s *Server) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Request{}, s.requests...)
}

// RequestsOf a megadott típusú beérkezett kéréseket adja vissza.
func (s *Server) RequestsOf(requestType string) []Request {
	var out []Request
	for _, r := range s.Requests() {
		if r.Type == requestType {
			out = append(out, r)
		}
	}
	return out
}

var upgrader = websocket.Upgrader{
	Subprotocols: []string{"obswebsocket.json"},
	CheckOrigin:  func(*http.Request) bool { return true },
}

type message struct {
	Op int             `json:"op"`
	D  json.RawMessage `json:"d"`
}

func (s *Server) handle(w http.ResponseWriter, r *http.Request) {
	ws, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	c := &conn{ws: ws}
	s.mu.Lock()
	s.attempts++
	password, wsVer := s.password, s.wsVer
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.conns, c)
		s.mu.Unlock()
		ws.Close()
	}()

	const salt, challenge = "c2FsdA==", "Y2hhbGxlbmdl"
	hello := map[string]any{"obsWebSocketVersion": wsVer, "rpcVersion": 1}
	if password != "" {
		hello["authentication"] = map[string]string{"challenge": challenge, "salt": salt}
	}
	if err := c.send(0, hello); err != nil {
		return
	}

	for {
		var msg message
		if err := ws.ReadJSON(&msg); err != nil {
			return
		}
		switch msg.Op {
		case 1: // Identify
			var id struct {
				Authentication string `json:"authentication"`
			}
			_ = json.Unmarshal(msg.D, &id)
			if password != "" && id.Authentication != authResponse(password, salt, challenge) {
				c.mu.Lock()
				_ = ws.WriteMessage(websocket.CloseMessage,
					websocket.FormatCloseMessage(4009, "Authentication failed."))
				c.mu.Unlock()
				return
			}
			// Az eseményeket csak az azonosítás után kapja meg a kliens.
			s.mu.Lock()
			s.conns[c] = struct{}{}
			s.mu.Unlock()
			if err := c.send(2, map[string]any{"negotiatedRpcVersion": 1}); err != nil {
				return
			}
		case 6: // Request
			var req struct {
				RequestType string          `json:"requestType"`
				RequestID   string          `json:"requestId"`
				RequestData json.RawMessage `json:"requestData"`
			}
			if err := json.Unmarshal(msg.D, &req); err != nil {
				return
			}
			code, comment, data, evs := s.respond(req.RequestType, req.RequestData)
			status := map[string]any{"result": code == StatusSuccess, "code": code}
			if comment != "" {
				status["comment"] = comment
			}
			resp := map[string]any{
				"requestType":   req.RequestType,
				"requestId":     req.RequestID,
				"requestStatus": status,
			}
			if data != nil {
				resp["responseData"] = data
			}
			if err := c.send(7, resp); err != nil {
				return
			}
			// Az OBS a kérés hatására bekövetkező állapotváltozásokról a válasz
			// után eseményt küld.
			for _, e := range evs {
				s.Emit(e.typ, e.data)
			}
		}
	}
}

// respond egy kérést dolgoz fel, és visszaadja az állapotkódot, a megjegyzést,
// a választ és a válasz után kiküldendő eseményeket.
func (s *Server) respond(requestType string, data json.RawMessage) (int, string, any, []event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	code, comment, resp := s.respondLocked(requestType, data)
	var evs []event
	if code == StatusSuccess {
		evs = s.eventsFor(requestType)
	}
	return code, comment, resp, evs
}

func (s *Server) respondLocked(requestType string, data json.RawMessage) (int, string, any) {
	s.requests = append(s.requests, Request{Type: requestType, Data: data})

	if f, ok := s.failures[requestType]; ok {
		return f.code, f.comment, nil
	}

	switch requestType {
	case "GetVersion":
		return StatusSuccess, "", map[string]any{
			"obsVersion":          "30.2.0",
			"obsWebSocketVersion": s.wsVer,
			"rpcVersion":          1,
		}

	case "GetSceneList":
		// Az OBS a jeleneteket alulról felfelé indexeli: a legfelső kapja a legnagyobb indexet.
		list := make([]map[string]any, 0, len(s.scenes))
		for i := len(s.scenes) - 1; i >= 0; i-- {
			list = append(list, map[string]any{
				"sceneIndex": len(s.scenes) - 1 - i,
				"sceneName":  s.scenes[i].Name,
				"sceneUuid":  s.scenes[i].UUID,
			})
		}
		resp := map[string]any{
			"scenes":                  list,
			"currentProgramSceneUuid": s.program,
			"currentProgramSceneName": s.sceneNameLocked(s.program),
		}
		if s.studio {
			resp["currentPreviewSceneUuid"] = s.preview
			resp["currentPreviewSceneName"] = s.sceneNameLocked(s.preview)
		}
		return StatusSuccess, "", resp

	case "GetInputList":
		list := make([]map[string]any, 0, len(s.inputs))
		for _, in := range s.inputs {
			kind := "image_source"
			if in.HasAudio {
				kind = "wasapi_input_capture"
			}
			list = append(list, map[string]any{
				"inputUuid": in.UUID, "inputName": in.Name,
				"inputKind": kind, "unversionedInputKind": kind,
			})
		}
		return StatusSuccess, "", map[string]any{"inputs": list}

	case "GetInputVolume", "GetInputMute", "SetInputMute", "SetInputVolume":
		var p struct {
			InputUUID     string   `json:"inputUuid"`
			InputMuted    *bool    `json:"inputMuted"`
			InputVolumeDb *float64 `json:"inputVolumeDb"`
		}
		_ = json.Unmarshal(data, &p)
		in := s.inputLocked(p.InputUUID)
		if in == nil {
			return StatusResourceNotFound, "No source was found by the name or UUID provided.", nil
		}
		if !in.HasAudio {
			return StatusInvalidResourceState, "The specified input does not support audio.", nil
		}
		switch requestType {
		case "GetInputVolume":
			return StatusSuccess, "", map[string]any{
				"inputVolumeDb": in.VolumeDb, "inputVolumeMul": math.Pow(10, in.VolumeDb/20),
			}
		case "GetInputMute":
			return StatusSuccess, "", map[string]any{"inputMuted": in.Muted}
		case "SetInputMute":
			if p.InputMuted != nil {
				in.Muted = *p.InputMuted
			}
		case "SetInputVolume":
			if p.InputVolumeDb != nil {
				in.VolumeDb = *p.InputVolumeDb
			}
		}
		s.lastInput = in.UUID
		return StatusSuccess, "", nil

	case "GetSceneItemList":
		var p struct {
			SceneUUID string `json:"sceneUuid"`
		}
		_ = json.Unmarshal(data, &p)
		if s.sceneNameLocked(p.SceneUUID) == "" {
			return StatusResourceNotFound, "No source was found by the name or UUID provided.", nil
		}
		return StatusSuccess, "", map[string]any{"sceneItems": itemsJSON(s.items[p.SceneUUID])}

	case "GetGroupSceneItemList":
		var p struct {
			SceneName string `json:"sceneName"`
		}
		_ = json.Unmarshal(data, &p)
		g := s.groupLocked(p.SceneName)
		if g == nil {
			return StatusResourceNotFound, "No source was found by the name or UUID provided.", nil
		}
		return StatusSuccess, "", map[string]any{"sceneItems": itemsJSON(g.Children)}

	case "SetSceneItemEnabled":
		var p struct {
			SceneUUID string `json:"sceneUuid"`
			SceneName string `json:"sceneName"`
			ID        int    `json:"sceneItemId"`
			Enabled   bool   `json:"sceneItemEnabled"`
		}
		_ = json.Unmarshal(data, &p)
		var list []Item
		eventUUID, eventName := p.SceneUUID, p.SceneName
		if p.SceneUUID != "" {
			list = s.items[p.SceneUUID]
			eventName = s.sceneNameLocked(p.SceneUUID)
		} else if g := s.groupLocked(p.SceneName); g != nil {
			list = g.Children
			eventUUID = groupUUID(p.SceneName)
		}
		for i := range list {
			if list[i].ID == p.ID {
				list[i].Enabled = p.Enabled
				s.lastItem.sceneUUID, s.lastItem.sceneName = eventUUID, eventName
				s.lastItem.id, s.lastItem.enabled = p.ID, p.Enabled
				return StatusSuccess, "", nil
			}
		}
		return StatusResourceNotFound, "No scene items were found in the specified scene by that ID.", nil

	case "GetStudioModeEnabled":
		return StatusSuccess, "", map[string]any{"studioModeEnabled": s.studio}

	case "SetCurrentPreviewScene":
		if !s.studio {
			return StatusStudioModeNotActive, "Studio mode is not active.", nil
		}
		var p struct {
			SceneUUID string `json:"sceneUuid"`
		}
		_ = json.Unmarshal(data, &p)
		if s.sceneNameLocked(p.SceneUUID) == "" {
			return StatusResourceNotFound, "No source was found by the name or UUID provided.", nil
		}
		s.preview = p.SceneUUID
		return StatusSuccess, "", nil

	case "TriggerStudioModeTransition":
		if !s.studio {
			return StatusStudioModeNotActive, "Studio mode is not active.", nil
		}
		// Az OBS átmenet után az előző élő jelenet kerül az előnézetbe.
		s.program, s.preview = s.preview, s.program
		return StatusSuccess, "", nil

	case "GetStreamStatus":
		return StatusSuccess, "", map[string]any{
			"outputActive": s.stream.active, "outputDuration": s.stream.durationMs,
			"outputReconnecting": false, "outputTimecode": "00:00:00.000",
		}

	case "GetRecordStatus":
		return StatusSuccess, "", map[string]any{
			"outputActive": s.record.active, "outputPaused": s.record.paused,
			"outputDuration": s.record.durationMs, "outputTimecode": "00:00:00.000",
		}

	case "StartStream", "StartRecord":
		o := s.outputFor(requestType)
		if o.active {
			return StatusOutputRunning, "The output is already running.", nil
		}
		*o = output{active: true}
		return StatusSuccess, "", nil

	case "StopStream", "StopRecord":
		o := s.outputFor(requestType)
		if !o.active {
			return StatusOutputNotRunning, "The output is not running.", nil
		}
		*o = output{}
		if requestType == "StopRecord" {
			return StatusSuccess, "", map[string]any{"outputPath": s.recordPath}
		}
		return StatusSuccess, "", nil

	case "PauseRecord", "ResumeRecord":
		if !s.record.active {
			return StatusOutputNotRunning, "The output is not running.", nil
		}
		want := requestType == "PauseRecord"
		if s.record.paused == want {
			if want {
				return StatusOutputPaused, "The output is already paused.", nil
			}
			return StatusOutputNotPaused, "The output is not paused.", nil
		}
		s.record.paused = want
		return StatusSuccess, "", nil

	case "SetCurrentProgramScene":
		var p struct {
			SceneUUID string `json:"sceneUuid"`
			SceneName string `json:"sceneName"`
		}
		_ = json.Unmarshal(data, &p)
		for _, sc := range s.scenes {
			if (p.SceneUUID != "" && sc.UUID == p.SceneUUID) || (p.SceneUUID == "" && sc.Name == p.SceneName) {
				s.program = sc.UUID
				return StatusSuccess, "", nil
			}
		}
		return StatusResourceNotFound, "No source was found by the name or UUID provided.", nil
	}

	return StatusUnknownRequestType, "Your request type is not valid.", nil
}

// authResponse az obs-websocket v5 hitelesítési válasza.
func authResponse(password, salt, challenge string) string {
	secret := sha256.Sum256([]byte(password + salt))
	resp := sha256.Sum256([]byte(base64.StdEncoding.EncodeToString(secret[:]) + challenge))
	return base64.StdEncoding.EncodeToString(resp[:])
}

func (s *Server) outputFor(requestType string) *output {
	if requestType == "StartStream" || requestType == "StopStream" {
		return &s.stream
	}
	return &s.record
}

// eventsFor a sikeres kérés után az OBS által küldött eseményeket adja vissza.
func (s *Server) eventsFor(requestType string) []event {
	state := func(active bool, st string) map[string]any {
		return map[string]any{"outputActive": active, "outputState": st}
	}
	sceneEvent := func(typ, uuid string) event {
		return event{typ, map[string]any{"sceneName": s.sceneNameLocked(uuid), "sceneUuid": uuid}}
	}
	switch requestType {
	case "SetSceneItemEnabled":
		return []event{{"SceneItemEnableStateChanged", map[string]any{
			"sceneUuid": s.lastItem.sceneUUID, "sceneName": s.lastItem.sceneName,
			"sceneItemId": s.lastItem.id, "sceneItemEnabled": s.lastItem.enabled,
		}}}
	case "SetInputMute":
		in := s.inputLocked(s.lastInput)
		return []event{{"InputMuteStateChanged", map[string]any{
			"inputName": in.Name, "inputUuid": in.UUID, "inputMuted": in.Muted,
		}}}
	case "SetInputVolume":
		in := s.inputLocked(s.lastInput)
		return []event{{"InputVolumeChanged", map[string]any{
			"inputName": in.Name, "inputUuid": in.UUID,
			"inputVolumeDb": in.VolumeDb, "inputVolumeMul": math.Pow(10, in.VolumeDb/20),
		}}}
	case "SetCurrentProgramScene":
		return []event{sceneEvent("CurrentProgramSceneChanged", s.program)}
	case "SetCurrentPreviewScene":
		return []event{sceneEvent("CurrentPreviewSceneChanged", s.preview)}
	case "TriggerStudioModeTransition":
		return []event{
			sceneEvent("CurrentProgramSceneChanged", s.program),
			sceneEvent("CurrentPreviewSceneChanged", s.preview),
		}
	case "StartStream":
		return []event{
			{"StreamStateChanged", state(false, "OBS_WEBSOCKET_OUTPUT_STARTING")},
			{"StreamStateChanged", state(true, "OBS_WEBSOCKET_OUTPUT_STARTED")},
		}
	case "StopStream":
		return []event{
			{"StreamStateChanged", state(true, "OBS_WEBSOCKET_OUTPUT_STOPPING")},
			{"StreamStateChanged", state(false, "OBS_WEBSOCKET_OUTPUT_STOPPED")},
		}
	case "StartRecord":
		started := state(true, "OBS_WEBSOCKET_OUTPUT_STARTED")
		if s.recordPath != "" {
			started["outputPath"] = s.recordPath
		}
		return []event{
			{"RecordStateChanged", state(false, "OBS_WEBSOCKET_OUTPUT_STARTING")},
			{"RecordStateChanged", started},
		}
	case "StopRecord":
		stopped := state(false, "OBS_WEBSOCKET_OUTPUT_STOPPED")
		stopped["outputPath"] = s.recordPath
		return []event{
			{"RecordStateChanged", state(true, "OBS_WEBSOCKET_OUTPUT_STOPPING")},
			{"RecordStateChanged", stopped},
		}
	case "PauseRecord":
		return []event{{"RecordStateChanged", state(true, "OBS_WEBSOCKET_OUTPUT_PAUSED")}}
	case "ResumeRecord":
		return []event{{"RecordStateChanged", state(true, "OBS_WEBSOCKET_OUTPUT_RESUMED")}}
	}
	return nil
}

// SetOutputDuration beállítja a stream vagy a felvétel („stream” / „record”)
// jelentett időtartamát ezredmásodpercben.
func (s *Server) SetOutputDuration(name string, durationMs float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if name == "stream" {
		s.stream.durationMs = durationMs
	} else {
		s.record.durationMs = durationMs
	}
}

// StartOutput úgy indítja a streamet vagy a felvételt, mintha az OBS-ben
// indították volna, és elküldi a megfelelő eseményt.
func (s *Server) StartOutput(name string) {
	s.mu.Lock()
	typ := "StartStream"
	if name != "stream" {
		typ = "StartRecord"
	}
	*s.outputFor(typ) = output{active: true}
	evs := s.eventsFor(typ)
	s.mu.Unlock()
	for _, e := range evs {
		s.Emit(e.typ, e.data)
	}
}

// SetRecordPath beállítja a felvétel fájlútvonalát. Üres útvonalnál az OBS az
// indítási eseményben nem küld útvonalat (mint egyes OBS verziók).
func (s *Server) SetRecordPath(path string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.recordPath = path
}

// ChangeRecordFile felvétel közbeni fájlváltást szimulál (pl. automatikus
// fájlvágás), és elküldi a RecordFileChanged eseményt.
func (s *Server) ChangeRecordFile(path string) {
	s.mu.Lock()
	s.recordPath = path
	s.mu.Unlock()
	s.Emit("RecordFileChanged", map[string]any{"newOutputPath": path})
}

// SetStudioMode úgy kapcsolja a Stúdió módot, mintha az OBS-ben kapcsolták
// volna. Bekapcsoláskor az előnézeti jelenet az élő jelenet lesz.
func (s *Server) SetStudioMode(enabled bool) {
	s.mu.Lock()
	s.studio = enabled
	if enabled {
		s.preview = s.program
	} else {
		s.preview = ""
	}
	preview := s.preview
	name := s.sceneNameLocked(preview)
	s.mu.Unlock()
	s.Emit("StudioModeStateChanged", map[string]any{"studioModeEnabled": enabled})
	if enabled {
		s.Emit("CurrentPreviewSceneChanged", map[string]any{"sceneName": name, "sceneUuid": preview})
	}
}

// PreviewScene az előnézeti jelenet UUID-ja (Stúdió mód nélkül üres).
func (s *Server) PreviewScene() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.preview
}

func (s *Server) inputLocked(uuid string) *Input {
	for i := range s.inputs {
		if s.inputs[i].UUID == uuid {
			return &s.inputs[i]
		}
	}
	return nil
}

// SetInputs beállítja az inputlistát.
func (s *Server) SetInputs(inputs ...Input) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.inputs = append([]Input{}, inputs...)
}

// InputState a megadott input aktuális állapota (nil, ha nincs ilyen).
func (s *Server) InputState(uuid string) *Input {
	s.mu.Lock()
	defer s.mu.Unlock()
	if in := s.inputLocked(uuid); in != nil {
		cp := *in
		return &cp
	}
	return nil
}

// ChangeInputVolume úgy állítja a hangerőt, mintha az OBS-ben állították
// volna, és elküldi az InputVolumeChanged eseményt.
func (s *Server) ChangeInputVolume(uuid string, db float64) {
	s.mu.Lock()
	in := s.inputLocked(uuid)
	in.VolumeDb = db
	name := in.Name
	s.mu.Unlock()
	s.Emit("InputVolumeChanged", map[string]any{
		"inputName": name, "inputUuid": uuid, "inputVolumeDb": db, "inputVolumeMul": math.Pow(10, db/20),
	})
}

// groupUUID a hamis csoportok UUID-ja.
func groupUUID(name string) string { return "grp-" + name }

// itemsJSON az elemeket az OBS formátumában adja vissza: a legfelső elem kapja
// a legnagyobb indexet.
func itemsJSON(items []Item) []map[string]any {
	out := make([]map[string]any, 0, len(items))
	for i, it := range items {
		srcType, uuid := "OBS_SOURCE_TYPE_INPUT", "src-"+it.Name
		if it.Children != nil {
			srcType, uuid = "OBS_SOURCE_TYPE_SCENE", groupUUID(it.Name)
		} else if it.IsScene {
			srcType = "OBS_SOURCE_TYPE_SCENE"
		}
		out = append(out, map[string]any{
			"sceneItemId": it.ID, "sourceName": it.Name, "sourceUuid": uuid,
			"sceneItemEnabled": it.Enabled, "sceneItemIndex": len(items) - 1 - i,
			"isGroup": it.Children != nil, "sourceType": srcType,
		})
	}
	return out
}

// groupLocked a megadott nevű csoportot keresi bármely jelenetben.
func (s *Server) groupLocked(name string) *Item {
	for _, list := range s.items {
		for i := range list {
			if list[i].Children != nil && list[i].Name == name {
				return &list[i]
			}
		}
	}
	return nil
}

// SetSceneItems beállítja egy jelenet elemeit (felülről lefelé).
func (s *Server) SetSceneItems(sceneUUID string, items ...Item) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.items == nil {
		s.items = map[string][]Item{}
	}
	s.items[sceneUUID] = items
}

// ItemEnabled megadja egy elem láthatóságát; csoport eleménél a group a csoport neve.
func (s *Server) ItemEnabled(sceneUUID, group string, id int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.items[sceneUUID]
	if group != "" {
		if g := s.groupLocked(group); g != nil {
			list = g.Children
		}
	}
	for _, it := range list {
		if it.ID == id {
			return it.Enabled
		}
	}
	return false
}

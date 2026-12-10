// Package server a felület HTTP API-ját és statikus fájljait szolgálja ki.
package server

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"sync"

	"obs_bridge/internal/auth"
	"obs_bridge/internal/config"
	"obs_bridge/internal/obs"
)

// Options a szerver függőségei.
type Options struct {
	OBS *obs.Client
	// Static a felület fájljai; az index.html és a login.html a gyökérben.
	Static   fs.FS
	Sessions *auth.Sessions
	// DataDir az adatmappa, ide menti a szerver a módosított konfigot.
	DataDir string
	// Config az induláskor betöltött konfig. A portja és a tanúsítványa a futó
	// érték: ha a mentett ettől eltér, újraindítás szükséges.
	Config config.Config
}

// Server a bridge HTTP kezelője.
type Server struct {
	obs      *obs.Client
	static   fs.FS
	sessions *auth.Sessions
	dataDir  string
	mux      *http.ServeMux

	mu  sync.Mutex // a cfg-t védi
	cfg config.Config
	// running az induláskori konfig (a port és a tanúsítvány ebből él).
	running config.Config
}

// New létrehozza a kezelőt.
func New(o Options) *Server {
	s := &Server{
		obs:      o.OBS,
		static:   o.Static,
		sessions: o.Sessions,
		dataDir:  o.DataDir,
		cfg:      o.Config,
		running:  o.Config,
		mux:      http.NewServeMux(),
	}
	s.obs.SetHidden(o.Config.UI.HiddenScenes, o.Config.UI.HiddenInputs)
	files := http.FileServerFS(o.Static)

	// Nyilvános útvonalak: belépés és a belépési oldal erőforrásai.
	s.mux.HandleFunc("GET /login", s.handleLoginPage)
	s.mux.HandleFunc("POST /login", s.handleLogin)
	s.mux.HandleFunc("POST /logout", s.handleLogout)
	s.mux.Handle("GET /style.css", files)
	s.mux.Handle("GET /login.js", files)

	// Védett útvonalak.
	s.mux.Handle("GET /api/state", s.requireSession(http.HandlerFunc(s.handleState)))
	s.mux.Handle("GET /api/events", s.requireSession(http.HandlerFunc(s.handleEvents)))
	s.mux.Handle("POST /api/scene", s.requireSession(http.HandlerFunc(s.handleScene)))
	s.mux.Handle("POST /api/input/mute", s.requireSession(http.HandlerFunc(s.handleInputMute)))
	s.mux.Handle("POST /api/input/volume", s.requireSession(http.HandlerFunc(s.handleInputVolume)))
	s.mux.Handle("POST /api/sceneitem", s.requireSession(http.HandlerFunc(s.handleSceneItem)))
	s.mux.Handle("POST /api/transition", s.requireSession(http.HandlerFunc(s.handleTransition)))
	s.mux.Handle("POST /api/stream", s.requireSession(s.outputHandler(obs.Stream)))
	s.mux.Handle("POST /api/record", s.requireSession(s.outputHandler(obs.Record)))
	s.mux.Handle("GET /api/settings", s.requireSession(http.HandlerFunc(s.handleGetSettings)))
	s.mux.Handle("PUT /api/settings", s.requireSession(http.HandlerFunc(s.handlePutSettings)))
	s.mux.Handle("POST /api/settings/password", s.requireSession(http.HandlerFunc(s.handlePasswordChange)))
	s.mux.Handle("GET /beallitasok", s.requireSession(s.page("settings.html")))
	s.mux.Handle("GET /", s.requireSession(files))
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !requireJSONBody(w, r) {
		return
	}
	s.mux.ServeHTTP(w, r)
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.state())
}

func (s *Server) handleScene(w http.ResponseWriter, r *http.Request) {
	var body struct {
		SceneUUID string `json:"sceneUuid"`
	}
	if err := decodeJSON(w, r, &body); err != nil || body.SceneUUID == "" {
		writeError(w, http.StatusBadRequest, "Hibás kérés: a sceneUuid mező kötelező.")
		return
	}
	if err := s.obs.SelectScene(body.SceneUUID); err != nil {
		writeOBSError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.state())
}

// handleInputMute némítja vagy visszahangosítja az audio forrást
// ({"inputUuid": "...", "muted": true|false}).
func (s *Server) handleInputMute(w http.ResponseWriter, r *http.Request) {
	var body struct {
		InputUUID string `json:"inputUuid"`
		Muted     *bool  `json:"muted"`
	}
	if err := decodeJSON(w, r, &body); err != nil || body.InputUUID == "" || body.Muted == nil {
		writeError(w, http.StatusBadRequest, "Hibás kérés: az inputUuid és a muted mező kötelező.")
		return
	}
	if err := s.obs.SetInputMute(body.InputUUID, *body.Muted); err != nil {
		writeOBSError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.state())
}

// handleInputVolume beállítja az audio forrás hangerejét
// ({"inputUuid": "...", "volumeDb": -100…0}).
func (s *Server) handleInputVolume(w http.ResponseWriter, r *http.Request) {
	var body struct {
		InputUUID string   `json:"inputUuid"`
		VolumeDb  *float64 `json:"volumeDb"`
	}
	if err := decodeJSON(w, r, &body); err != nil || body.InputUUID == "" || body.VolumeDb == nil {
		writeError(w, http.StatusBadRequest, "Hibás kérés: az inputUuid és a volumeDb mező kötelező.")
		return
	}
	if err := s.obs.SetInputVolume(body.InputUUID, *body.VolumeDb); err != nil {
		writeOBSError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.state())
}

// handleSceneItem a szerkesztett jelenet egy elemének láthatóságát állítja
// ({"sceneUuid", "groupName"?, "sceneItemId", "enabled"}); csoport eleménél a
// groupName a csoport neve.
func (s *Server) handleSceneItem(w http.ResponseWriter, r *http.Request) {
	var body struct {
		SceneUUID   string `json:"sceneUuid"`
		GroupName   string `json:"groupName"`
		SceneItemID *int   `json:"sceneItemId"`
		Enabled     *bool  `json:"enabled"`
	}
	if err := decodeJSON(w, r, &body); err != nil || body.SceneUUID == "" || body.SceneItemID == nil || body.Enabled == nil {
		writeError(w, http.StatusBadRequest, "Hibás kérés: a sceneUuid, a sceneItemId és az enabled mező kötelező.")
		return
	}
	if err := s.obs.SetItemEnabled(body.SceneUUID, body.GroupName, *body.SceneItemID, *body.Enabled); err != nil {
		writeOBSError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.state())
}

// handleTransition Stúdió módban élőbe küldi az előnézeti jelenetet. A törzs
// üres JSON objektum.
func (s *Server) handleTransition(w http.ResponseWriter, r *http.Request) {
	var body struct{}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Hibás kérés.")
		return
	}
	if err := s.obs.Transition(); err != nil {
		writeOBSError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.state())
}

// outputHandler a stream vagy a felvétel indítását és leállítását kezeli
// ({"action": "start" | "stop"}); a felvételnél a szüneteltetést és a
// folytatást is ("pause" | "resume").
func (s *Server) outputHandler(o obs.Output) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Action string `json:"action"`
		}
		allowed := map[string]bool{"start": true, "stop": true}
		msg := `Hibás kérés: az action mező értéke "start" vagy "stop" lehet.`
		if o == obs.Record {
			allowed["pause"], allowed["resume"] = true, true
			msg = `Hibás kérés: az action mező értéke "start", "stop", "pause" vagy "resume" lehet.`
		}
		if err := decodeJSON(w, r, &body); err != nil || !allowed[body.Action] {
			writeError(w, http.StatusBadRequest, msg)
			return
		}
		var err error
		if body.Action == "pause" || body.Action == "resume" {
			err = s.obs.SetRecordPause(body.Action)
		} else {
			err = s.obs.SetOutput(o, body.Action)
		}
		if err != nil {
			writeOBSError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, s.state())
	})
}

func decodeJSON(w http.ResponseWriter, r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

// writeOBSError az OBS réteg hibáit HTTP állapotkódokra képezi le.
func writeOBSError(w http.ResponseWriter, err error) {
	var reqErr *obs.RequestError
	switch {
	case errors.Is(err, obs.ErrNotConnected):
		writeError(w, http.StatusServiceUnavailable, "Nincs kapcsolat az OBS-hez.")
	case errors.Is(err, obs.ErrInvalidAction):
		writeError(w, http.StatusBadRequest, "Érvénytelen művelet.")
	case errors.Is(err, obs.ErrStudioModeOff):
		writeError(w, http.StatusConflict, "Az OBS nincs Stúdió módban, ezért nincs mit élőbe küldeni.")
	case errors.Is(err, obs.ErrRecordNotActive):
		writeError(w, http.StatusConflict, "A felvétel nem fut, ezért nem szüneteltethető és nem folytatható.")
	case errors.Is(err, obs.ErrInvalidVolume):
		writeError(w, http.StatusBadRequest, "A hangerő −100 és 0 dB között lehet.")
	case errors.Is(err, obs.ErrUnknownInput):
		writeError(w, http.StatusNotFound, "Nincs ilyen audio forrás.")
	case errors.Is(err, obs.ErrUnknownItem):
		writeError(w, http.StatusNotFound, "Nincs ilyen elem a szerkesztett jelenetben.")
	case errors.Is(err, obs.ErrUnknownScene):
		writeError(w, http.StatusNotFound, "Nincs ilyen jelenet.")
	case errors.As(err, &reqErr):
		writeError(w, http.StatusBadGateway, "Az OBS elutasította a kérést: "+reqErr.Err.Error())
	default:
		slog.Error("váratlan hiba", "hiba", err)
		writeError(w, http.StatusInternalServerError, "Váratlan hiba történt.")
	}
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Warn("a válasz nem írható", "hiba", err)
	}
}

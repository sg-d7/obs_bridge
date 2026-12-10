package server

import (
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"obs_bridge/internal/auth"
	"obs_bridge/internal/config"
	"obs_bridge/internal/obs"
	"obs_bridge/internal/secret"
	"obs_bridge/internal/tlscert"
)

// MinPasswordLength a felületi jelszó minimális hossza (karakterben).
const MinPasswordLength = 8

// OBSTarget a konfigból előállítja az OBS kapcsolat célját, a tárolt jelszót
// visszafejtve. Ha a jelszó nem fejthető vissza, a cél ezt jelzi, és a kliens
// nem próbál csatlakozni.
func OBSTarget(cfg config.Config) obs.Target {
	t := obs.Target{Address: cfg.OBS.Address}
	pw, err := secret.Decrypt(cfg.OBS.PasswordDPAPI)
	if err != nil {
		slog.Warn("a tárolt OBS jelszó nem fejthető vissza", "hiba", err)
		t.PasswordUndecryptable = true
		return t
	}
	t.Password = pw
	return t
}

// apiState az /api/state és az SSE által küldött állapot: az OBS állapota és a
// bridge saját jelzései.
type apiState struct {
	obs.State
	// RestartRequired: a mentett port vagy tanúsítvány eltér a futótól.
	RestartRequired bool `json:"restartRequired"`
}

func (s *Server) state() apiState {
	s.mu.Lock()
	restart := s.restartRequiredLocked()
	s.mu.Unlock()
	return apiState{State: s.obs.State(), RestartRequired: restart}
}

func (s *Server) restartRequiredLocked() bool {
	return s.cfg.Port != s.running.Port || s.cfg.TLS != s.running.TLS
}

// settingsResponse a GET /api/settings válasza. Az OBS jelszót soha nem adja
// vissza, csak azt, hogy be van-e állítva.
type settingsResponse struct {
	OBSAddress      string   `json:"obsAddress"`
	OBSPasswordSet  bool     `json:"obsPasswordSet"`
	Port            int      `json:"port"`
	RunningPort     int      `json:"runningPort"`
	TLSCertFile     string   `json:"tlsCertFile"`
	TLSKeyFile      string   `json:"tlsKeyFile"`
	HiddenScenes    []string `json:"hiddenScenes"`
	HiddenInputs    []string `json:"hiddenInputs"`
	RestartRequired bool     `json:"restartRequired"`
}

func (s *Server) settings() settingsResponse {
	s.mu.Lock()
	defer s.mu.Unlock()
	return settingsResponse{
		OBSAddress:      s.cfg.OBS.Address,
		OBSPasswordSet:  s.cfg.OBS.PasswordDPAPI != "",
		Port:            s.cfg.Port,
		RunningPort:     s.running.Port,
		TLSCertFile:     s.cfg.TLS.CertFile,
		TLSKeyFile:      s.cfg.TLS.KeyFile,
		HiddenScenes:    nonNil(s.cfg.UI.HiddenScenes),
		HiddenInputs:    nonNil(s.cfg.UI.HiddenInputs),
		RestartRequired: s.restartRequiredLocked(),
	}
}

func nonNil(list []string) []string {
	if list == nil {
		return []string{}
	}
	return list
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.settings())
}

// settingsUpdate a PUT /api/settings törzse. Minden mező elhagyható; csak a
// megadottak változnak. Az üres OBS jelszó nem módosítja a tárolt jelszót.
type settingsUpdate struct {
	OBSAddress   *string   `json:"obsAddress"`
	OBSPassword  string    `json:"obsPassword"`
	Port         *int      `json:"port"`
	TLSCertFile  *string   `json:"tlsCertFile"`
	TLSKeyFile   *string   `json:"tlsKeyFile"`
	HiddenScenes *[]string `json:"hiddenScenes"`
	HiddenInputs *[]string `json:"hiddenInputs"`
}

// handlePutSettings validálja és menti a beállításokat. Az OBS cím vagy
// jelszó módosításakor azonnal újracsatlakoztat; a port és a tanúsítvány csak
// újraindítás után érvényes.
func (s *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	var body settingsUpdate
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Hibás kérés.")
		return
	}

	s.mu.Lock()
	updated := s.cfg
	s.mu.Unlock()
	// A szeleteket le kell másolni, hogy a régi konfig ne változzon.
	updated.UI.HiddenScenes = append([]string(nil), updated.UI.HiddenScenes...)
	updated.UI.HiddenInputs = append([]string(nil), updated.UI.HiddenInputs...)

	obsChanged := false
	if body.OBSAddress != nil {
		addr := strings.TrimSpace(*body.OBSAddress)
		if err := validateHostPort(addr); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		updated.OBS.Address = addr
		obsChanged = true
	}
	if body.OBSPassword != "" {
		enc, err := secret.Encrypt(body.OBSPassword)
		if err != nil {
			slog.Error("az OBS jelszó titkosítása sikertelen", "hiba", err)
			writeError(w, http.StatusInternalServerError, "Az OBS jelszó nem menthető.")
			return
		}
		updated.OBS.PasswordDPAPI = enc
		obsChanged = true
	}
	if body.Port != nil {
		if !config.ValidPort(*body.Port) {
			writeError(w, http.StatusBadRequest, "A port 1 és 65535 közötti szám legyen.")
			return
		}
		updated.Port = *body.Port
	}
	if body.TLSCertFile != nil || body.TLSKeyFile != nil {
		tc := updated.TLS
		if body.TLSCertFile != nil {
			tc.CertFile = strings.TrimSpace(*body.TLSCertFile)
		}
		if body.TLSKeyFile != nil {
			tc.KeyFile = strings.TrimSpace(*body.TLSKeyFile)
		}
		// Csak betölthető tanúsítványt mentünk, különben a következő indítás leállna.
		if tc.CertFile != "" || tc.KeyFile != "" {
			if _, err := tlscert.LoadCustom(s.dataDir, tc); err != nil {
				writeError(w, http.StatusBadRequest, "A tanúsítvány nem tölthető be: "+err.Error())
				return
			}
		}
		updated.TLS = tc
	}
	if body.HiddenScenes != nil {
		updated.UI.HiddenScenes = cleanUUIDs(*body.HiddenScenes)
	}
	if body.HiddenInputs != nil {
		updated.UI.HiddenInputs = cleanUUIDs(*body.HiddenInputs)
	}

	if err := config.Save(s.dataDir, updated); err != nil {
		slog.Error("a konfig mentése sikertelen", "hiba", err)
		writeError(w, http.StatusInternalServerError, "A beállítások nem menthetők.")
		return
	}

	s.mu.Lock()
	s.cfg = updated
	s.mu.Unlock()
	if obsChanged {
		s.obs.SetTarget(OBSTarget(updated))
		slog.Info("OBS beállítások mentve", "cím", updated.OBS.Address)
	}
	// Az elrejtés és az újraindítási jelzés is az állapot része: értesítünk.
	s.obs.SetHidden(updated.UI.HiddenScenes, updated.UI.HiddenInputs)
	writeJSON(w, http.StatusOK, s.settings())
}

// cleanUUIDs eltávolítja az üres és ismétlődő elemeket.
func cleanUUIDs(list []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, u := range list {
		u = strings.TrimSpace(u)
		if u != "" && !seen[u] {
			seen[u] = true
			out = append(out, u)
		}
	}
	return out
}

// handlePasswordChange a felületi jelszót cseréli. Siker után a többi
// munkamenet megszűnik, a cserélőé megmarad.
func (s *Server) handlePasswordChange(w http.ResponseWriter, r *http.Request) {
	var body struct {
		CurrentPassword string `json:"currentPassword"`
		NewPassword     string `json:"newPassword"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Hibás kérés.")
		return
	}

	s.mu.Lock()
	hash := s.cfg.UI.PasswordBcrypt
	s.mu.Unlock()
	if !auth.CheckPassword(hash, body.CurrentPassword) {
		writeError(w, http.StatusForbidden, "A jelenlegi jelszó hibás.")
		return
	}
	if utf8.RuneCountInString(body.NewPassword) < MinPasswordLength {
		writeError(w, http.StatusBadRequest, "Az új jelszó legalább 8 karakter legyen.")
		return
	}
	newHash, err := auth.HashPassword(body.NewPassword)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "A jelszó nem menthető.")
		return
	}

	s.mu.Lock()
	updated := s.cfg
	updated.UI.PasswordBcrypt = newHash
	if err := config.Save(s.dataDir, updated); err != nil {
		s.mu.Unlock()
		slog.Error("a konfig mentése sikertelen", "hiba", err)
		writeError(w, http.StatusInternalServerError, "A jelszó nem menthető.")
		return
	}
	s.cfg = updated
	s.mu.Unlock()

	if err := s.sessions.DeleteAllExcept(sessionToken(r)); err != nil {
		slog.Error("a munkamenetek törlése sikertelen", "hiba", err)
	}
	slog.Info("a felületi jelszó megváltozott; a többi munkamenet megszűnt")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// validateHostPort host:port formátumot követel meg, 1–65535 közötti porttal.
func validateHostPort(addr string) error {
	errFormat := errors.New("Az OBS címe host:port formátumú legyen, pl. 192.168.1.10:4455.")
	host, port, err := net.SplitHostPort(addr)
	if err != nil || host == "" || strings.ContainsAny(host, " /") {
		return errFormat
	}
	n, err := strconv.Atoi(port)
	if err != nil || !config.ValidPort(n) {
		return errFormat
	}
	return nil
}

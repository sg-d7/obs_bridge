package server

import (
	"io/fs"
	"mime"
	"net/http"
	"strings"
	"time"

	"obs_bridge/internal/auth"
)

// CookieName a munkamenet-cookie neve.
const CookieName = "obsb_session"

// requireSession csak érvényes munkamenettel engedi tovább a kérést. Enélkül az
// API-k 401-et adnak, az oldalak a belépési oldalra irányítanak.
func (s *Server) requireSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := sessionToken(r)
		valid, refreshed := s.sessions.Touch(token)
		if !valid {
			if strings.HasPrefix(r.URL.Path, "/api/") {
				writeError(w, http.StatusUnauthorized, "Be kell jelentkezni.")
				return
			}
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		if refreshed {
			setSessionCookie(w, token)
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleLoginPage(w http.ResponseWriter, r *http.Request) {
	if valid, _ := s.sessions.Touch(sessionToken(r)); valid {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	s.page("login.html").ServeHTTP(w, r)
}

// page egy beágyazott HTML fájlt szolgál ki a megadott útvonalon.
func (s *Server) page(name string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, err := fs.ReadFile(s.static, name)
		if err != nil {
			http.Error(w, "Az oldal nem található.", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(data)
	})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Password string `json:"password"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Hibás kérés.")
		return
	}

	s.mu.Lock()
	hash := s.cfg.UI.PasswordBcrypt
	s.mu.Unlock()
	if !auth.CheckPassword(hash, body.Password) {
		writeError(w, http.StatusUnauthorized, "Hibás jelszó.")
		return
	}

	token, err := s.sessions.Create()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "A munkamenet nem hozható létre.")
		return
	}
	setSessionCookie(w, token)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if token := sessionToken(r); token != "" {
		if err := s.sessions.Delete(token); err != nil {
			writeError(w, http.StatusInternalServerError, "A kijelentkezés sikertelen.")
			return
		}
	}
	http.SetCookie(w, &http.Cookie{
		Name: CookieName, Value: "", Path: "/", MaxAge: -1,
		Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode,
	})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func sessionToken(r *http.Request) string {
	c, err := r.Cookie(CookieName)
	if err != nil {
		return ""
	}
	return c.Value
}

func setSessionCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   int(auth.SessionTTL / time.Second),
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
}

// requireJSONBody az állapotot módosító kérésektől application/json tartalomtípust
// követel meg (CSRF elleni védelem a SameSite=Strict cookie mellett). Hamis
// esetén már megírta a 415-ös választ.
func requireJSONBody(w http.ResponseWriter, r *http.Request) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	}
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mt != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "A kérés tartalomtípusa csak application/json lehet.")
		return false
	}
	return true
}

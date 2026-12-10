package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

// KeepaliveInterval: ilyen gyakran megy ki keepalive üzenet az SSE folyamon,
// hogy a köztes eszközök ne bontsák a tétlen kapcsolatot.
var KeepaliveInterval = 20 * time.Second

// handleEvents Server-Sent Events folyamként küldi a teljes állapotot: először
// azonnal, majd minden változáskor.
func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "A szerver nem támogatja az élő frissítést.")
		return
	}

	changes, unsubscribe := s.obs.Subscribe()
	defer unsubscribe()

	h := w.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	send := func() error {
		data, err := json.Marshal(s.state())
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(w, "event: state\ndata: %s\n\n", data); err != nil {
			return err
		}
		flusher.Flush()
		return nil
	}
	if err := send(); err != nil {
		return
	}

	keepalive := time.NewTicker(KeepaliveInterval)
	defer keepalive.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-changes:
			if err := send(); err != nil {
				return
			}
		case <-keepalive.C:
			if _, err := fmt.Fprint(w, ": keepalive\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

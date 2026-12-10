package obs

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/andreykaipov/goobs"
	"github.com/andreykaipov/goobs/api/events"
	"github.com/gorilla/websocket"
)

// MinWebSocketVersion a legrégebbi támogatott obs-websocket verzió (OBS 30).
const MinWebSocketVersion = "5.3.0"

// closeAuthFailed az obs-websocket „hitelesítés sikertelen” lezárási kódja.
const closeAuthFailed = 4009

// connectError a csatlakozás sikertelenségének oka.
type connectError struct {
	code ErrorCode
	msg  string
	err  error
}

func (e *connectError) Error() string { return fmt.Sprintf("%s: %v", e.msg, e.err) }
func (e *connectError) Unwrap() error { return ErrNotConnected }

// Run csatlakozik az OBS-hez, és a kapcsolat megszakadása vagy sikertelen
// kísérlet után újrapróbálkozik: a szünet MinBackoff-tól kétszereződik, legfeljebb
// MaxBackoff-ig, és sikeres csatlakozáskor visszaáll. A SetTarget hívásakor a
// meglévő kapcsolatot bontja, és azonnal az új céllal csatlakozik. A ctx
// megszűnéséig fut, utána bontja a kapcsolatot.
func (c *Client) Run(ctx context.Context) {
	delay := c.MinBackoff
	for {
		target := c.currentTarget()
		if code, msg := targetProblem(target); code != "" {
			// Nincs mivel csatlakozni: várunk az új beállításra.
			c.setDisconnected(nil, code, msg)
			select {
			case <-c.reconfig:
				delay = c.MinBackoff
				continue
			case <-ctx.Done():
				return
			}
		}

		done, err := c.connect(target)
		if err == nil {
			slog.Info("csatlakozva az OBS-hez", "cím", target.Address)
			delay = c.MinBackoff
			select {
			case <-done:
				slog.Warn("megszakadt a kapcsolat az OBS-sel, újracsatlakozás…", "cím", target.Address)
				continue // az első újrapróbálás azonnal történik
			case <-c.reconfig:
				slog.Info("az OBS beállítások megváltoztak, újracsatlakozás…")
				c.disconnect(done)
				continue
			case <-ctx.Done():
				c.Close()
				return
			}
		}

		slog.Warn("az OBS nem érhető el", "cím", target.Address, "hiba", err, "újrapróbálás", delay)
		select {
		case <-time.After(delay):
			delay = min(delay*2, c.MaxBackoff)
		case <-c.reconfig:
			delay = c.MinBackoff
		case <-ctx.Done():
			return
		}
	}
}

// Connect egyetlen csatlakozási kísérletet tesz az aktuális céllal, újrapróbálás nélkül.
func (c *Client) Connect() error {
	target := c.currentTarget()
	if code, msg := targetProblem(target); code != "" {
		c.setDisconnected(nil, code, msg)
		return ErrNotConnected
	}
	_, err := c.connect(target)
	return err
}

// connect csatlakozik, ellenőrzi az OBS verzióját, lekéri a kezdeti állapotot,
// és elindítja az eseményfeldolgozást. A visszaadott csatorna a kapcsolat
// megszakadásakor záródik.
func (c *Client) connect(target Target) (<-chan struct{}, error) {
	conn, err := goobs.New(target.Address,
		goobs.WithPassword(target.Password),
		goobs.WithLogger(log.New(io.Discard, "", 0)),
		goobs.WithResponseTimeoutDuration(c.timeout),
	)
	if err != nil {
		cerr := classifyConnectError(target, err)
		c.setDisconnected(nil, cerr.code, cerr.msg)
		return nil, cerr
	}

	if err := checkVersion(conn); err != nil {
		conn.Disconnect()
		c.setDisconnected(nil, err.code, err.msg)
		return nil, err
	}

	done := make(chan struct{})
	go func() {
		// A Listen akkor tér vissza, amikor a kapcsolat megszakad.
		conn.Listen(c.handleEvent)
		c.setDisconnected(conn, CodeDisconnected, "Megszakadt a kapcsolat az OBS-sel.")
		close(done)
	}()

	// A kapcsolat csak a teljes kezdeti állapot lekérése után válik aktuálissá,
	// így a felület soha nem lát „kapcsolódva, de üres” állapotot.
	err = c.refresh(conn)
	if err == nil {
		err = c.refreshInputs(conn)
	}
	if err == nil {
		err = c.refreshItems(conn)
	}
	if err == nil {
		err = c.syncOutputs(conn)
	}
	if err != nil {
		conn.Disconnect()
		<-done
		cerr := &connectError{CodeUnreachable, "Az OBS állapota nem kérdezhető le.", err}
		c.setDisconnected(nil, cerr.code, cerr.msg)
		return nil, cerr
	}

	c.mu.Lock()
	select {
	case <-done:
		// A kapcsolat közben megszakadt.
		c.mu.Unlock()
		return nil, &connectError{CodeDisconnected, "Megszakadt a kapcsolat az OBS-sel.", ErrNotConnected}
	default:
	}
	c.conn = conn
	c.lastErr, c.lastCode = "", ""
	c.mu.Unlock()
	c.notify()
	go c.syncLoop(conn, done)
	return done, nil
}

func classifyConnectError(target Target, err error) *connectError {
	var closeErr *websocket.CloseError
	if errors.As(err, &closeErr) && closeErr.Code == closeAuthFailed {
		return &connectError{CodeAuthFailed, "Hibás OBS jelszó.", err}
	}
	return &connectError{CodeUnreachable, fmt.Sprintf("Nem sikerült csatlakozni az OBS-hez (%s).", target.Address), err}
}

// checkVersion elutasítja az OBS 30-nál régebbi (obs-websocket < 5.3) verziókat.
func checkVersion(conn *goobs.Client) *connectError {
	v, err := conn.General.GetVersion()
	if err != nil {
		return &connectError{CodeUnreachable, "Az OBS verziója nem kérdezhető le.", err}
	}
	if !versionAtLeast(v.ObsWebSocketVersion, MinWebSocketVersion) {
		return &connectError{
			CodeUnsupportedVersion,
			fmt.Sprintf("Nem támogatott OBS verzió (obs-websocket %s); legalább OBS 30 szükséges.", v.ObsWebSocketVersion),
			fmt.Errorf("obs-websocket %s < %s", v.ObsWebSocketVersion, MinWebSocketVersion),
		}
	}
	return nil
}

// versionAtLeast pontokkal tagolt verziószámokat hasonlít össze.
func versionAtLeast(have, want string) bool {
	h, w := strings.Split(have, "."), strings.Split(want, ".")
	for i := range w {
		wn, _ := strconv.Atoi(w[i])
		hn := 0
		if i < len(h) {
			var err error
			if hn, err = strconv.Atoi(h[i]); err != nil {
				return false
			}
		}
		if hn != wn {
			return hn > wn
		}
	}
	return true
}

// disconnect bontja a kapcsolatot, és megvárja az eseményfeldolgozás végét.
func (c *Client) disconnect(done <-chan struct{}) {
	if conn := c.current(); conn != nil {
		conn.Disconnect()
	}
	<-done
}

// setDisconnected rögzíti a kapcsolat hiányát. Ha conn nem nil, csak akkor
// módosít, ha még mindig az a kapcsolat az aktuális.
func (c *Client) setDisconnected(conn *goobs.Client, code ErrorCode, reason string) {
	c.mu.Lock()
	if conn != nil && c.conn != conn {
		c.mu.Unlock()
		return
	}
	c.conn = nil
	c.lastErr, c.lastCode = reason, code
	c.mu.Unlock()
	c.notify()
}

// Close bontja a kapcsolatot.
func (c *Client) Close() {
	c.mu.Lock()
	conn := c.conn
	c.conn = nil
	c.lastErr, c.lastCode = "A kapcsolat lezárva.", CodeClosed
	c.mu.Unlock()
	if conn != nil {
		conn.Disconnect()
	}
	c.notify()
}

// handleEvent az OBS eseményei alapján frissíti a gyorsítótárat.
func (c *Client) handleEvent(event any) {
	switch e := event.(type) {
	case *events.CurrentProgramSceneChanged:
		c.setProgram(e.SceneUuid)
		c.refreshItemsIfEditedChanged()

	case *events.CurrentPreviewSceneChanged:
		c.setPreview(e.SceneUuid)
		c.refreshItemsIfEditedChanged()

	case *events.SceneItemEnableStateChanged:
		c.handleItemEnableEvent(e.SceneUuid, e.SceneName, e.SceneItemId, e.SceneItemEnabled)

	case *events.SceneItemCreated, *events.SceneItemRemoved, *events.SceneItemListReindexed:
		c.refreshItemsFromEvent()

	case *events.StudioModeStateChanged:
		if e.StudioModeEnabled {
			// Bekapcsoláskor az előnézeti jelenetet is le kell kérni.
			if err := c.Refresh(); err != nil {
				slog.Warn("az állapot frissítése sikertelen", "hiba", err)
				c.setStudioMode(true)
			}
		} else {
			c.setStudioMode(false)
		}
		c.refreshItemsIfEditedChanged()

	case *events.InputMuteStateChanged:
		c.updateInput(e.InputUuid, func(in *Input) { in.Muted = e.InputMuted })

	case *events.InputVolumeChanged:
		c.updateInput(e.InputUuid, func(in *Input) { in.VolumeDb = clampDb(e.InputVolumeDb) })

	case *events.InputNameChanged:
		c.updateInput(e.InputUuid, func(in *Input) { in.Name = e.InputName })

	case *events.InputRemoved:
		c.removeInput(e.InputUuid)

	case *events.InputCreated:
		// Hogy van-e hangja, csak lekérdezéssel derül ki.
		c.refreshInputsFromEvent()

	case *events.SceneNameChanged:
		c.mu.Lock()
		for i := range c.scenes {
			if c.scenes[i].UUID == e.SceneUuid {
				c.scenes[i].Name = e.SceneName
			}
		}
		c.mu.Unlock()
		c.notify()

	case *events.SceneListChanged:
		c.mu.Lock()
		c.scenes = sceneList(e.Scenes)
		c.mu.Unlock()
		c.notify()

	case *events.StreamStateChanged:
		c.handleOutputState(Stream, e.OutputState)

	case *events.RecordStateChanged:
		c.handleRecordState(e.OutputState, e.OutputPath)

	case *events.RecordFileChanged:
		// Fájlváltás (pl. automatikus fájlvágás) felvétel közben.
		c.setRecordFile(e.NewOutputPath)

	case *events.SceneCreated, *events.SceneRemoved:
		// A sorrend miatt a teljes listát kérjük le újra.
		if err := c.Refresh(); err != nil {
			slog.Warn("a jelenetlista frissítése sikertelen", "hiba", err)
		}
	}
}

// A kimenetek állapotváltozási eseményeinek állapotnevei.
const (
	outputStarted = "OBS_WEBSOCKET_OUTPUT_STARTED"
	outputStopped = "OBS_WEBSOCKET_OUTPUT_STOPPED"
	outputPaused  = "OBS_WEBSOCKET_OUTPUT_PAUSED"
	outputResumed = "OBS_WEBSOCKET_OUTPUT_RESUMED"
)

// handleRecordState a felvétel állapotváltozásait kezeli, a fájlnévvel együtt:
// indításkor az új fájl neve (vagy üres, ha az OBS nem adja meg), leállításkor
// a mentett fájl neve, amely a következő indításig megmarad.
func (c *Client) handleRecordState(state, path string) {
	switch state {
	case outputStarted:
		c.setRecordFile(path)
		c.setOutput(Record, true, 0)
	case outputStopped:
		if path != "" {
			c.setRecordFile(path)
		}
		c.setOutput(Record, false, 0)
	case outputPaused:
		c.setRecordPaused(true)
	case outputResumed:
		c.setRecordPaused(false)
	}
}

// handleOutputState csak a ténylegesen elindult és leállt állapotokat
// rögzíti; az átmeneti (indulás, leállás alatti) állapotok nem változtatnak.
func (c *Client) handleOutputState(o Output, state string) {
	switch state {
	case outputStarted:
		c.setOutput(o, true, 0)
	case outputStopped:
		c.setOutput(o, false, 0)
	}
}

// refreshItemsIfEditedChanged újra lekéri az elemeket, ha a szerkesztett
// jelenet (Stúdió módban az előnézeti, egyébként az élő) megváltozott.
func (c *Client) refreshItemsIfEditedChanged() {
	c.mu.Lock()
	changed := c.editedSceneLocked() != c.itemsScene
	c.mu.Unlock()
	if changed {
		c.refreshItemsFromEvent()
	}
}

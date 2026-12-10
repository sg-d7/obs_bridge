package obs

import (
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/andreykaipov/goobs"
)

// Output a stream vagy a felvétel kimenet. Értéke egyben a felület által
// használt név.
type Output string

// A vezérelhető kimenetek.
const (
	Stream Output = "stream"
	Record Output = "record"
)

var (
	// ErrInvalidAction: a kimenetre nem értelmezhető műveletet kértek.
	ErrInvalidAction = errors.New("érvénytelen művelet")
	// ErrRecordNotActive: szüneteltetni vagy folytatni csak futó felvételt lehet.
	ErrRecordNotActive = errors.New("a felvétel nem fut")
)

// OutputState egy kimenet (stream vagy felvétel) állapota.
type OutputState struct {
	Active bool `json:"active"`
	// DurationMs mióta aktív a kimenet, ezredmásodpercben, a lekérdezés pillanatában.
	DurationMs int64 `json:"durationMs"`
}

// RecordState a felvétel állapota.
type RecordState struct {
	OutputState
	// Paused igaz, ha a felvétel szüneteltetve van; ilyenkor az időtartam nem lép.
	Paused bool `json:"paused"`
	// FileName az aktuális (felvétel közben) vagy az utoljára mentett felvétel
	// fájlneve mappa nélkül; üres, ha nem ismert.
	FileName string `json:"fileName"`
}

// outputCache egy kimenet gyorsítótárazott állapota. A durationMs a measuredAt
// pillanatában érvényes; aktív kimenetnél a State ehhez adja hozzá az azóta
// eltelt időt.
type outputCache struct {
	active     bool
	paused     bool
	durationMs float64
	measuredAt time.Time
}

// duration az időtartam a megadott pillanatban; szüneteltetve nem lép.
func (o outputCache) duration(now time.Time) float64 {
	if !o.active {
		return 0
	}
	if o.paused {
		return o.durationMs
	}
	return o.durationMs + float64(now.Sub(o.measuredAt).Milliseconds())
}

func (o outputCache) state(now time.Time) OutputState {
	if !o.active {
		return OutputState{}
	}
	return OutputState{Active: true, DurationMs: int64(o.duration(now))}
}

func (c *Client) recordStateLocked(now time.Time) RecordState {
	return RecordState{
		OutputState: c.record.state(now),
		Paused:      c.record.active && c.record.paused,
		FileName:    c.recordFile,
	}
}

func (c *Client) outputLocked(o Output) *outputCache {
	if o == Stream {
		return &c.stream
	}
	return &c.record
}

func (c *Client) setOutput(o Output, active bool, durationMs float64) {
	c.mu.Lock()
	*c.outputLocked(o) = outputCache{active: active, durationMs: durationMs, measuredAt: time.Now()}
	c.mu.Unlock()
	c.notify()
}

// syncOutputs lekéri a stream és a felvétel állapotát az OBS-től.
func (c *Client) syncOutputs(conn *goobs.Client) error {
	st, err := conn.Stream.GetStreamStatus()
	if err != nil {
		return err
	}
	rec, err := conn.Record.GetRecordStatus()
	if err != nil {
		return err
	}
	now := time.Now()
	c.mu.Lock()
	c.stream = outputCache{active: st.OutputActive, durationMs: st.OutputDuration, measuredAt: now}
	c.record = outputCache{
		active: rec.OutputActive, paused: rec.OutputPaused,
		durationMs: rec.OutputDuration, measuredAt: now,
	}
	c.mu.Unlock()
	c.notify()
	return nil
}

// syncLoop aktív kimenet esetén SyncInterval időközönként szinkronizálja az
// időtartamot az OBS-sel, amíg a kapcsolat él.
func (c *Client) syncLoop(conn *goobs.Client, done <-chan struct{}) {
	ticker := time.NewTicker(c.SyncInterval)
	defer ticker.Stop()
	for {
		select {
		case <-done:
			return
		case <-ticker.C:
			c.mu.Lock()
			active := c.stream.active || c.record.active
			c.mu.Unlock()
			if !active {
				continue
			}
			if err := c.syncOutputs(conn); err != nil {
				slog.Debug("a kimenetek szinkronizálása sikertelen", "hiba", err)
			}
		}
	}
}

// SetOutput a kimenetet a kért állapotba viszi: "start" vagy "stop". Ha a
// kimenet már a kért állapotban van, nem küld kérést az OBS-nek, és nem ad hibát.
func (c *Client) SetOutput(o Output, action string) error {
	if (o != Stream && o != Record) || (action != "start" && action != "stop") {
		return ErrInvalidAction
	}
	conn := c.current()
	if conn == nil {
		return ErrNotConnected
	}

	// A friss állapot alapján döntünk, hogy egy elavult gyorsítótár ne okozzon
	// felesleges (és az OBS-ben hibát adó) kérést.
	if err := c.syncOutputs(conn); err != nil {
		return c.requestErr(err)
	}
	c.mu.Lock()
	active := c.outputLocked(o).active
	c.mu.Unlock()
	want := action == "start"
	if active == want {
		return nil
	}

	var err error
	switch {
	case o == Stream && want:
		_, err = conn.Stream.StartStream()
	case o == Stream:
		_, err = conn.Stream.StopStream()
	case want:
		_, err = conn.Record.StartRecord()
	default:
		_, err = conn.Record.StopRecord()
	}
	if err != nil {
		return c.requestErr(err)
	}
	// Az OBS eseményt küld, amikor a kimenet ténylegesen elindult vagy leállt;
	// az állapotot az eseménykezelő frissíti.
	return nil
}

// SetRecordPause szünetelteti ("pause") vagy folytatja ("resume") a felvételt.
// Nem futó felvételnél ErrRecordNotActive-et ad; ha a felvétel már a kért
// állapotban van, nem küld kérést, és nem ad hibát.
func (c *Client) SetRecordPause(action string) error {
	if action != "pause" && action != "resume" {
		return ErrInvalidAction
	}
	conn := c.current()
	if conn == nil {
		return ErrNotConnected
	}
	if err := c.syncOutputs(conn); err != nil {
		return c.requestErr(err)
	}
	c.mu.Lock()
	rec := c.record
	c.mu.Unlock()
	if !rec.active {
		return ErrRecordNotActive
	}
	want := action == "pause"
	if rec.paused == want {
		return nil
	}

	var err error
	if want {
		_, err = conn.Record.PauseRecord()
	} else {
		_, err = conn.Record.ResumeRecord()
	}
	if err != nil {
		return c.requestErr(err)
	}
	return nil
}

// setRecordPaused az időtartamot a váltás pillanatában rögzíti, így
// szüneteltetve nem lép tovább, folytatáskor onnan indul.
func (c *Client) setRecordPaused(paused bool) {
	now := time.Now()
	c.mu.Lock()
	if c.record.active {
		c.record = outputCache{
			active: true, paused: paused,
			durationMs: c.record.duration(now), measuredAt: now,
		}
	}
	c.mu.Unlock()
	c.notify()
}

// setRecordFile rögzíti a felvétel fájlnevét (mappa nélkül).
func (c *Client) setRecordFile(path string) {
	c.mu.Lock()
	c.recordFile = baseName(path)
	c.mu.Unlock()
	c.notify()
}

// baseName az elérési út utolsó elemét adja vissza; az OBS gép lehet Windows
// vagy más rendszer, ezért mindkét elválasztót kezeli.
func baseName(path string) string {
	if i := strings.LastIndexAny(path, `/\`); i >= 0 {
		return path[i+1:]
	}
	return path
}

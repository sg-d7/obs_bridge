package obs

import (
	"errors"
	"log/slog"
	"math"

	"github.com/andreykaipov/goobs"
	"github.com/andreykaipov/goobs/api/requests/inputs"
)

// Az OBS által használt legalacsonyabb hangerő (gyakorlatilag csend) és a
// felület által engedett legmagasabb hangerő dB-ben.
const (
	MinVolumeDb = -100.0
	MaxVolumeDb = 0.0
)

var (
	// ErrUnknownInput: a megadott UUID-val nincs audio forrás az OBS-ben.
	ErrUnknownInput = errors.New("ismeretlen audio forrás")
	// ErrInvalidVolume: a hangerő a megengedett tartományon kívül esik.
	ErrInvalidVolume = errors.New("érvénytelen hangerő")
)

// Input egy audio forrás (hanggal rendelkező OBS input).
type Input struct {
	UUID     string  `json:"uuid"`
	Name     string  `json:"name"`
	Muted    bool    `json:"muted"`
	VolumeDb float64 `json:"volumeDb"`
	// Hidden: a Beállításokban elrejtett forrás; a vezérlő oldal nem mutatja.
	Hidden bool `json:"hidden"`
}

// clampDb a hangerőt a JSON-ban is ábrázolható [-100, +∞) tartományba hozza:
// az OBS a teljes csendet -∞ dB-ként is jelezheti.
func clampDb(db float64) float64 {
	if math.IsNaN(db) || db < MinVolumeDb {
		return MinVolumeDb
	}
	return db
}

// refreshInputs lekéri az összes inputot, és azokat tartja meg, amelyeknek van
// hangereje (a nem hangos forrásokra az OBS hibát ad).
func (c *Client) refreshInputs(conn *goobs.Client) error {
	resp, err := conn.Inputs.GetInputList()
	if err != nil {
		return c.requestErr(err)
	}
	list := make([]Input, 0, len(resp.Inputs))
	for _, in := range resp.Inputs {
		vol, err := conn.Inputs.GetInputVolume(inputs.NewGetInputVolumeParams().WithInputUuid(in.InputUuid))
		if err != nil {
			continue // nincs hangja
		}
		mute, err := conn.Inputs.GetInputMute(inputs.NewGetInputMuteParams().WithInputUuid(in.InputUuid))
		if err != nil {
			continue
		}
		list = append(list, Input{
			UUID:     in.InputUuid,
			Name:     in.InputName,
			Muted:    mute.InputMuted,
			VolumeDb: clampDb(vol.InputVolumeDb),
		})
	}
	c.mu.Lock()
	c.inputs = list
	c.mu.Unlock()
	c.notify()
	return nil
}

// updateInput a megadott UUID-jú audio forrást módosítja a gyorsítótárban.
func (c *Client) updateInput(uuid string, f func(*Input)) {
	c.mu.Lock()
	changed := false
	for i := range c.inputs {
		if c.inputs[i].UUID == uuid {
			f(&c.inputs[i])
			changed = true
		}
	}
	c.mu.Unlock()
	if changed {
		c.notify()
	}
}

func (c *Client) removeInput(uuid string) {
	c.mu.Lock()
	out := c.inputs[:0]
	for _, in := range c.inputs {
		if in.UUID != uuid {
			out = append(out, in)
		}
	}
	c.inputs = out
	c.mu.Unlock()
	c.notify()
}

func (c *Client) hasInput(uuid string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, in := range c.inputs {
		if in.UUID == uuid {
			return true
		}
	}
	return false
}

// checkInput ellenőrzi, hogy létezik-e az audio forrás; ha a gyorsítótárban
// nincs, egyszer frissíti az inputlistát, mielőtt ismeretlennek mondaná.
func (c *Client) checkInput(conn *goobs.Client, uuid string) error {
	if c.hasInput(uuid) {
		return nil
	}
	if err := c.refreshInputs(conn); err != nil {
		return err
	}
	if !c.hasInput(uuid) {
		return ErrUnknownInput
	}
	return nil
}

// SetInputMute némítja vagy visszahangosítja az audio forrást. A kérés
// célállapotot ad meg, így ismételt hívás sem okoz hibát.
func (c *Client) SetInputMute(uuid string, muted bool) error {
	conn := c.current()
	if conn == nil {
		return ErrNotConnected
	}
	if err := c.checkInput(conn, uuid); err != nil {
		return err
	}
	if _, err := conn.Inputs.SetInputMute(
		inputs.NewSetInputMuteParams().WithInputUuid(uuid).WithInputMuted(muted),
	); err != nil {
		return c.requestErr(err)
	}
	c.updateInput(uuid, func(in *Input) { in.Muted = muted })
	return nil
}

// SetInputVolume beállítja az audio forrás hangerejét dB-ben (-100…0).
func (c *Client) SetInputVolume(uuid string, db float64) error {
	if math.IsNaN(db) || db < MinVolumeDb || db > MaxVolumeDb {
		return ErrInvalidVolume
	}
	conn := c.current()
	if conn == nil {
		return ErrNotConnected
	}
	if err := c.checkInput(conn, uuid); err != nil {
		return err
	}
	if _, err := conn.Inputs.SetInputVolume(
		inputs.NewSetInputVolumeParams().WithInputUuid(uuid).WithInputVolumeDb(db),
	); err != nil {
		return c.requestErr(err)
	}
	c.updateInput(uuid, func(in *Input) { in.VolumeDb = db })
	return nil
}

// refreshInputsFromEvent az inputlistát eseménykezelőből frissíti.
func (c *Client) refreshInputsFromEvent() {
	conn := c.current()
	if conn == nil {
		return
	}
	if err := c.refreshInputs(conn); err != nil {
		slog.Warn("az audio források frissítése sikertelen", "hiba", err)
	}
}

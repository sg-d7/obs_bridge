package obs

import (
	"errors"
	"log/slog"
	"sort"

	"github.com/andreykaipov/goobs"
	"github.com/andreykaipov/goobs/api/requests/sceneitems"
	"github.com/andreykaipov/goobs/api/typedefs"
)

// ErrUnknownItem: a szerkesztett jelenetben nincs ilyen elem.
var ErrUnknownItem = errors.New("ismeretlen jelenetelem")

// SceneItem a szerkesztett jelenet egy eleme. A csoportok elemei közvetlenül a
// csoport után következnek, a Group mezőben a csoport nevével.
type SceneItem struct {
	ID      int    `json:"sceneItemId"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
	IsGroup bool   `json:"isGroup"`
	// Group a tartalmazó csoport neve; a jelenet legfelső szintű elemeinél üres.
	Group string `json:"group,omitempty"`
}

// editedSceneLocked a szerkesztett jelenet: Stúdió módban az előnézeti,
// egyébként az élő jelenet.
func (c *Client) editedSceneLocked() string {
	if c.studioMode && c.preview != "" {
		return c.preview
	}
	return c.program
}

// sortedItems az OBS elemlistáját a felület sorrendjére alakítja: az OBS
// alulról felfelé indexel, a felület felülről lefelé mutatja az elemeket.
func sortedItems(in []*typedefs.SceneItem) []*typedefs.SceneItem {
	out := append(in[:0:0], in...)
	sort.Slice(out, func(i, j int) bool { return out[i].SceneItemIndex > out[j].SceneItemIndex })
	return out
}

// refreshItems lekéri a szerkesztett jelenet elemeit, a csoportokéval együtt.
// A beágyazott jeleneteket nem bontja ki.
func (c *Client) refreshItems(conn *goobs.Client) error {
	c.mu.Lock()
	scene := c.editedSceneLocked()
	c.mu.Unlock()
	if scene == "" {
		c.setItems("", nil)
		return nil
	}

	resp, err := conn.SceneItems.GetSceneItemList(sceneitems.NewGetSceneItemListParams().WithSceneUuid(scene))
	if err != nil {
		return c.requestErr(err)
	}
	var items []SceneItem
	for _, it := range sortedItems(resp.SceneItems) {
		items = append(items, SceneItem{
			ID: it.SceneItemID, Name: it.SourceName, Enabled: it.SceneItemEnabled, IsGroup: it.IsGroup,
		})
		if !it.IsGroup {
			continue
		}
		group, err := conn.SceneItems.GetGroupSceneItemList(
			sceneitems.NewGetGroupSceneItemListParams().WithSceneName(it.SourceName),
		)
		if err != nil {
			return c.requestErr(err)
		}
		for _, child := range sortedItems(group.SceneItems) {
			items = append(items, SceneItem{
				ID: child.SceneItemID, Name: child.SourceName, Enabled: child.SceneItemEnabled,
				Group: it.SourceName,
			})
		}
	}
	c.setItems(scene, items)
	return nil
}

func (c *Client) setItems(scene string, items []SceneItem) {
	c.mu.Lock()
	c.itemsScene = scene
	c.items = items
	c.mu.Unlock()
	c.notify()
}

// refreshItemsFromEvent eseménykezelőből frissíti az elemlistát.
func (c *Client) refreshItemsFromEvent() {
	conn := c.current()
	if conn == nil {
		return
	}
	if err := c.refreshItems(conn); err != nil {
		slog.Warn("a jelenetelemek frissítése sikertelen", "hiba", err)
	}
}

// itemExists igaz, ha a szerkesztett jelenetben (sceneUUID) van ilyen elem a
// megadott csoportban (üres: legfelső szint).
func (c *Client) itemExists(sceneUUID, group string, id int) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.itemsScene != sceneUUID {
		return false
	}
	for _, it := range c.items {
		if it.ID == id && it.Group == group {
			return true
		}
	}
	return false
}

// SetItemEnabled láthatóvá teszi vagy elrejti a szerkesztett jelenet egy
// elemét. Csoport eleménél a group a csoport neve.
func (c *Client) SetItemEnabled(sceneUUID, group string, id int, enabled bool) error {
	conn := c.current()
	if conn == nil {
		return ErrNotConnected
	}
	if !c.itemExists(sceneUUID, group, id) {
		// A lista elavult lehet: egyszer frissítjük, mielőtt ismeretlennek mondjuk.
		if err := c.refreshItems(conn); err != nil {
			return err
		}
		if !c.itemExists(sceneUUID, group, id) {
			return ErrUnknownItem
		}
	}

	params := sceneitems.NewSetSceneItemEnabledParams().WithSceneItemId(id).WithSceneItemEnabled(enabled)
	if group != "" {
		params = params.WithSceneName(group) // a csoport elemeit a csoport nevével kell címezni
	} else {
		params = params.WithSceneUuid(sceneUUID)
	}
	if _, err := conn.SceneItems.SetSceneItemEnabled(params); err != nil {
		return c.requestErr(err)
	}
	c.setItemEnabled(group, id, enabled)
	return nil
}

// setItemEnabled a gyorsítótárban állítja egy elem láthatóságát.
func (c *Client) setItemEnabled(group string, id int, enabled bool) {
	c.mu.Lock()
	changed := false
	for i := range c.items {
		if c.items[i].ID == id && c.items[i].Group == group && c.items[i].Enabled != enabled {
			c.items[i].Enabled = enabled
			changed = true
		}
	}
	c.mu.Unlock()
	if changed {
		c.notify()
	}
}

// handleItemEnableEvent az OBS láthatósági eseményét a gyorsítótárra képezi le:
// a szerkesztett jelenet saját elemeinél a jelenet UUID-ja, csoport eleménél a
// csoport neve egyezik.
func (c *Client) handleItemEnableEvent(sceneUUID, sceneName string, id int, enabled bool) {
	c.mu.Lock()
	group := ""
	if sceneUUID != c.itemsScene {
		group = sceneName
	}
	c.mu.Unlock()
	c.setItemEnabled(group, id, enabled)
}

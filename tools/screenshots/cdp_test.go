//go:build screenshots

package screenshots

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// edgePath a Microsoft Edge szokásos helye Windowson.
const edgePath = `C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`

// browser egy fej nélküli Edge, egyetlen lappal, DevTools protokollon vezérelve.
type browser struct {
	t      *testing.T
	ws     *websocket.Conn
	nextID int
}

// startBrowser elindítja a fej nélküli Edge-et, és csatlakozik az első lapjához.
func startBrowser(t *testing.T) *browser {
	t.Helper()
	profile, err := os.MkdirTemp("", "obsb-edge-")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(edgePath,
		"--headless=new", "--remote-debugging-port=0", "--user-data-dir="+profile,
		"--ignore-certificate-errors", "--no-first-run", "--no-default-browser-check",
		"--disable-gpu", "--hide-scrollbars", "--disable-extensions", "--disable-sync",
		"about:blank")
	if err := cmd.Start(); err != nil {
		t.Fatalf("az Edge nem indítható (%s): %v", edgePath, err)
	}
	t.Cleanup(func() {
		// Az Edge gyerekfolyamatokat indít: a teljes fát leállítjuk.
		exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run()
		cmd.Wait()
		time.Sleep(500 * time.Millisecond)
		os.RemoveAll(profile)
	})

	// Az Edge a választott portot a profil DevToolsActivePort fájljába írja.
	var port string
	deadline := time.Now().Add(20 * time.Second)
	for port == "" {
		if f, err := os.Open(filepath.Join(profile, "DevToolsActivePort")); err == nil {
			sc := bufio.NewScanner(f)
			if sc.Scan() {
				port = strings.TrimSpace(sc.Text())
			}
			f.Close()
		}
		if port == "" {
			if time.Now().After(deadline) {
				t.Fatal("az Edge nem nyitotta meg a DevTools portot")
			}
			time.Sleep(100 * time.Millisecond)
		}
	}

	var pages []struct {
		Type string `json:"type"`
		WS   string `json:"webSocketDebuggerUrl"`
	}
	for len(pages) == 0 {
		resp, err := http.Get("http://127.0.0.1:" + port + "/json/list")
		if err == nil {
			var all []struct {
				Type string `json:"type"`
				WS   string `json:"webSocketDebuggerUrl"`
			}
			json.NewDecoder(resp.Body).Decode(&all)
			resp.Body.Close()
			for _, p := range all {
				if p.Type == "page" {
					pages = append(pages, p)
				}
			}
		}
		if len(pages) == 0 {
			if time.Now().After(deadline) {
				t.Fatal("az Edge-ben nincs megnyitott lap")
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	ws, _, err := websocket.DefaultDialer.Dial(pages[0].WS, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ws.Close() })
	return &browser{t: t, ws: ws}
}

// call egy DevTools parancsot küld, és megvárja a válaszát (az eseményeket eldobja).
func (b *browser) call(method string, params any, result any) {
	b.t.Helper()
	b.nextID++
	id := b.nextID
	if err := b.ws.WriteJSON(map[string]any{"id": id, "method": method, "params": params}); err != nil {
		b.t.Fatal(err)
	}
	b.ws.SetReadDeadline(time.Now().Add(30 * time.Second))
	for {
		var msg struct {
			ID     int             `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := b.ws.ReadJSON(&msg); err != nil {
			b.t.Fatalf("%s: %v", method, err)
		}
		if msg.ID != id {
			continue
		}
		if msg.Error != nil {
			b.t.Fatalf("%s: %s", method, msg.Error.Message)
		}
		if result != nil {
			if err := json.Unmarshal(msg.Result, result); err != nil {
				b.t.Fatal(err)
			}
		}
		return
	}
}

// viewport a megjelenítési méret: telefon vagy asztali gép.
type viewport struct {
	width, height int
	scale         float64
	mobile        bool
}

var (
	phone   = viewport{width: 390, height: 844, scale: 2, mobile: true}
	desktop = viewport{width: 1280, height: 800, scale: 1, mobile: false}
)

func (b *browser) setViewport(v viewport, height int) {
	b.call("Emulation.setDeviceMetricsOverride", map[string]any{
		"width": v.width, "height": height, "deviceScaleFactor": v.scale, "mobile": v.mobile,
	}, nil)
}

func (b *browser) setCookie(url, name, value string) {
	b.call("Network.setCookie", map[string]any{
		"url": url, "name": name, "value": value, "secure": true, "httpOnly": true,
	}, nil)
}

// eval kiértékel egy JavaScript kifejezést, és visszaadja az értékét.
func (b *browser) eval(expr string) any {
	var r struct {
		Result struct {
			Value any `json:"value"`
		} `json:"result"`
	}
	b.call("Runtime.evaluate", map[string]any{"expression": expr, "returnByValue": true}, &r)
	return r.Result.Value
}

// waitFor addig vár, amíg a kifejezés igaz nem lesz.
func (b *browser) waitFor(what, expr string) {
	b.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for b.eval(expr) != true {
		if time.Now().After(deadline) {
			b.t.Fatalf("nem állt be: %s (%s)", what, expr)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func (b *browser) navigate(url string) {
	b.call("Page.navigate", map[string]any{"url": url}, nil)
}

// shot lefényképezi az aktuális lapot. Teljes oldalnál a nézet magasságát a
// tartalomhoz igazítja.
func (b *browser) shot(file string, v viewport, fullPage bool) {
	b.t.Helper()
	time.Sleep(400 * time.Millisecond) // a rajzolás és az animációk befejeződése
	if fullPage {
		var m struct {
			CSSContentSize struct {
				Height float64 `json:"height"`
			} `json:"cssContentSize"`
		}
		b.call("Page.getLayoutMetrics", map[string]any{}, &m)
		b.setViewport(v, int(math.Ceil(m.CSSContentSize.Height)))
		time.Sleep(300 * time.Millisecond)
	}
	var r struct {
		Data string `json:"data"`
	}
	b.call("Page.captureScreenshot", map[string]any{"format": "png"}, &r)
	if fullPage {
		b.setViewport(v, v.height)
	}
	data, err := base64.StdEncoding.DecodeString(r.Data)
	if err != nil {
		b.t.Fatal(err)
	}
	if err := os.WriteFile(file, data, 0o644); err != nil {
		b.t.Fatal(err)
	}
	b.t.Logf("elkészült: %s (%d KB)", file, len(data)/1024)
}

func must(t *testing.T, err error, what string) {
	t.Helper()
	if err != nil {
		t.Fatal(fmt.Errorf("%s: %w", what, err))
	}
}

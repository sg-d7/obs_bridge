package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"obs_bridge/internal/applog"
	"obs_bridge/internal/config"
	"obs_bridge/internal/service"
)

// builtExe a TestMain által egyszer lefordított program.
var builtExe string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "obs_bridge_build")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	builtExe = filepath.Join(dir, "obs_bridge.exe")
	out, err := exec.Command("go", "build", "-o", builtExe, ".").CombinedOutput()
	if err != nil {
		fmt.Fprintf(os.Stderr, "fordítás: %v\n%s", err, out)
		os.Exit(1)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// installExe egy friss adatmappába másolja a programot.
func installExe(t *testing.T) (dir, exe string) {
	t.Helper()
	dir = t.TempDir()
	exe = filepath.Join(dir, "obs_bridge.exe")
	data, err := os.ReadFile(builtExe)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, data, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir, exe
}

// writeConfig szabad porttal ír konfigot, és visszaadja a portot.
func writeConfig(t *testing.T, dir string) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	cfg := config.Default()
	cfg.Port = port
	if err := config.Save(dir, cfg); err != nil {
		t.Fatal(err)
	}
	return port
}

// runToEnd lefuttatja a programot, és visszaadja a kimenetét és a kilépési kódot.
func runToEnd(t *testing.T, exe string, args ...string) (string, int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, exe, args...).CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("a program nem állt le magától; kimenet:\n%s", out)
	}
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return string(out), code
}

// startBackground elindítja a programot, és megvárja, hogy a felület
// elérhető legyen. A kimenetet a visszaadott pufferbe gyűjti.
func startBackground(t *testing.T, exe string, port int) *syncBuffer {
	t.Helper()
	cmd := exec.Command(exe)
	out := &syncBuffer{}
	cmd.Stdout, cmd.Stderr = out, out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cmd.Process.Kill()
		cmd.Wait()
	})
	client := insecureClient()
	deadline := time.Now().Add(15 * time.Second)
	for {
		resp, err := client.Get(fmt.Sprintf("https://127.0.0.1:%d/login", port))
		if err == nil {
			resp.Body.Close()
			return out
		}
		if time.Now().After(deadline) {
			t.Fatalf("a felület nem indult el; kimenet:\n%s", out.String())
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func insecureClient() *http.Client {
	return &http.Client{
		Timeout:   5 * time.Second,
		Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}},
	}
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestStartupNotWritableDir(t *testing.T) {
	dir, exe := installExe(t)
	u, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	// A mappában tiltjuk a fájl létrehozását és írását az aktuális felhasználónak.
	if out, err := exec.Command("icacls", dir, "/deny", "*"+u.Uid+":(W)").CombinedOutput(); err != nil {
		t.Fatalf("icacls: %v\n%s", err, out)
	}
	t.Cleanup(func() { exec.Command("icacls", dir, "/remove:d", "*"+u.Uid).Run() })

	out, code := runToEnd(t, exe)
	if code == 0 {
		t.Fatalf("nulla kilépési kód; kimenet:\n%s", out)
	}
	if !strings.Contains(out, dir) || !strings.Contains(out, `C:\obs_bridge`) {
		t.Fatalf("a kimenetben nincs benne a mappa vagy a javaslat:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(dir, config.FileName)); !os.IsNotExist(err) {
		t.Fatal("nem írható mappában konfig keletkezett")
	}
}

func TestStartupSecondInstanceExits(t *testing.T) {
	dir, exe := installExe(t)
	port := writeConfig(t, dir)
	startBackground(t, exe, port)

	cfgPath := filepath.Join(dir, config.FileName)
	before, err := os.Stat(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	logBefore, _ := os.ReadFile(filepath.Join(dir, applog.FileName))

	out, code := runToEnd(t, exe)
	if code == 0 {
		t.Fatalf("a második példány nulla kóddal lépett ki:\n%s", out)
	}
	if !strings.Contains(out, "már fut") {
		t.Fatalf("hibaüzenet hiányzik:\n%s", out)
	}
	after, _ := os.Stat(cfgPath)
	if !after.ModTime().Equal(before.ModTime()) || after.Size() != before.Size() {
		t.Fatal("a második példány módosította a config.json-t")
	}
	logAfter, _ := os.ReadFile(filepath.Join(dir, applog.FileName))
	if bytes.Contains(logAfter[min(len(logBefore), len(logAfter)):], []byte("már fut")) {
		t.Fatal("a második példány a naplóba írt")
	}
}

func TestStartupInvalidConfigUnchanged(t *testing.T) {
	dir, exe := installExe(t)
	bad := []byte(`{"version": 1, "port": 8443,` + "\n")
	path := filepath.Join(dir, config.FileName)
	if err := os.WriteFile(path, bad, 0o600); err != nil {
		t.Fatal(err)
	}

	out, code := runToEnd(t, exe)
	if code == 0 {
		t.Fatalf("hibás konfiggal nulla kilépési kód:\n%s", out)
	}
	if !strings.Contains(out, "hibás konfigfájl") {
		t.Fatalf("hibaüzenet hiányzik:\n%s", out)
	}
	got, _ := os.ReadFile(path)
	if !bytes.Equal(got, bad) {
		t.Fatalf("a konfig megváltozott: %q", got)
	}
}

func TestStartupMissingCustomCertExits(t *testing.T) {
	dir, exe := installExe(t)
	cfg := config.Default()
	cfg.TLS = config.TLSConfig{CertFile: "nincs.pem", KeyFile: "nincs-kulcs.pem"}
	if err := config.Save(dir, cfg); err != nil {
		t.Fatal(err)
	}
	out, code := runToEnd(t, exe)
	if code == 0 || !strings.Contains(out, "tanúsítvány") {
		t.Fatalf("kód %d, kimenet:\n%s", code, out)
	}
}

func TestStartupLogRotates(t *testing.T) {
	// A forgatás a program saját naplóírójával, kis korláttal.
	dir := t.TempDir()
	r, err := applog.Open(dir, 1000, applog.DefaultBackups)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 200; i++ {
		fmt.Fprintf(r, "sor %03d %s\n", i, strings.Repeat("-", 40))
	}
	r.Close()
	matches, _ := filepath.Glob(filepath.Join(dir, applog.FileName+"*"))
	if len(matches) != 1+applog.DefaultBackups {
		t.Fatalf("naplófájlok: %v", matches)
	}
}

var passwordLine = regexp.MustCompile(`jelszó=(\S+)`)

func TestStartupLogHasNoSessionToken(t *testing.T) {
	dir, exe := installExe(t)
	port := writeConfig(t, dir)
	out := startBackground(t, exe, port)

	// Az első indításkor generált jelszó a konzolon (és a naplóban) jelenik meg.
	m := passwordLine.FindStringSubmatch(out.String())
	if m == nil {
		t.Fatalf("nincs generált jelszó a kimenetben:\n%s", out.String())
	}
	password := m[1]

	client := insecureClient()
	body, _ := json.Marshal(map[string]string{"password": password})
	resp, err := client.Post(fmt.Sprintf("https://127.0.0.1:%d/login", port), "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("belépés: %d", resp.StatusCode)
	}
	var token string
	for _, c := range resp.Cookies() {
		if c.Name == "obsb_session" {
			token = c.Value
		}
	}
	if token == "" {
		t.Fatal("nincs munkamenet-cookie")
	}

	logData, err := os.ReadFile(filepath.Join(dir, applog.FileName))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(logData, []byte(password)) {
		t.Fatal("a generált első jelszó nem került a naplóba")
	}
	if bytes.Contains(logData, []byte(token)) || bytes.Contains(out.Bytes(), []byte(token)) {
		t.Fatal("a munkamenet-token a naplóba került")
	}
	// A tárolt hash sem kerülhet a naplóba.
	sessions, _ := os.ReadFile(filepath.Join(dir, "sessions.json"))
	var sf struct {
		Sessions []struct {
			TokenHash string `json:"tokenHash"`
		} `json:"sessions"`
	}
	json.Unmarshal(sessions, &sf)
	for _, s := range sf.Sessions {
		if bytes.Contains(logData, []byte(s.TokenHash)) {
			t.Fatal("a token hash-e a naplóba került")
		}
	}
	cfg, _, _ := config.Load(dir)
	if bytes.Contains(logData, []byte(cfg.UI.PasswordBcrypt)) {
		t.Fatal("a jelszó hash-e a naplóba került")
	}
}

func (b *syncBuffer) Bytes() []byte { return []byte(b.String()) }

func TestCommandUnknownShowsUsage(t *testing.T) {
	_, exe := installExe(t)
	out, code := runToEnd(t, exe, "telepit")
	if code == 0 || !strings.Contains(out, "Használat:") {
		t.Fatalf("kód %d, kimenet:\n%s", code, out)
	}
}

func TestCommandInstallWithoutAdmin(t *testing.T) {
	if service.IsAdmin() {
		t.Skip("rendszergazdaként fut")
	}
	dir, exe := installExe(t)
	out, code := runToEnd(t, exe, "install")
	if code == 0 || !strings.Contains(out, "rendszergazda") {
		t.Fatalf("kód %d, kimenet:\n%s", code, out)
	}
	if _, err := os.Stat(filepath.Join(dir, config.FileName)); !os.IsNotExist(err) {
		t.Fatal("jog nélküli install fájlt hozott létre")
	}
}

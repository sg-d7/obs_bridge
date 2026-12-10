package service

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

// localServiceSID a LocalService fiók jól ismert SID-je.
const localServiceSID = "S-1-5-19"

// controlTimeout ennyit vár az indítás és a leállás befejezésére.
const controlTimeout = 30 * time.Second

// IsAdmin igaz, ha a folyamat emelt (rendszergazdai) joggal fut.
func IsAdmin() bool {
	return windows.GetCurrentProcessToken().IsElevated()
}

// IsService igaz, ha a programot a szolgáltatáskezelő indította.
func IsService() bool {
	ok, err := svc.IsWindowsService()
	return err == nil && ok
}

// Exists megmondja, hogy regisztrálva van-e a szolgáltatás. Rendszergazdai
// jog nélkül is működik (csak lekérdezési jogot kér).
func Exists() (bool, error) {
	m, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return false, err
	}
	defer windows.CloseServiceHandle(m)
	name, _ := windows.UTF16PtrFromString(Name)
	h, err := windows.OpenService(m, name, windows.SERVICE_QUERY_STATUS)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	windows.CloseServiceHandle(h)
	return true, nil
}

// Install regisztrálja (vagy, ha már létezik, frissíti) a szolgáltatást:
// LocalService fiók, késleltetett automatikus indítás, újraindítás leállás
// után; írási jog az adatmappára és tűzfalszabály a portra. Újrafuttatható,
// így portváltás után a tűzfalszabály frissítésére is szolgál.
func Install(exePath, dataDir string, port int) error {
	if !IsAdmin() {
		return ErrNotAdmin
	}
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("a szolgáltatáskezelő nem érhető el: %w", err)
	}
	defer m.Disconnect()

	cfg := mgr.Config{
		DisplayName:      "OBS Bridge",
		Description:      "Webes vezérlőfelület egy távoli OBS-hez (obs-websocket).",
		StartType:        mgr.StartAutomatic,
		DelayedAutoStart: true,
		ServiceStartName: `NT AUTHORITY\LocalService`,
	}
	s, err := m.OpenService(Name)
	if err == nil {
		// Már telepítve: a beállításokat frissítjük (pl. áthelyezett exe).
		old, qerr := s.Config()
		if qerr != nil {
			s.Close()
			return qerr
		}
		old.BinaryPathName = `"` + exePath + `"`
		old.DisplayName, old.Description = cfg.DisplayName, cfg.Description
		old.StartType, old.DelayedAutoStart = cfg.StartType, cfg.DelayedAutoStart
		old.ServiceStartName = cfg.ServiceStartName
		if err := s.UpdateConfig(old); err != nil {
			s.Close()
			return fmt.Errorf("a szolgáltatás nem frissíthető: %w", err)
		}
	} else {
		s, err = m.CreateService(Name, exePath, cfg)
		if err != nil {
			return fmt.Errorf("a szolgáltatás nem hozható létre: %w", err)
		}
	}
	defer s.Close()

	// Leállás után 5, 10, majd 30 másodperc múlva újraindul; a számláló naponta nullázódik.
	actions := []mgr.RecoveryAction{
		{Type: mgr.ServiceRestart, Delay: 5 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 10 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 30 * time.Second},
	}
	if err := s.SetRecoveryActions(actions, 24*60*60); err != nil {
		return fmt.Errorf("az újraindítás nem állítható be: %w", err)
	}
	// A hibakóddal való kilépés (pl. indítási hiba) is újraindítást vált ki.
	if err := s.SetRecoveryActionsOnNonCrashFailures(true); err != nil {
		return fmt.Errorf("az újraindítás nem állítható be: %w", err)
	}

	// Írási jog a LocalService fióknak az adatmappára (és az öröklő fájlokra).
	if err := command("icacls", dataDir, "/grant", "*"+localServiceSID+":(OI)(CI)M"); err != nil {
		return fmt.Errorf("az adatmappa jogosultsága nem állítható be: %w", err)
	}

	// A tűzfalszabályt mindig újra létrehozzuk, hogy a port aktuális legyen.
	_ = command("netsh", "advfirewall", "firewall", "delete", "rule", "name="+Name)
	if err := command("netsh", "advfirewall", "firewall", "add", "rule", "name="+Name,
		"dir=in", "action=allow", "protocol=TCP", "localport="+strconv.Itoa(port),
		"profile=private,domain"); err != nil {
		return fmt.Errorf("a tűzfalszabály nem vehető fel: %w", err)
	}
	return nil
}

// Uninstall leállítja és törli a szolgáltatást, törli a tűzfalszabályt és az
// adatmappára adott jogot. Az adatmappa fájljai megmaradnak.
func Uninstall(dataDir string) error {
	if !IsAdmin() {
		return ErrNotAdmin
	}
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("a szolgáltatáskezelő nem érhető el: %w", err)
	}
	defer m.Disconnect()

	s, err := m.OpenService(Name)
	if err != nil {
		return fmt.Errorf("a szolgáltatás nincs telepítve: %w", err)
	}
	defer s.Close()
	if st, err := s.Query(); err == nil && st.State != svc.Stopped {
		if err := control(s, svc.Stop, svc.Stopped); err != nil {
			return err
		}
	}
	if err := s.Delete(); err != nil {
		return fmt.Errorf("a szolgáltatás nem törölhető: %w", err)
	}
	if err := command("netsh", "advfirewall", "firewall", "delete", "rule", "name="+Name); err != nil {
		return fmt.Errorf("a szolgáltatás törölve, de a tűzfalszabály nem: %w", err)
	}
	_ = command("icacls", dataDir, "/remove:g", "*"+localServiceSID)
	return nil
}

// Start elindítja a szolgáltatást, és megvárja, hogy fusson.
func Start() error {
	return withService(func(s *mgr.Service) error {
		if err := s.Start(); err != nil {
			return fmt.Errorf("a szolgáltatás nem indítható: %w", err)
		}
		return waitFor(s, svc.Running)
	})
}

// Stop leállítja a szolgáltatást, és megvárja a leállást.
func Stop() error {
	return withService(func(s *mgr.Service) error {
		return control(s, svc.Stop, svc.Stopped)
	})
}

func withService(f func(*mgr.Service) error) error {
	if !IsAdmin() {
		return ErrNotAdmin
	}
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("a szolgáltatáskezelő nem érhető el: %w", err)
	}
	defer m.Disconnect()
	s, err := m.OpenService(Name)
	if err != nil {
		return fmt.Errorf("a szolgáltatás nincs telepítve: %w", err)
	}
	defer s.Close()
	return f(s)
}

func control(s *mgr.Service, c svc.Cmd, want svc.State) error {
	if _, err := s.Control(c); err != nil {
		return fmt.Errorf("a szolgáltatás nem vezérelhető: %w", err)
	}
	return waitFor(s, want)
}

func waitFor(s *mgr.Service, want svc.State) error {
	deadline := time.Now().Add(controlTimeout)
	for {
		st, err := s.Query()
		if err != nil {
			return err
		}
		if st.State == want {
			return nil
		}
		if want == svc.Running && st.State == svc.Stopped {
			return errors.New("a szolgáltatás elindult, majd leállt: nézd meg az obs_bridge.log fájlt")
		}
		if time.Now().After(deadline) {
			return errors.New("a szolgáltatás nem jutott a kért állapotba időben")
		}
		time.Sleep(300 * time.Millisecond)
	}
}

// command lefuttat egy rendszerparancsot; hiba esetén a kimenetét is visszaadja.
func command(name string, args ...string) error {
	out, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %v: %s", name, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// Run szolgáltatásként futtatja a run függvényt. Leállításkor a ctx megszűnik,
// és Run megvárja, hogy a run befejeződjön (a kapcsolatok szabályos lezárása).
// Ha a run hibával tér vissza, a szolgáltatás hibakóddal áll le, így a
// Windows újraindítja.
func Run(run func(ctx context.Context) error) error {
	return svc.Run(Name, &handler{run: run})
}

type handler struct {
	run func(ctx context.Context) error
}

func (h *handler) Execute(_ []string, r <-chan svc.ChangeRequest, changes chan<- svc.Status) (bool, uint32) {
	changes <- svc.Status{State: svc.StartPending}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- h.run(ctx) }()

	const accepts = svc.AcceptStop | svc.AcceptShutdown
	changes <- svc.Status{State: svc.Running, Accepts: accepts}
	for {
		select {
		case c := <-r:
			switch c.Cmd {
			case svc.Interrogate:
				changes <- c.CurrentStatus
			case svc.Stop, svc.Shutdown:
				changes <- svc.Status{State: svc.StopPending, WaitHint: 15000}
				cancel()
				return exitCode(<-done)
			}
		case err := <-done:
			// Magától leállt (pl. indítási hiba): hibakóddal jelezzük.
			if err == nil {
				err = errors.New("váratlan leállás")
			}
			return exitCode(err)
		}
	}
}

// exitCode: hiba esetén 1-es szolgáltatás-specifikus kód.
func exitCode(err error) (bool, uint32) {
	if err != nil {
		return true, 1
	}
	return false, 0
}

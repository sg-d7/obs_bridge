package service

import (
	"errors"
	"testing"
)

func TestParse(t *testing.T) {
	ok := map[string]Command{"install": CmdInstall, "uninstall": CmdUninstall, "start": CmdStart, "stop": CmdStop}
	for arg, want := range ok {
		if got, err := Parse([]string{arg}); err != nil || got != want {
			t.Errorf("Parse(%q) = %q, %v", arg, got, err)
		}
	}
	if got, err := Parse(nil); err != nil || got != CmdRun {
		t.Errorf("argumentum nélkül: %q, %v", got, err)
	}
	for _, args := range [][]string{{"telepit"}, {"Install"}, {"install", "x"}, {"-h"}} {
		if _, err := Parse(args); !errors.Is(err, ErrUsage) {
			t.Errorf("Parse(%q): %v, várt ErrUsage", args, err)
		}
	}
}

func TestAdminCommandsWithoutAdmin(t *testing.T) {
	if IsAdmin() {
		t.Skip("rendszergazdaként fut: a jog nélküli viselkedés nem ellenőrizhető")
	}
	existed, err := Exists()
	if err != nil {
		t.Fatal(err)
	}
	if err := Install(`C:\nincs\obs_bridge.exe`, t.TempDir(), 8443); !errors.Is(err, ErrNotAdmin) {
		t.Fatalf("install: %v", err)
	}
	for name, f := range map[string]func() error{
		"uninstall": func() error { return Uninstall(t.TempDir()) },
		"start":     Start,
		"stop":      Stop,
	} {
		if err := f(); !errors.Is(err, ErrNotAdmin) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if exists, err := Exists(); err != nil || exists != existed {
		t.Fatalf("a szolgáltatás regisztrációja megváltozott: %v → %v (%v)", existed, exists, err)
	}
}

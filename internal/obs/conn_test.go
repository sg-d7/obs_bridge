package obs

import (
	"context"
	"testing"
	"time"

	"obs_bridge/internal/obs/obstest"
)

func waitConnected(t *testing.T, c *Client, want bool, timeout time.Duration) State {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		s := c.State()
		if s.Connected == want {
			return s
		}
		if time.Now().After(deadline) {
			t.Fatalf("%v alatt nem lett connected=%v; állapot: %+v", timeout, want, s)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestReconnectWhenOBSStartsLater(t *testing.T) {
	fake := obstest.New(t)
	fake.SetScenes(obstest.Scene{UUID: "u1", Name: "Egy"})
	fake.Stop() // az OBS még nem fut, amikor a bridge indul

	c := New(fake.Addr())
	c.MinBackoff = 10 * time.Millisecond
	c.MaxBackoff = 40 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { c.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })

	time.Sleep(100 * time.Millisecond)
	if s := c.State(); s.Connected || s.Error == "" {
		t.Fatalf("OBS nélkül: %+v", s)
	}

	fake.Start(t)
	s := waitConnected(t, c, true, time.Second)
	if len(s.Scenes) != 1 || s.ProgramSceneUUID != "u1" {
		t.Fatalf("újracsatlakozás utáni állapot: %+v", s)
	}
}

func TestSubscribeNotifiesOnDisconnect(t *testing.T) {
	fake := obstest.New(t)
	c := New(fake.Addr())
	if err := c.Connect(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)

	ch, unsubscribe := c.Subscribe()
	defer unsubscribe()
	fake.Stop()

	select {
	case <-ch:
	case <-time.After(time.Second):
		t.Fatal("a kapcsolat megszakadásáról nem jött értesítés")
	}
	waitConnected(t, c, false, time.Second)
}

func TestRunStopsOnCancel(t *testing.T) {
	fake := obstest.New(t)
	c := New(fake.Addr())
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { c.Run(ctx); close(done) }()
	waitConnected(t, c, true, time.Second)

	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("a Run nem állt le a ctx megszűnésekor")
	}
	if c.State().Connected {
		t.Fatal("leállás után is kapcsolódva")
	}
}

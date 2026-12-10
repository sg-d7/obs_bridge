// Az obs_bridge egy távoli OBS-t vezérlő, HTTPS-es webfelületet szolgál ki.
package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"time"

	"obs_bridge/internal/applog"
	"obs_bridge/internal/auth"
	"obs_bridge/internal/config"
	"obs_bridge/internal/obs"
	"obs_bridge/internal/server"
	"obs_bridge/internal/service"
	"obs_bridge/internal/tlscert"
	"obs_bridge/web"
)

// Minden indítási hiba nem nulla kilépési kóddal jár, hogy a szolgáltatáskezelő
// és a szkriptek is észleljék.
func main() {
	os.Exit(mainCode(os.Args[1:]))
}

// mainCode a parancsot végrehajtja, és visszaadja a kilépési kódot.
func mainCode(args []string) int {
	cmd, err := service.Parse(args)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n\n%s", err, service.Usage)
		return 2
	}
	if cmd != service.CmdRun {
		if err := manage(cmd); err != nil {
			fmt.Fprintf(os.Stderr, "Hiba: %v\n", err)
			return 1
		}
		return 0
	}

	if service.IsService() {
		// Szolgáltatásként nincs konzol: a napló csak fájlba kerül.
		if err := service.Run(func(ctx context.Context) error { return run(ctx, false) }); err != nil {
			return 1
		}
		return 0
	}

	// Konzolos mód: a Ctrl+C állítja le.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, true); err != nil {
		var logged loggedError
		if !errors.As(err, &logged) {
			slog.Error(err.Error())
		}
		return 1
	}
	return 0
}

// manage a szolgáltatáskezelő parancsokat hajtja végre.
func manage(cmd service.Command) error {
	if !service.IsAdmin() {
		return service.ErrNotAdmin
	}
	dir, err := dataDir()
	if err != nil {
		return err
	}
	switch cmd {
	case service.CmdInstall:
		cfg, _, err := config.Load(dir)
		if err != nil {
			return err
		}
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		if err := service.Install(exe, dir, cfg.Port); err != nil {
			return err
		}
		fmt.Printf("A(z) %s szolgáltatás telepítve (port: %d). Indítás: obs_bridge.exe start\n", service.Name, cfg.Port)
	case service.CmdUninstall:
		if err := service.Uninstall(dir); err != nil {
			return err
		}
		fmt.Println("A szolgáltatás és a tűzfalszabály eltávolítva; az adatok megmaradtak.")
	case service.CmdStart:
		if err := service.Start(); err != nil {
			return err
		}
		fmt.Println("A szolgáltatás fut.")
	case service.CmdStop:
		if err := service.Stop(); err != nil {
			return err
		}
		fmt.Println("A szolgáltatás leállt.")
	}
	return nil
}

// loggedError: a hibát a run már naplózta (a naplófájl lezárása előtt).
type loggedError struct{ error }

// run elindítja a bridge-et, és a parent megszűnéséig fut. Konzolos módban a
// napló a konzolra is kerül.
func run(parent context.Context, console bool) (err error) {
	dataDir, err := dataDir()
	if err != nil {
		return err
	}

	// A zárat minden más előtt kell megszerezni: a második példány így semmilyen
	// fájlt nem módosít (a naplót és a konfigot sem).
	lock, err := applog.AcquireLock(dataDir)
	switch {
	case errors.Is(err, applog.ErrLocked):
		return fmt.Errorf("ebből a mappából már fut egy obs_bridge példány (%s); a második példány leáll", dataDir)
	case errors.Is(err, applog.ErrNotWritable):
		return notWritable(dataDir, err)
	case err != nil:
		return err
	}
	defer lock.Release()
	if err := applog.CheckWritable(dataDir); err != nil {
		return notWritable(dataDir, err)
	}

	logFile, err := applog.Open(dataDir, applog.DefaultMaxBytes, applog.DefaultBackups)
	if err != nil {
		return err
	}
	consoleLog := slog.Default()
	defer func() {
		slog.SetDefault(consoleLog)
		logFile.Close()
	}()
	// Előbb a fájlba ír: ha a konzolra írás hibát ad, a napló attól még megmarad.
	var logOut io.Writer = logFile
	if console {
		logOut = io.MultiWriter(logFile, os.Stderr)
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(logOut, nil)))
	// Az indítási hiba még a napló lezárása előtt a fájlba kerül.
	defer func() {
		if err != nil {
			slog.Error(err.Error())
			err = loggedError{err}
		}
	}()
	slog.Info("obs_bridge indul", "mappa", dataDir)

	cfg, created, err := config.Load(dataDir)
	if err != nil {
		return err
	}
	if created {
		slog.Info("alapértelmezett konfig létrehozva", "fájl", filepath.Join(dataDir, config.FileName))
	}

	cert, created, err := tlscert.Load(dataDir, cfg.TLS)
	if err != nil {
		return err
	}
	if created {
		slog.Info("önaláírt tanúsítvány létrehozva", "fájl", filepath.Join(dataDir, tlscert.CertFile))
	}

	password, err := auth.EnsurePassword(dataDir, &cfg)
	if err != nil {
		return err
	}
	if password != "" {
		slog.Warn("ELSŐ INDÍTÁS – a felület jelszava, jegyezd fel", "jelszó", password)
	}

	sessions, err := auth.LoadSessions(dataDir, nil)
	if err != nil {
		return err
	}

	// A ctx leállításkor (Ctrl+C vagy a szolgáltatás leállítása) szűnik meg; ez
	// állítja le az OBS kapcsolatot és a nyitott élő frissítési folyamokat is.
	ctx, stop := context.WithCancel(parent)
	defer stop()

	obsClient := obs.NewWithTarget(server.OBSTarget(cfg))
	if cfg.OBS.Address == "" {
		slog.Warn("az OBS címe nincs beállítva: add meg a felület Beállítások oldalán")
	}
	obsDone := make(chan struct{})
	go func() {
		obsClient.Run(ctx)
		close(obsDone)
	}()
	defer func() { <-obsDone }()

	srv := &http.Server{
		Addr: fmt.Sprintf(":%d", cfg.Port),
		Handler: server.New(server.Options{
			OBS:      obsClient,
			Static:   web.Static(),
			Sessions: sessions,
			DataDir:  dataDir,
			Config:   cfg,
		}),
		TLSConfig:         &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12},
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}

	errCh := make(chan error, 1)
	go func() {
		slog.Info("a felület elérhető", "cím", fmt.Sprintf("https://localhost:%d", cfg.Port))
		errCh <- srv.ListenAndServeTLS("", "")
	}()

	select {
	case err := <-errCh:
		stop() // leállítja az OBS kapcsolatot is
		if !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("a szerver nem indítható a(z) %d porton: %w", cfg.Port, err)
		}
		return nil
	case <-ctx.Done():
		slog.Info("leállítás…")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	}
}

// dataDir az adatmappa: a futtatható fájl mappája.
func dataDir() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("a program helye nem állapítható meg: %w", err)
	}
	// Ha a szimbolikus linkek nem oldhatók fel (pl. korlátozott jogú mappában),
	// az exe saját útvonala marad.
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return filepath.Dir(exe), nil
}

// notWritable a nem írható adatmappa hibaüzenete, javaslattal.
func notWritable(dir string, cause error) error {
	return fmt.Errorf("az adatmappa nem írható: %s (%v). Másold a programot egy írható mappába, pl. C:\\obs_bridge, és onnan indítsd; más helyre a bridge nem ment", dir, cause)
}

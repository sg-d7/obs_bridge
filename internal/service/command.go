// Package service a Windows szolgáltatásként való futást és a szolgáltatás
// kezelő parancsait (install, uninstall, start, stop) valósítja meg.
package service

import (
	"errors"
	"fmt"
)

// Name a szolgáltatás neve; a tűzfalszabály is ezt a nevet kapja.
const Name = "obs_bridge"

// Command a parancssorban kért művelet.
type Command string

// A támogatott parancsok. A CmdRun (argumentum nélkül) a bridge futtatása.
const (
	CmdRun       Command = ""
	CmdInstall   Command = "install"
	CmdUninstall Command = "uninstall"
	CmdStart     Command = "start"
	CmdStop      Command = "stop"
)

// Usage a használati útmutató.
const Usage = `Használat:
  obs_bridge.exe             a bridge futtatása konzolos módban
  obs_bridge.exe install     telepítés Windows szolgáltatásként (rendszergazdaként)
  obs_bridge.exe uninstall   a szolgáltatás és a tűzfalszabály eltávolítása (rendszergazdaként)
  obs_bridge.exe start       a szolgáltatás indítása (rendszergazdaként)
  obs_bridge.exe stop        a szolgáltatás leállítása (rendszergazdaként)
`

// ErrUsage: ismeretlen parancs vagy túl sok argumentum.
var ErrUsage = errors.New("hibás parancs")

// ErrNotAdmin: a parancshoz rendszergazdai jog kell.
var ErrNotAdmin = errors.New("ehhez a parancshoz rendszergazdai jog kell: indítsd a parancssort rendszergazdaként")

// Parse a parancssori argumentumokat (a program neve nélkül) értelmezi.
func Parse(args []string) (Command, error) {
	if len(args) == 0 {
		return CmdRun, nil
	}
	if len(args) > 1 {
		return "", fmt.Errorf("%w: túl sok argumentum", ErrUsage)
	}
	switch c := Command(args[0]); c {
	case CmdInstall, CmdUninstall, CmdStart, CmdStop:
		return c, nil
	default:
		return "", fmt.Errorf("%w: ismeretlen parancs: %q", ErrUsage, args[0])
	}
}

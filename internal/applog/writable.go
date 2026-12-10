package applog

import (
	"fmt"
	"os"
)

// CheckWritable ideiglenes fájl létrehozásával és törlésével ellenőrzi, hogy
// a mappa írható-e.
func CheckWritable(dir string) error {
	f, err := os.CreateTemp(dir, ".obs_bridge-iras-proba-*")
	if err != nil {
		return fmt.Errorf("%w: %v", ErrNotWritable, err)
	}
	name := f.Name()
	f.Close()
	if err := os.Remove(name); err != nil {
		return fmt.Errorf("%w: %v", ErrNotWritable, err)
	}
	return nil
}

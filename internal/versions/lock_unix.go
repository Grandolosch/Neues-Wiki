//go:build unix

package versions

import (
	"errors"
	"os"
	"syscall"
)

// lock verhindert, dass zwei Programme in denselben Speicher schreiben.
// Dateisysteme ohne Sperren werden hingenommen.
func lock(f *os.File) error {
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); errors.Is(err, syscall.EWOULDBLOCK) {
		return errors.New("der Versionsspeicher wird schon von einem anderen laufenden Wiki benutzt")
	}
	return nil
}

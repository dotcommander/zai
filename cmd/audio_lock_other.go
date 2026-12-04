//go:build !darwin && !dragonfly && !freebsd && !linux && !netbsd && !openbsd && !solaris && !windows

package cmd

import (
	"errors"
	"os"
)

func lockAudioFile(*os.File) error {
	return errors.New("audio checkpoint locking is unavailable on this platform")
}

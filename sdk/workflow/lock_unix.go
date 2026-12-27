//go:build linux || darwin || freebsd || netbsd || openbsd || dragonfly

package workflow

import (
	"os"
	"syscall"
)

func openForPrune(path string) (*os.File, error) { return os.OpenFile(path, os.O_RDWR, 0) }

func lock(f *os.File) error {
	err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if err == syscall.EWOULDBLOCK {
		return ErrBusy
	}
	return err
}

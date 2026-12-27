//go:build unix

package config

import (
	"os"
	"syscall"
)

func openReclaimCandidate(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDWR, 0)
}

func newLockCandidate(directory string) (*os.File, error) {
	return os.CreateTemp(directory, lockCandidatePrefix()+"*")
}

func acquireReclaimGuard(file *os.File) (func() error, error) {
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return nil, err
	}
	return func() error {
		return syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
	}, nil
}

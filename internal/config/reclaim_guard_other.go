//go:build !unix && !windows

package config

import (
	"errors"
	"os"
)

func openReclaimCandidate(_ string) (*os.File, error) {
	return nil, errors.New("dead-owner lock recovery is unsupported on this platform")
}

func newLockCandidate(directory string) (*os.File, error) {
	return os.CreateTemp(directory, lockCandidatePrefix()+"*")
}

func acquireReclaimGuard(_ *os.File) (func() error, error) {
	return nil, errors.New("dead-owner lock recovery is unsupported on this platform")
}

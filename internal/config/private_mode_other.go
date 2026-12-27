//go:build !windows

package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
)

// EnsurePrivateDir creates a directory for machine-private records or validates
// one already owned by the caller. Its parent must already exist.
func EnsurePrivateDir(path string) error {
	if err := os.Mkdir(path, 0700); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	return CheckPrivatePath(path, true)
}

func CheckPrivatePath(path string, directory bool) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if (directory && !info.IsDir()) || (!directory && !info.Mode().IsRegular()) || info.Mode().Perm()&0077 != 0 {
		return fmt.Errorf("expected private, non-symlink path %s", path)
	}
	return nil
}

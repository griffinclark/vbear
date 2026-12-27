package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

func DataDir() (string, error) {
	if override := strings.TrimSpace(os.Getenv("VBEAR_DATA_DIR")); override != "" {
		return filepath.Abs(override)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", "Vbear"), nil
	case "windows":
		if value := os.Getenv("LOCALAPPDATA"); value != "" {
			return filepath.Join(value, "vbear"), nil
		}
	default:
		if value := os.Getenv("XDG_DATA_HOME"); value != "" {
			return filepath.Join(value, "vbear"), nil
		}
		return filepath.Join(home, ".local", "share", "vbear"), nil
	}
	return filepath.Join(home, ".vbear"), nil
}

// ReadPinnedRegularFile reads one bounded regular file through a descriptor
// whose identity is checked before and after opening. It rejects symbolic
// links and path-replacement races instead of following whichever object is at
// path by the time ReadFile opens it.
func ReadPinnedRegularFile(path string, maxBytes int64) ([]byte, error) {
	if maxBytes <= 0 {
		return nil, errors.New("regular file read limit must be positive")
	}
	before, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if before.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("file %q is a symbolic link", path)
	}
	if !before.Mode().IsRegular() {
		return nil, fmt.Errorf("file %q is not a regular file", path)
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil {
		return nil, err
	}
	after, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if after.Mode()&os.ModeSymlink != 0 || !os.SameFile(before, opened) || !os.SameFile(after, opened) {
		return nil, fmt.Errorf("file %q changed while it was opened", path)
	}
	if !opened.Mode().IsRegular() {
		return nil, fmt.Errorf("file %q is not a regular file", path)
	}
	if opened.Size() > maxBytes {
		return nil, fmt.Errorf("file %q is too large: %d bytes exceeds %d", path, opened.Size(), maxBytes)
	}
	data, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("file %q is too large: exceeds %d bytes", path, maxBytes)
	}
	final, err := os.Lstat(path)
	if err != nil || final.Mode()&os.ModeSymlink != 0 || !os.SameFile(final, opened) {
		return nil, fmt.Errorf("file %q changed while it was read", path)
	}
	return data, nil
}

func AtomicWrite(path string, data []byte, mode fs.FileMode) error {
	return atomicWrite(path, data, mode, nil)
}

// AtomicWriteIfUnchanged replaces path only when it is still the same regular
// file and bytes observed by the caller. A nil expectedInfo means the caller
// observed an absent target. This closes the gap between a pinned read used to
// merge user content and AtomicWrite's own replacement-race checks.
func AtomicWriteIfUnchanged(path string, data []byte, mode fs.FileMode, expectedInfo fs.FileInfo, expectedData []byte) error {
	return atomicWrite(path, data, mode, &atomicWriteExpectation{info: expectedInfo, data: expectedData})
}

type atomicWriteExpectation struct {
	info fs.FileInfo
	data []byte
}

func atomicWrite(path string, data []byte, mode fs.FileMode, expected *atomicWriteExpectation) error {
	parent := filepath.Dir(path)
	if err := ensureAtomicParent(parent); err != nil {
		return err
	}
	parentBefore, err := os.Lstat(parent)
	if err != nil {
		return err
	}
	if parentBefore.Mode()&os.ModeSymlink != 0 || !parentBefore.IsDir() {
		return fmt.Errorf("atomic-write parent %q is not a regular directory", parent)
	}
	targetBefore, targetExists, err := atomicTarget(path)
	if err != nil {
		return err
	}
	if expected != nil {
		expectedExists := expected.info != nil
		if expectedExists != targetExists || expectedExists && (!os.SameFile(expected.info, targetBefore) || expected.info.Mode() != targetBefore.Mode()) {
			return fmt.Errorf("atomic-write target %q changed after it was read", path)
		}
		if targetExists {
			current, err := readAtomicTarget(path, targetBefore, int64(len(expected.data))+1)
			if err != nil || !bytes.Equal(current, expected.data) {
				return fmt.Errorf("atomic-write target %q changed after it was read", path)
			}
		}
	}
	tmp, err := os.CreateTemp(parent, ".vbear-write-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	parentAfter, err := os.Lstat(parent)
	if err != nil || parentAfter.Mode()&os.ModeSymlink != 0 || !os.SameFile(parentBefore, parentAfter) {
		return fmt.Errorf("atomic-write parent %q changed during write", parent)
	}
	targetAfter, stillExists, err := atomicTarget(path)
	if err != nil {
		return err
	}
	if targetExists != stillExists || (targetExists && !os.SameFile(targetBefore, targetAfter)) {
		return fmt.Errorf("atomic-write target %q changed during write", path)
	}
	if expected != nil && targetAfter != nil {
		if expected.info == nil || expected.info.Mode() != targetAfter.Mode() {
			return fmt.Errorf("atomic-write target %q changed during write", path)
		}
		current, err := readAtomicTarget(path, targetAfter, int64(len(expected.data))+1)
		if err != nil || !bytes.Equal(current, expected.data) {
			return fmt.Errorf("atomic-write target %q changed during write", path)
		}
	}
	if err := os.Rename(name, path); err != nil {
		return err
	}
	if dir, err := os.Open(filepath.Dir(path)); err == nil {
		_ = dir.Sync()
		_ = dir.Close()
	}
	return nil
}

func readAtomicTarget(path string, expected fs.FileInfo, limit int64) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(expected, opened) {
		return nil, fmt.Errorf("atomic-write target %q changed while it was opened", path)
	}
	content, err := io.ReadAll(io.LimitReader(file, limit))
	if err != nil {
		return nil, err
	}
	if int64(len(content)) >= limit {
		return nil, fmt.Errorf("atomic-write target %q changed size", path)
	}
	current, err := os.Lstat(path)
	if err != nil || current.Mode()&os.ModeSymlink != 0 || !os.SameFile(opened, current) {
		return nil, fmt.Errorf("atomic-write target %q changed while it was read", path)
	}
	return content, nil
}

func ensureAtomicParent(path string) error {
	var missing []string
	current := filepath.Clean(path)
	for {
		info, err := os.Lstat(current)
		if err == nil {
			if info.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("atomic-write parent %q is a symbolic link", current)
			}
			if !info.IsDir() {
				return fmt.Errorf("atomic-write parent %q is not a directory", current)
			}
			break
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		missing = append(missing, current)
		next := filepath.Dir(current)
		if next == current {
			return err
		}
		current = next
	}
	for index := len(missing) - 1; index >= 0; index-- {
		if err := os.Mkdir(missing[index], 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return err
		}
		info, err := os.Lstat(missing[index])
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return fmt.Errorf("atomic-write parent %q is not a regular directory", missing[index])
		}
	}
	return nil
}

func atomicTarget(path string) (fs.FileInfo, bool, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, false, fmt.Errorf("atomic-write target %q is a symbolic link", path)
	}
	if !info.Mode().IsRegular() {
		return nil, false, fmt.Errorf("atomic-write target %q is not a regular file", path)
	}
	return info, true, nil
}

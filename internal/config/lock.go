package config

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type lockOwner struct {
	PID         int       `json:"pid"`
	CreatedAt   time.Time `json:"created_at"`
	Guarded     bool      `json:"guarded,omitempty"`
	StagingName string    `json:"staging_name,omitempty"`
}

type lockHeldError struct {
	path  string
	owner lockOwner
	cause error
}

func (e *lockHeldError) Error() string {
	owner := "owner metadata is unavailable"
	if e.owner.PID > 0 && !e.owner.CreatedAt.IsZero() {
		owner = fmt.Sprintf("pid %d, started %s", e.owner.PID, e.owner.CreatedAt.UTC().Format(time.RFC3339))
	} else if e.owner.PID > 0 {
		owner = fmt.Sprintf("pid %d", e.owner.PID)
	}
	if e.cause != nil {
		return fmt.Sprintf("workspace remained locked after waiting (%s): %s; retry after that vbear process finishes", owner, e.path)
	}
	return fmt.Sprintf("workspace is locked by another vbear process (%s): %s; retry after that process finishes", owner, e.path)
}

func (e *lockHeldError) Unwrap() error { return e.cause }

type Lock struct {
	path         string
	stagingPath  string
	file         *os.File
	releaseGuard func() error
}

// deadOwnerReclaimBeforeGuard is a deterministic concurrency seam used only
// by package tests. Production leaves it nil.
var deadOwnerReclaimBeforeGuard func()
var deadOwnerReclaimAfterRename func()

var syncLockFile = func(file *os.File) error { return file.Sync() }

var createLockCandidate = func(directory string) (*os.File, error) {
	return newLockCandidate(directory)
}

var writeLockFile = func(file *os.File, payload []byte) error {
	written, err := file.Write(payload)
	if err != nil {
		return err
	}
	if written != len(payload) {
		return io.ErrShortWrite
	}
	return nil
}

func AcquireLock(path string) (*Lock, error) {
	return acquireLockRecoveringDeadOwner(path)
}

// AcquireLockRecoveringDeadOwner preserves every active or unknown owner while
// allowing crash journals to recover immediately after an OS-guarded owner
// exits without releasing its lock.
func AcquireLockRecoveringDeadOwner(path string) (*Lock, error) {
	return acquireLockRecoveringDeadOwner(path)
}

func acquireLockRecoveringDeadOwner(path string) (*Lock, error) {
	lock, err := acquireLock(path)
	if err == nil {
		return lock, nil
	}
	var held *lockHeldError
	if !errors.As(err, &held) || held.owner.PID <= 0 || (!held.owner.Guarded && processAlive(held.owner.PID)) {
		return nil, err
	}
	candidate, openErr := openReclaimCandidate(path)
	if openErr != nil {
		return nil, err
	}
	defer candidate.Close()
	observed, statErr := candidate.Stat()
	if statErr != nil || !observed.Mode().IsRegular() {
		return nil, err
	}
	observedOwner := readLockOwnerFile(candidate)
	if observedOwner.PID <= 0 || (!observedOwner.Guarded && processAlive(observedOwner.PID)) {
		return nil, err
	}
	if deadOwnerReclaimBeforeGuard != nil {
		deadOwnerReclaimBeforeGuard()
	}
	releaseGuard, guardErr := acquireReclaimGuard(candidate)
	if guardErr != nil {
		return nil, err
	}
	defer releaseGuard()
	current, currentErr := os.Lstat(path)
	if currentErr != nil || !os.SameFile(observed, current) {
		return nil, err
	}
	// Re-read the owner while holding the observed inode's exclusive guard.
	// PID reuse or a file replacement always fails closed.
	guardedOwner := readLockOwnerFile(candidate)
	if guardedOwner != observedOwner || guardedOwner.PID <= 0 || (!guardedOwner.Guarded && processAlive(guardedOwner.PID)) {
		return nil, err
	}
	stagingPath := ""
	if guardedOwner.StagingName != "" {
		if !safeLockStagingName(guardedOwner.StagingName) {
			return nil, err
		}
		stagingPath = filepath.Join(filepathDir(path), guardedOwner.StagingName)
	}
	orphaned := fmt.Sprintf("%s.orphaned-%d-%d", path, os.Getpid(), time.Now().UTC().UnixNano())
	if renameErr := os.Rename(path, orphaned); renameErr != nil {
		return nil, err
	}
	if deadOwnerReclaimAfterRename != nil {
		deadOwnerReclaimAfterRename()
	}
	if stagingPath != "" {
		if removeErr := removePathIfSameFile(stagingPath, observed); removeErr != nil {
			_ = os.Link(orphaned, path)
			_ = removePathIfSameFile(orphaned, observed)
			return nil, removeErr
		}
	}
	lock, acquireErr := acquireLock(path)
	if acquireErr != nil {
		// Restore only with hard-link no-replace semantics. If another owner
		// acquired the canonical path, never overwrite it.
		_ = os.Link(orphaned, path)
		_ = removePathIfSameFile(orphaned, observed)
		return nil, acquireErr
	}
	if cleanupErr := removePathIfSameFile(orphaned, observed); cleanupErr != nil {
		_ = lock.Release()
		return nil, cleanupErr
	}
	return lock, nil
}

// AcquireLockContext waits until path can be locked or ctx is canceled. The
// duration parameter is retained for internal call compatibility. Lock age
// is never authority to displace an owner; only a guarded, confirmed-dead PID
// can be reclaimed.
func AcquireLockContext(ctx context.Context, path string, _ time.Duration) (*Lock, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	var lastHeld *lockHeldError
	for {
		if err := ctx.Err(); err != nil {
			if lastHeld != nil {
				lastHeld.cause = err
				return nil, lastHeld
			}
			return nil, err
		}
		lock, err := acquireLockRecoveringDeadOwner(path)
		if err == nil {
			return lock, nil
		}
		var held *lockHeldError
		if !errors.As(err, &held) {
			return nil, err
		}
		lastHeld = held
		timer := time.NewTimer(25 * time.Millisecond)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				<-timer.C
			}
			held.cause = ctx.Err()
			return nil, held
		case <-timer.C:
		}
	}
}

func acquireLock(path string) (*Lock, error) {
	directory := filepathDir(path)
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return nil, err
	}
	if err := cleanupAbandonedLockCandidates(directory); err != nil {
		return nil, err
	}
	if err := cleanupAbandonedLockOrphans(path); err != nil {
		return nil, err
	}
	file, err := createLockCandidate(directory)
	if err != nil {
		return nil, err
	}
	stagingPath := file.Name()
	if err := file.Chmod(0o600); err != nil {
		_ = removeOwnedLockFile(stagingPath, file, nil)
		return nil, err
	}
	releaseGuard, guardErr := acquireReclaimGuard(file)
	if guardErr != nil {
		_ = removeOwnedLockFile(stagingPath, file, nil)
		return nil, guardErr
	}
	payload, _ := json.Marshal(lockOwner{
		PID: os.Getpid(), CreatedAt: time.Now().UTC(), Guarded: true, StagingName: filepath.Base(stagingPath),
	})
	if err := writeLockFile(file, payload); err != nil {
		_ = removeOwnedLockFile(stagingPath, file, releaseGuard)
		return nil, err
	}
	if err := syncLockFile(file); err != nil {
		_ = removeOwnedLockFile(stagingPath, file, releaseGuard)
		return nil, err
	}
	// Publishing a hard link is an atomic no-replace operation: the canonical
	// name can never expose an empty or partially written owner record, and two
	// contenders cannot overwrite one another.
	if err := os.Link(stagingPath, path); err != nil {
		_ = removeOwnedLockFile(stagingPath, file, releaseGuard)
		if errors.Is(err, fs.ErrExist) {
			return nil, &lockHeldError{path: path, owner: readLockOwner(path)}
		}
		return nil, err
	}
	return &Lock{path: path, stagingPath: stagingPath, file: file, releaseGuard: releaseGuard}, nil
}

func readLockOwner(path string) lockOwner {
	content, err := ReadPinnedRegularFile(path, 4*1024)
	if err != nil {
		return lockOwner{}
	}
	var owner lockOwner
	if json.Unmarshal(content, &owner) != nil || owner.PID <= 0 {
		return lockOwner{}
	}
	return owner
}

func readLockOwnerFile(file *os.File) lockOwner {
	if file == nil {
		return lockOwner{}
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > 4*1024 {
		return lockOwner{}
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return lockOwner{}
	}
	content, err := io.ReadAll(io.LimitReader(file, 4*1024+1))
	if err != nil || len(content) > 4*1024 {
		return lockOwner{}
	}
	var owner lockOwner
	if json.Unmarshal(content, &owner) != nil || owner.PID <= 0 || owner.StagingName != "" && !safeLockStagingName(owner.StagingName) {
		return lockOwner{}
	}
	return owner
}

func (l *Lock) Release() error {
	if l == nil {
		return nil
	}
	var owned fs.FileInfo
	if l.file != nil {
		owned, _ = l.file.Stat()
	}
	canonicalErr := removePathIfSameFile(l.path, owned)
	stagingErr := removePathIfSameFile(l.stagingPath, owned)
	var guardErr error
	if l.releaseGuard != nil {
		guardErr = l.releaseGuard()
		l.releaseGuard = nil
	}
	if l.file != nil {
		_ = l.file.Close()
	}
	return errors.Join(guardErr, canonicalErr, stagingErr)
}

func removeOwnedLockFile(path string, file *os.File, releaseGuard func() error) error {
	var owned fs.FileInfo
	if file != nil {
		owned, _ = file.Stat()
	}
	removeErr := removePathIfSameFile(path, owned)
	var guardErr error
	if releaseGuard != nil {
		guardErr = releaseGuard()
	}
	if file != nil {
		_ = file.Close()
	}
	return errors.Join(removeErr, guardErr)
}

// The name identifies its creator before the first byte is written. Other
// processes must not reclaim the file in the create-to-guard window.
func lockCandidatePrefix() string { return ".vbear-lock-candidate-p" + strconv.Itoa(os.Getpid()) + "-" }

func candidateCreatorAlive(name string) bool {
	creator, ok := strings.CutPrefix(name, ".vbear-lock-candidate-p")
	if !ok {
		return false
	} // Older candidates rely on the existing OS guard.
	pid, _, ok := strings.Cut(creator, "-")
	if !ok {
		return false
	}
	n, err := strconv.Atoi(pid)
	return err == nil && n > 0 && processAlive(n)
}

func cleanupAbandonedLockCandidates(directory string) error {
	entries, err := os.ReadDir(directory)
	if err != nil {
		return err
	}
	candidates := 0
	for _, entry := range entries {
		if !safeLockStagingName(entry.Name()) || candidateCreatorAlive(entry.Name()) {
			continue
		}
		candidates++
		if candidates > 256 {
			return errors.New("lock directory contains too many abandoned candidates")
		}
		path := filepath.Join(directory, entry.Name())
		file, err := openReclaimCandidate(path)
		if err != nil {
			continue
		}
		releaseGuard, err := acquireReclaimGuard(file)
		if err != nil {
			_ = file.Close()
			continue
		}
		if err := removeOwnedLockFile(path, file, releaseGuard); err != nil {
			return err
		}
	}
	return nil
}

func cleanupAbandonedLockOrphans(lockPath string) error {
	directory := filepathDir(lockPath)
	entries, err := os.ReadDir(directory)
	if err != nil {
		return err
	}
	orphans := 0
	for _, entry := range entries {
		if !safeLockOrphanName(lockPath, entry.Name()) {
			continue
		}
		orphans++
		if orphans > 256 {
			return errors.New("lock directory contains too many abandoned orphans")
		}
		path := filepath.Join(directory, entry.Name())
		before, err := os.Lstat(path)
		if err != nil || !before.Mode().IsRegular() {
			continue
		}
		file, err := openReclaimCandidate(path)
		if err != nil {
			continue
		}
		opened, err := file.Stat()
		if err != nil || !os.SameFile(before, opened) {
			_ = file.Close()
			continue
		}
		releaseGuard, err := acquireReclaimGuard(file)
		if err != nil {
			_ = file.Close()
			continue
		}
		if err := removeOwnedLockFile(path, file, releaseGuard); err != nil {
			return err
		}
	}
	return nil
}

func safeLockStagingName(value string) bool {
	return filepath.Base(value) == value && strings.HasPrefix(value, ".vbear-lock-candidate-") && !strings.ContainsAny(value, `/\\`)
}

func safeLockOrphanName(lockPath, value string) bool {
	prefix := filepath.Base(lockPath) + ".orphaned-"
	if filepath.Base(value) != value || !strings.HasPrefix(value, prefix) || strings.ContainsAny(value, `/\\`) {
		return false
	}
	parts := strings.Split(strings.TrimPrefix(value, prefix), "-")
	if len(parts) != 2 {
		return false
	}
	pid, pidErr := strconv.ParseInt(parts[0], 10, 64)
	stamp, stampErr := strconv.ParseInt(parts[1], 10, 64)
	return pidErr == nil && stampErr == nil && pid > 0 && stamp > 0
}

func removePathIfSameFile(path string, owned fs.FileInfo) error {
	if path == "" {
		return nil
	}
	current, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if owned == nil || !os.SameFile(owned, current) {
		return nil
	}
	return os.Remove(path)
}

func filepathDir(path string) string {
	for i := len(path) - 1; i >= 0; i-- {
		if path[i] == '/' || path[i] == '\\' {
			if i == 0 {
				return path[:1]
			}
			return path[:i]
		}
	}
	return "."
}

package config

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestAcquireLockRecoveringDeadOwnerPreservesActiveOwner(t *testing.T) {
	path := filepath.Join(t.TempDir(), "managed-install.lock")
	owner, err := AcquireLock(path)
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Release()
	if _, err := AcquireLockRecoveringDeadOwner(path); err == nil || !strings.Contains(err.Error(), "locked by another") {
		t.Fatalf("active owner was displaced: %v", err)
	}
}

func TestAcquireLockRecoveringDeadOwnerReclaimsCrashLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "managed-install.lock")
	deadPID := os.Getpid() + 1_000_000
	for processAlive(deadPID) {
		deadPID++
	}
	payload, err := json.Marshal(lockOwner{PID: deadPID, CreatedAt: time.Now().UTC()})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	lock, err := AcquireLockRecoveringDeadOwner(path)
	if err != nil {
		t.Fatalf("recover dead owner: %v", err)
	}
	if err := lock.Release(); err != nil {
		t.Fatal(err)
	}
	if matches, err := filepath.Glob(path + ".orphaned-*"); err != nil || len(matches) != 0 {
		t.Fatalf("orphaned locks = %#v, %v", matches, err)
	}
}

func TestAcquireLockRecoveringDeadOwnerAllowsOnlyOneConcurrentReclaimer(t *testing.T) {
	path := filepath.Join(t.TempDir(), "managed-install.lock")
	deadPID := os.Getpid() + 1_000_000
	for processAlive(deadPID) {
		deadPID++
	}
	payload, err := json.Marshal(lockOwner{PID: deadPID, CreatedAt: time.Now().UTC()})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, payload, 0o600); err != nil {
		t.Fatal(err)
	}

	arrived := make(chan struct{}, 2)
	release := make(chan struct{})
	deadOwnerReclaimBeforeGuard = func() {
		arrived <- struct{}{}
		<-release
	}
	t.Cleanup(func() { deadOwnerReclaimBeforeGuard = nil })

	type result struct {
		lock *Lock
		err  error
	}
	results := make(chan result, 2)
	var started sync.WaitGroup
	started.Add(2)
	for range 2 {
		go func() {
			started.Done()
			lock, err := AcquireLockRecoveringDeadOwner(path)
			results <- result{lock: lock, err: err}
		}()
	}
	started.Wait()
	<-arrived
	// Some filesystems serialize contenders before this test seam. Releasing
	// after the first observed contender still exercises the real guard while
	// allowing a later contender to pass through the closed barrier.
	close(release)

	var winner *Lock
	failures := 0
	for range 2 {
		result := <-results
		if result.err == nil {
			if winner != nil {
				_ = result.lock.Release()
				_ = winner.Release()
				t.Fatal("two concurrent dead-owner reclaimers acquired the canonical lock")
			}
			winner = result.lock
		} else {
			failures++
		}
	}
	if winner == nil || failures != 1 {
		t.Fatalf("concurrent reclaim results: winner=%v failures=%d", winner != nil, failures)
	}
	defer winner.Release()
	owned, err := winner.file.Stat()
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := os.Lstat(path)
	if err != nil || !os.SameFile(owned, canonical) {
		t.Fatalf("winner does not own canonical lock: %v", err)
	}
}

func TestAcquireLockNeverDisplacesUnknownLockByAgeAlone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "workspace.lock")
	content := []byte("unknown owner")
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-24 * time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	if _, err := AcquireLock(path); err == nil || !strings.Contains(err.Error(), "locked by another") {
		t.Fatalf("old unknown lock was displaced: %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != string(content) {
		t.Fatalf("old unknown lock changed: %q, %v", got, err)
	}
}

func TestAcquireLockTreatsGuardedPIDReuseAsRecoverable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "workspace.lock")
	payload, err := json.Marshal(lockOwner{PID: os.Getpid(), CreatedAt: time.Now().Add(-time.Hour).UTC(), Guarded: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	lock, err := AcquireLock(path)
	if err != nil {
		t.Fatalf("guarded lock with reused live PID was not recovered: %v", err)
	}
	if err := lock.Release(); err != nil {
		t.Fatal(err)
	}
	for _, pattern := range []string{path + ".orphaned-*", filepath.Join(filepath.Dir(path), ".vbear-lock-candidate-*")} {
		matches, err := filepath.Glob(pattern)
		if err != nil || len(matches) != 0 {
			t.Fatalf("crash recovery left stale lock aliases for %q: %#v, %v", pattern, matches, err)
		}
	}
}

func TestAcquireLockSyncFailureDoesNotLeaveCanonicalOwner(t *testing.T) {
	path := filepath.Join(t.TempDir(), "workspace.lock")
	original := syncLockFile
	syncLockFile = func(_ *os.File) error { return errors.New("simulated lock sync failure") }
	t.Cleanup(func() { syncLockFile = original })
	if _, err := AcquireLock(path); err == nil || !strings.Contains(err.Error(), "simulated lock sync failure") {
		t.Fatalf("sync failure error = %v", err)
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed acquisition left canonical lock: %v", err)
	}
}

func TestAcquireLockCandidateCreateAndWriteFailuresNeverPublish(t *testing.T) {
	for _, test := range []struct {
		name    string
		install func(*testing.T)
	}{
		{
			name: "create",
			install: func(t *testing.T) {
				original := createLockCandidate
				createLockCandidate = func(_ string) (*os.File, error) {
					return nil, errors.New("simulated lock candidate create failure")
				}
				t.Cleanup(func() { createLockCandidate = original })
			},
		},
		{
			name: "partial write",
			install: func(t *testing.T) {
				original := writeLockFile
				writeLockFile = func(file *os.File, _ []byte) error {
					_, _ = file.Write([]byte(`{"pid":`))
					return errors.New("simulated partial lock owner write")
				}
				t.Cleanup(func() { writeLockFile = original })
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "workspace.lock")
			test.install(t)
			if _, err := AcquireLock(path); err == nil || !strings.Contains(err.Error(), "simulated") {
				t.Fatalf("candidate failure error = %v", err)
			}
			if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("candidate failure published canonical lock: %v", err)
			}
			matches, err := filepath.Glob(filepath.Join(filepath.Dir(path), ".vbear-lock-candidate-*"))
			if err != nil || len(matches) != 0 {
				t.Fatalf("failed candidate cleanup = %#v, %v", matches, err)
			}
		})
	}
}

func TestCandidateSurvivesCleanupBeforeCreatorAcquiresGuard(t *testing.T) {
	dir := t.TempDir()
	candidate, err := newLockCandidate(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer candidate.Close()
	if err := cleanupAbandonedLockCandidates(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(candidate.Name()); err != nil {
		t.Fatalf("live creator lost its staging entry: %v", err)
	}
}

func TestAcquireLockAbandonedUnpublishedCandidateDoesNotBlock(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "workspace.lock")
	abandoned, err := newLockCandidate(directory)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := abandoned.Write([]byte(`{"pid":`)); err != nil {
		t.Fatal(err)
	}
	if err := abandoned.Close(); err != nil {
		t.Fatal(err)
	}
	lock, err := AcquireLock(path)
	if err != nil {
		t.Fatalf("abandoned unpublished candidate blocked acquisition: %v", err)
	}
	if err := lock.Release(); err != nil {
		t.Fatal(err)
	}
}

func TestAcquireLockRecoversNormalWorkspaceLockAfterProcessExit(t *testing.T) {
	if os.Getenv("VBEAR_LOCK_CRASH_CHILD") == "1" {
		path := os.Getenv("VBEAR_LOCK_CRASH_PATH")
		lock, err := AcquireLock(path)
		if err != nil || lock == nil {
			os.Exit(2)
		}
		// Exit without Release to model SIGKILL/crash semantics. The operating
		// system closes the descriptor while the canonical lock file remains.
		os.Exit(0)
	}

	path := filepath.Join(t.TempDir(), "workspace.lock")
	command := exec.Command(os.Args[0], "-test.run=^TestAcquireLockRecoversNormalWorkspaceLockAfterProcessExit$")
	command.Env = append(os.Environ(), "VBEAR_LOCK_CRASH_CHILD=1", "VBEAR_LOCK_CRASH_PATH="+path)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("crash-lock child: %v\n%s", err, output)
	}
	if _, err := os.Lstat(path); err != nil {
		t.Fatalf("child did not leave canonical crash lock: %v", err)
	}
	lock, err := AcquireLock(path)
	if err != nil {
		t.Fatalf("normal AcquireLock did not recover exited owner: %v", err)
	}
	if err := lock.Release(); err != nil {
		t.Fatal(err)
	}
	for _, pattern := range []string{path + ".orphaned-*", filepath.Join(filepath.Dir(path), ".vbear-lock-candidate-*")} {
		matches, err := filepath.Glob(pattern)
		if err != nil || len(matches) != 0 {
			t.Fatalf("subprocess crash recovery left stale lock aliases for %q: %#v, %v", pattern, matches, err)
		}
	}
}

func TestAcquireLockScavengesOrphanAfterReclaimerProcessExit(t *testing.T) {
	if os.Getenv("VBEAR_LOCK_RECLAIMER_CRASH_CHILD") == "1" {
		path := os.Getenv("VBEAR_LOCK_RECLAIMER_CRASH_PATH")
		deadOwnerReclaimAfterRename = func() { os.Exit(0) }
		_, _ = AcquireLock(path)
		os.Exit(2)
	}

	directory := t.TempDir()
	path := filepath.Join(directory, "workspace.lock")
	deadPID := os.Getpid() + 1_000_000
	for processAlive(deadPID) {
		deadPID++
	}
	payload, err := json.Marshal(lockOwner{PID: deadPID, CreatedAt: time.Now().UTC()})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	command := exec.Command(os.Args[0], "-test.run=^TestAcquireLockScavengesOrphanAfterReclaimerProcessExit$")
	command.Env = append(os.Environ(), "VBEAR_LOCK_RECLAIMER_CRASH_CHILD=1", "VBEAR_LOCK_RECLAIMER_CRASH_PATH="+path)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("reclaimer-crash child: %v\n%s", err, output)
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("crashed reclaimer unexpectedly left a canonical lock: %v", err)
	}
	orphans, err := filepath.Glob(path + ".orphaned-*")
	if err != nil || len(orphans) != 1 {
		t.Fatalf("crashed reclaimer orphan fixture = %#v, %v", orphans, err)
	}
	lock, err := AcquireLock(path)
	if err != nil {
		t.Fatalf("acquire after reclaimer crash: %v", err)
	}
	if err := lock.Release(); err != nil {
		t.Fatal(err)
	}
	for _, pattern := range []string{path + ".orphaned-*", filepath.Join(directory, ".vbear-lock-candidate-*")} {
		matches, err := filepath.Glob(pattern)
		if err != nil || len(matches) != 0 {
			t.Fatalf("reclaimer recovery left aliases for %q: %#v, %v", pattern, matches, err)
		}
	}
}

func TestAcquireLockContextWaitsForOwnerAndRecovers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "workspace.lock")
	owner, err := AcquireLock(path)
	if err != nil {
		t.Fatal(err)
	}
	released := make(chan struct{})
	go func() {
		time.Sleep(75 * time.Millisecond)
		_ = owner.Release()
		close(released)
	}()

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	started := time.Now()
	acquired, err := AcquireLockContext(ctx, path, time.Hour)
	if err != nil {
		t.Fatalf("AcquireLockContext: %v", err)
	}
	defer acquired.Release()
	if elapsed := time.Since(started); elapsed < 50*time.Millisecond {
		t.Fatalf("lock acquisition did not wait for owner: %s", elapsed)
	}
	<-released
}

func TestAcquireLockContextTimeoutReportsOwnerAndRetry(t *testing.T) {
	path := filepath.Join(t.TempDir(), "workspace.lock")
	owner, err := AcquireLock(path)
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Release()

	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	_, err = AcquireLockContext(ctx, path, time.Hour)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v; want wrapped deadline", err)
	}
	message := err.Error()
	for _, expected := range []string{path, "after waiting", "retry", "pid " + strconv.Itoa(os.Getpid())} {
		if !strings.Contains(message, expected) {
			t.Fatalf("error %q does not contain %q", message, expected)
		}
	}
}

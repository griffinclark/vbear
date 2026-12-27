package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/griffinclark/vbear/internal/config"
	"github.com/griffinclark/vbear/internal/harness"
)

var (
	hostDigest   = regexp.MustCompile("^[a-f0-9]{64}$")
	dailyHeading = regexp.MustCompile("(?m)^#{1,6} Daily coding harness sync[ \\t]*\\r?$")
	ownedDaily   = regexp.MustCompile(`<!-- vbear:daily ([a-f0-9]{64}) -->`)
)

type dailyReport struct {
	Status    string `json:"status"`
	Root      string `json:"repository,omitempty"`
	Installed string `json:"installed,omitempty"`
	Version   string `json:"version,omitempty"`
	Current   string `json:"current,omitempty"`
	Primary   string `json:"primary,omitempty"`
}

func pinnedHarness(ctx context.Context) (dailyReport, error) {
	result := dailyReport{Status: "unmanaged"}
	git := exec.CommandContext(ctx, "git", "rev-parse", "--show-toplevel")
	git.Env = append(git.Environ(), "LC_ALL=C")
	b, err := git.Output()
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			return result, fmt.Errorf("vbear needs Git: %w", err)
		}
		// Git also refuses a repository that belongs to another user.
		if bytes.Contains(exit.Stderr, []byte("dubious ownership")) {
			return result, errors.New(strings.TrimSpace(string(exit.Stderr)))
		}
		return result, nil
	}
	result.Root = strings.TrimSpace(string(b))
	base := filepath.Join(result.Root, ".vbear")
	info, err := os.Lstat(base)
	if errors.Is(err, fs.ErrNotExist) {
		return result, nil
	}
	if err != nil {
		return result, err
	}
	if !info.IsDir() {
		return result, errors.New("expected a repository-owned .vbear directory")
	}
	pin, err := config.ReadPinnedRegularFile(filepath.Join(base, "harness.json"), 2<<20)
	if errors.Is(err, fs.ErrNotExist) {
		return result, nil
	}
	if err != nil {
		return result, err
	}
	var p struct{ Version, Digest string }
	if err := json.Unmarshal(pin, &p); err != nil {
		return result, err
	}
	if p.Version == "" || !hostDigest.MatchString(p.Digest) {
		return result, errors.New("invalid repository harness receipt")
	}
	result.Installed, result.Version = p.Digest, p.Version
	return result, nil
}

func (a *App) harnessDaily(ctx context.Context, l harness.Library, args []string) error {
	if len(args) != 0 {
		return errors.New("usage: vbear harness daily")
	}
	report, err := pinnedHarness(ctx)
	if err != nil {
		return err
	}
	catalog, err := l.Catalog()
	if err != nil {
		return err
	}
	report.Current = catalog.Primary
	if row, ok := catalog.FindRepository(report.Root); ok && row.Mode == harness.PersonalMode {
		report.Primary = catalog.Primary
		report.Status = "personal"
		return a.printHarness(report)
	}
	if report.Installed != "" {
		switch {
		case catalog.Primary == "":
			report.Status = "library_empty"
		case catalog.Primary == report.Installed:
			report.Status = "current"
		default:
			report.Status = "update_available"
		}
	}
	return a.printHarness(report)
}

const dailyStart = "<!-- vbear:daily "
const dailyEnd = "<!-- /vbear:daily -->"

const scopedDailyText = "For the first turn of a new interactive coding chat in a checkout with .vbear/harness.json at its Git root, run `vbear harness daily`. If it reports `update_available`, tell the user that the project is pinned to a different release than the one they use elsewhere. For those checkouts, this replaces any other daily harness check in this file."
const allDailyText = "For the first turn of each new interactive coding chat on this computer, run `vbear harness daily`. If it reports `update_available`, tell the user that the project is pinned to a different release than the one they use elsewhere. This replaces any other daily harness check in this file."
const dailyExclusions = " Skip the daily call in a resumed chat, automation or subagent, for read-only work, or when the user asks to skip it."

// earlierDailyTexts are the SHA-256 sums of paragraphs that older builds wrote.
// Enrollment still recognizes them, so it can replace or remove them.
var earlierDailyTexts = []string{
	"cf26f37d03c0472655196d2864b1e4f8a7f91a681804c20ac0d40ac787d06a67",
	"f476d15e2cc1ba3b06d2516e0aaacc020a73c2f2150f1588ce0957308b48728f",
	"b1970ec3b3759f509f88a3e38e144ca80cc8fd88969d56b51ae5a790c79e62b4",
	"3da008dd81eb5b5754f7dffe5d344db60af42c543c78674d4374e1f9c455137a",
}

func dailyBlock(before []byte, backupID, text string) string {
	eol := "\n"
	if bytes.Contains(before, []byte("\r\n")) {
		eol = "\r\n"
	}
	var lines []string
	lines = append(lines, "", dailyStart+backupID+" -->")
	if !dailyHeading.Match(before) {
		lines = append(lines, "### Daily coding harness sync", "")
	}
	return strings.Join(append(lines, text+dailyExclusions, dailyEnd, ""), eol)
}

// The marker addresses the immutable private backup. It is enough to recover
// after any interruption: the host write is one compare-and-swap, and an
// unrecognized or edited marker never authorizes replacement of user content.
func (a *App) harnessEnrollment(l harness.Library, command string, args []string) error {
	all := command == "enroll" && len(args) == 1 && args[0] == "--all"
	if len(args) != 0 && !all {
		return errors.New("usage: vbear harness enroll [--all] | unenroll")
	}
	home := os.Getenv("CODEX_HOME")
	if home == "" {
		user, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		home = filepath.Join(user, ".codex")
	}
	home, err := filepath.Abs(home)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(home, 0700); err != nil {
		return err
	}
	// Dotfile managers link the folder or the file. Edit the real file.
	if home, err = filepath.EvalSymlinks(home); err != nil {
		return err
	}
	lock, err := config.AcquireLock(filepath.Join(l.Dir, "enrollment.lock"))
	if err != nil {
		return err
	}
	defer lock.Release()
	name := filepath.Join(home, "AGENTS.md")
	if target, err := filepath.EvalSymlinks(name); err == nil {
		name = target
	}
	current, err := config.ReadPinnedRegularFile(name, 2<<20)
	absent := errors.Is(err, fs.ErrNotExist)
	if err != nil && !absent {
		return err
	}
	info, err := os.Lstat(name)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	mode := fs.FileMode(0600)
	if !absent {
		if info == nil || !info.Mode().IsRegular() {
			return errors.New("host instructions changed during access")
		}
		mode = info.Mode().Perm()
	} else if info != nil {
		return errors.New("host instructions changed during access")
	}
	found := ownedDaily.FindSubmatch(current)
	hasMarker := bytes.Contains(current, []byte(dailyStart)) || bytes.Contains(current, []byte(dailyEnd))
	if hasMarker && (found == nil || bytes.Count(current, []byte(dailyStart)) != 1 || bytes.Count(current, []byte(dailyEnd)) != 1) {
		return errors.New("the managed daily paragraph was edited; preserve it and reconcile before changing enrollment")
	}
	if command == "unenroll" && !hasMarker {
		return a.emitValue(map[string]string{"status": "not_enrolled"}, "This host has no vbear daily enrollment.")
	}
	backupDir := filepath.Join(home, "vbear-enrollment")
	if err := config.EnsurePrivateDir(backupDir); err != nil {
		return err
	}
	var installed string
	original := current
	id := fmt.Sprintf("%x", sha256.Sum256(current))
	if hasMarker {
		id = string(found[1])
		original, err = config.ReadPinnedRegularFile(filepath.Join(backupDir, id+".md"), 2<<20)
		if err != nil {
			return fmt.Errorf("read original host backup: %w", err)
		}
		if fmt.Sprintf("%x", sha256.Sum256(original)) != id {
			return errors.New("harness enrollment backup failed integrity check")
		}
		before, after, _ := strings.Cut(dailyBlock(original, id, "\x00"), "\x00")
		if _, rest, ok := strings.Cut(string(current), before); ok {
			text, _, ok := strings.Cut(rest, after)
			sum := fmt.Sprintf("%x", sha256.Sum256([]byte(text)))
			if ok && (text == scopedDailyText || text == allDailyText || slices.Contains(earlierDailyTexts, sum)) {
				installed = before + text + after
			}
		}
		if installed == "" {
			return errors.New("the managed daily paragraph was edited; preserve it and reconcile before changing enrollment")
		}
	}
	backup := filepath.Join(backupDir, id+".md")
	if !hasMarker {
		old, err := config.ReadPinnedRegularFile(backup, 2<<20)
		if errors.Is(err, fs.ErrNotExist) {
			if err := config.AtomicWriteIfUnchanged(backup, original, 0600, nil, nil); err != nil {
				return err
			}
		} else if err != nil {
			return err
		} else if !bytes.Equal(old, original) {
			return errors.New("harness enrollment backup failed integrity check")
		}
	}
	if err := config.CheckPrivatePath(backup, false); err != nil {
		return err
	}
	var updated []byte
	status := "enrolled"
	if command == "unenroll" {
		status = "unenrolled"
		updated = bytes.Replace(current, []byte(installed), nil, 1)
	} else {
		text := scopedDailyText
		if all {
			text = allDailyText
		}
		next := dailyBlock(original, id, text)
		if hasMarker {
			updated = bytes.Replace(current, []byte(installed), []byte(next), 1)
		} else {
			i := len(current)
			if loc := dailyHeading.FindIndex(current); loc != nil {
				i = loc[1]
				if i > 0 && current[i-1] == '\r' {
					i--
				}
			}
			updated = append(updated, current[:i]...)
			updated = append(updated, next...)
			updated = append(updated, current[i:]...)
		}
	}
	if !bytes.Equal(current, updated) {
		if err := config.AtomicWriteIfUnchanged(name, updated, mode, info, current); err != nil {
			return err
		}
	}
	return a.emitValue(map[string]any{"status": status, "all": all, "file": name, "backup": backup}, "Daily harness "+status+". Personal instructions backup: "+backup)
}

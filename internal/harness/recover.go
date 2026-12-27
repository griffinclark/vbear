package harness

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// Installation receipts carry the portable file inventory so another machine can
// recover a release from a checkout without reading its private project records.
type receipt struct {
	Name        string    `json:"name"`
	Version     string    `json:"version"`
	Digest      string    `json:"digest"`
	Source      string    `json:"source,omitempty"`
	Files       []string  `json:"files,omitempty"`
	Executables *[]string `json:"executables,omitempty"`
}

func releaseReceipt(r Release, digest string) ([]byte, error) {
	pin := receipt{Name: r.Name, Version: r.Version, Source: r.Source, Digest: digest, Files: make([]string, 0, len(r.Files))}
	exe := []string{}
	for _, f := range r.Files {
		if f.Executable {
			exe = append(exe, f.Path)
		}
		pin.Files = append(pin.Files, f.Path)
	}
	sort.Strings(pin.Files)
	sort.Strings(exe)
	pin.Executables = &exe
	return json.MarshalIndent(pin, "", "  ")
}

func ImportCheckout(dir string) (Release, error) {
	r, _, err := CheckoutRelease(dir)
	if err == nil && len(r.Files) == 0 {
		err = errors.New("this project has no pinned harness release")
	}
	return r, err
}

// CheckoutRelease reads the release that a checkout pins from its own files, so
// it works in a new clone. The release is empty when nothing is pinned.
func CheckoutRelease(dir string) (Release, string, error) {
	root, err := filepath.Abs(dir)
	if err != nil {
		return Release{}, "", err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return Release{}, "", err
	}
	repo := repository{root: root}
	meta, err := repo.read(receiptPath)
	if err != nil {
		return Release{}, "", err
	}
	if meta.Kind != "file" {
		return Release{}, "", nil
	}
	var pin receipt
	if err = json.Unmarshal([]byte(meta.Data), &pin); err != nil {
		return Release{}, "", err
	}
	if !digestPattern.MatchString(pin.Digest) || len(pin.Files) < 2 || len(pin.Files) > 4096 {
		return Release{}, "", errors.New("invalid release inventory in installation receipt")
	}
	r := Release{Name: pin.Name, Source: pin.Source, Version: pin.Version}
	for _, p := range pin.Files {
		r.Files = append(r.Files, File{Path: p})
	}
	// Validate every path before opening any inventoried file.
	if _, err = r.Digest(); err != nil {
		return Release{}, "", err
	}
	portableModes := map[string]bool{}
	if pin.Executables != nil {
		listed := map[string]bool{}
		for _, p := range pin.Files {
			listed[p] = true
		}
		for _, p := range *pin.Executables {
			if !listed[p] || portableModes[p] {
				return Release{}, "", errors.New("invalid executable inventory in receipt")
			}
			portableModes[p] = true
		}
	} else if runtime.GOOS == "windows" {
		portableModes, err = gitExecutableFiles(root)
		if err != nil {
			return Release{}, "", err
		}
	}
	total := 0
	for i, f := range r.Files {
		item, err := repo.read(harnessDir + "/" + f.Path)
		if err != nil {
			return Release{}, "", err
		}
		if item.Kind != "file" {
			return Release{}, "", fmt.Errorf("missing portable file %s", f.Path)
		}
		total += len(item.Data)
		if total > MaxBytes {
			return Release{}, "", errors.New("checkout release exceeds 8 MiB")
		}
		r.Files[i].Content = item.Data
		nativeExec := item.Mode.Perm()&0111 != 0
		if runtime.GOOS == "windows" {
			nativeExec = portableModes[f.Path]
		} else if pin.Executables != nil && nativeExec != portableModes[f.Path] {
			return Release{}, "", fmt.Errorf("executable mode changed at %s", f.Path)
		}
		r.Files[i].Executable = nativeExec
	}
	if err = requireDigest(r, pin.Digest); err != nil {
		return Release{}, "", err
	}
	return r, pin.Digest, nil
}

// Older portable receipts predate the executable inventory. Git retains this
// bit on NTFS even when core.filemode is false. The release digest verifies the
// recovered result and rejects incomplete or inconsistent old checkouts.
func gitExecutableFiles(root string) (map[string]bool, error) {
	raw, err := gitValue(root, "ls-files", "--stage", "-z", "--", harnessDir+"/")
	if err != nil {
		return nil, err
	}
	files := map[string]bool{}
	for _, record := range strings.Split(raw, "\x00") {
		header, name, ok := strings.Cut(record, "\t")
		if !ok {
			continue
		}
		meta := strings.Fields(header)
		if len(meta) == 3 && meta[2] == "0" {
			files[strings.TrimPrefix(name, harnessDir+"/")] = meta[0] == "100755"
		}
	}
	return files, nil
}

// Capture selects individual portable files from an installed harness. Its
// callers choose the paths, so private project records are never scanned.
func Capture(dir string, base Release, version string, paths []string) (Release, error) {
	if version == base.Version || len(paths) == 0 {
		return Release{}, errors.New("choose a new version and at least one portable path")
	}
	parent, err := base.Digest()
	if err != nil {
		return Release{}, err
	}
	files := make(map[string]File, len(base.Files))
	for _, f := range base.Files {
		files[f.Path] = f
	}
	for _, p := range paths {
		if _, ok := files[p]; !ok {
			files[p] = File{Path: p}
		}
	}
	r := Release{Name: base.Name, Version: version, Source: "Reviewed repository files on vbear release " + parent}
	for _, f := range files {
		r.Files = append(r.Files, f)
	}
	// Validate all destinations before reading the source checkout.
	if _, err = r.Digest(); err != nil {
		return Release{}, err
	}
	root, err := filepath.Abs(dir)
	if err != nil {
		return Release{}, err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return Release{}, err
	}
	repo := repository{root: root}
	var gitModes map[string]bool
	if runtime.GOOS == "windows" {
		gitModes, err = gitExecutableFiles(root)
		if err != nil {
			return Release{}, err
		}
	}
	changed := false
	for _, p := range paths {
		img, err := repo.read(harnessDir + "/" + p)
		if err != nil {
			return Release{}, err
		}
		if img.Kind != "file" {
			return Release{}, fmt.Errorf("expected regular portable file %s", p)
		}
		executable := img.Mode.Perm()&0111 != 0
		if runtime.GOOS == "windows" {
			executable = files[p].Executable
			if mode, tracked := gitModes[p]; tracked {
				executable = mode
			}
		}
		f := File{Path: p, Content: img.Data, Executable: executable}
		if files[p] != f {
			changed = true
		}
		files[p] = f
	}
	if !changed {
		return Release{}, errors.New("selected files already match the release")
	}
	r.Files = r.Files[:0]
	for _, f := range files {
		r.Files = append(r.Files, f)
	}
	_, err = r.Digest()
	return r, err
}

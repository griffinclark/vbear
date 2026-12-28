// Layers describe what a project's agents follow, in the order that wins, for
// the local editor. They come from the same Selection that agents are served.
package harness

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/griffinclark/vbear/internal/config"
)

// Layer identities. A shared subharness is sharedLayer followed by its name.
const (
	projectLayer  = "project"
	releaseLayer  = "release"
	checkoutLayer = "checkout"
	sharedLayer   = "shared/"
)

// LayerFile is one file of a layer. ReplacedBy names the layer whose file
// agents get instead.
type LayerFile struct {
	DocumentInfo
	ReplacedBy string `json:"replaced_by,omitempty"`
	// SameIn lists shared subharnesses with the same copy that are on together
	// with this one. Saving the file changes them too.
	SameIn []LayerCopy `json:"same_in,omitempty"`
}

// LayerCopy is a shared subharness that holds the same skill or tool.
type LayerCopy struct {
	Name     string   `json:"name"`
	Title    string   `json:"title"`
	Projects []string `json:"projects"`
}

// LayerClash is a shared subharness that is on and supplies a different copy of
// a skill or tool, so the two cannot be on together.
type LayerClash struct {
	Name  string `json:"name"`
	Title string `json:"title"`
	Item  string `json:"item"`
}

// Layer is one source of rules, skills, documents and tools.
type Layer struct {
	ID          string       `json:"id"`
	Title       string       `json:"title"`
	Description string       `json:"description,omitempty"`
	Version     string       `json:"version,omitempty"`
	On          bool         `json:"on"`
	Suggested   bool         `json:"suggested,omitempty"`
	Projects    []string     `json:"projects,omitempty"`
	Clashes     []LayerClash `json:"clashes,omitempty"`
	Files       []LayerFile  `json:"files"`
	Problem     string       `json:"problem,omitempty"`

	files []File
	items map[string]string // what a shared subharness supplies
}

// ProjectLayers lists a project's layers with the one that wins first. A
// checkout with no remote has no identity to keep switches under, so no layers.
type ProjectLayers struct {
	Path       string  `json:"path"`
	Repository string  `json:"repository"`
	Mode       string  `json:"mode"`
	Layers     []Layer `json:"layers"`
}

// waitForLock lets overlapping page reads and saves take turns.
func waitForLock(path string) (*config.Lock, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return config.AcquireLockContext(ctx, path, 0)
}

// layerRepository returns "" when the checkout has no usable remote.
func (l Library) layerRepository(dir string) (string, error) {
	if _, err := l.Catalog(); err != nil {
		return "", err
	}
	if _, err := l.sharedIndex(); err != nil {
		return "", err
	}
	id, err := l.ResolveRepository(dir)
	if err != nil {
		return "", nil
	}
	return id, nil
}

// ProjectLayers reads the layers for the checkout at dir.
func (l Library) ProjectLayers(dir string) (ProjectLayers, error) {
	view := ProjectLayers{Path: dir, Layers: []Layer{}}
	sel, selectErr := l.Select(dir)
	view.Mode = sel.Mode
	var err error
	if view.Repository, err = l.layerRepository(dir); err != nil || view.Repository == "" {
		return view, errors.Join(selectErr, err)
	}

	config, err := l.ProjectConfig(dir)
	if err != nil {
		return view, errors.Join(selectErr, err)
	}
	project := Layer{ID: projectLayer, Title: projectTitle(view.Repository), Description: projectDescription, On: true}
	own, _, err := l.SelectedExtension(view.Repository)
	if err != nil {
		return view, err
	}
	if own != nil {
		project.On, project.Version, project.files = true, own.Version, own.Files
		for _, state := range config.Extensions {
			if state.Scope == "project" {
				project.On = state.On
			}
		}
	}
	shared, err := l.sharedLayers(config)
	if err != nil {
		return view, err
	}
	release := Layer{ID: releaseLayer, Title: "Primary harness", Version: sel.Version, On: true, files: sel.Release.Files}
	if selectErr != nil {
		// One damaged subharness stops agents here from reading anything. Keep the
		// page, because its switch is the way out.
		i := slices.IndexFunc(shared, func(layer Layer) bool { return layer.On && layer.Problem != "" })
		if i < 0 {
			return view, selectErr
		}
		view.Mode = PersonalMode
		release.Problem = "Agents here can't read any of this until " + shared[i].Title + " is off."
		view.Layers = append(append([]Layer{project}, shared...), release)
		markReplaced(view.Layers, sel)
		return view, nil
	}
	if sel.Mode != PersonalMode {
		release.Title = "Pinned release"
	}
	view.Layers = append(append([]Layer{project}, shared...), release)
	markReplaced(view.Layers, sel)

	if sel.Mode != PersonalMode {
		return view, nil // A pinned release takes no files from the checkout.
	}
	checkout := Layer{ID: checkoutLayer, Title: "Files in this checkout", On: true, Files: []LayerFile{}}
	if documents, err := l.viewWithLock(dir, waitForLock); err != nil {
		checkout.Problem = err.Error()
	} else {
		for _, doc := range documents.Documents {
			if doc.Source == "repository" {
				doc.Source = checkoutLayer
				checkout.Files = append(checkout.Files, LayerFile{DocumentInfo: doc})
			}
		}
	}
	if len(checkout.Files) > 0 || checkout.Problem != "" {
		view.Layers = append(view.Layers, checkout)
	}
	return view, nil
}

// sharedLayers lists every shared subharness by title, on or off.
func (l Library) sharedLayers(config ProjectConfig) ([]Layer, error) {
	list, _, err := l.Subharnesses()
	if err != nil {
		return nil, err
	}
	layers := []Layer{}
	for _, s := range list {
		if s.Scope != "shared" {
			continue
		}
		layer := Layer{ID: sharedLayer + s.Name, Title: s.Title, Description: s.Description, Version: s.Version, Projects: s.Projects}
		bundle, err := l.ReadShared(s.Name, s.Digest)
		if err == nil {
			_, err = bundle.Info()
		}
		if err != nil {
			layer.Description = ""
			layer.Problem = "This subharness is damaged. To restore an earlier version, choose one from: vbear harness subharness show " + s.Name
		} else {
			layer.files, layer.items = bundle.Files, suppliedItems(bundle.Files)
		}
		for _, state := range config.Extensions {
			if state.Scope == "shared" && state.Name == s.Name {
				layer.On, layer.Suggested = state.On, state.Suggested && !state.On
			}
		}
		layers = append(layers, layer)
	}
	sort.SliceStable(layers, func(i, j int) bool {
		return strings.ToLower(layers[i].Title) < strings.ToLower(layers[j].Title)
	})
	for i := range layers {
		for _, other := range layers {
			if layers[i].On || !other.On {
				continue
			}
			if item := sharedItem(layers[i], other); item != "" {
				layers[i].Clashes = append(layers[i].Clashes, LayerClash{strings.TrimPrefix(other.ID, sharedLayer), other.Title, item})
			}
		}
	}
	return layers, nil
}

// sharedItem returns the first skill or tool, such as skills/release, of which
// the layers have different copies. checkClashes refuses exactly these pairs.
func sharedItem(a, b Layer) string {
	for _, item := range sortedNames(a.items) {
		if other, ok := b.items[item]; ok && other != a.items[item] {
			return item
		}
	}
	return ""
}

// copiesTogether finds the layers that have to change with the one called id: each
// has the same copy of item and is on in a project together with another of them.
func copiesTogether(layers []Layer, id, item string) []LayerCopy {
	at := slices.IndexFunc(layers, func(layer Layer) bool { return layer.ID == id })
	if at < 0 || item == "" {
		return nil
	}
	want := layers[at].items[item]
	if want == "" {
		return nil
	}
	var copies []LayerCopy
	found, queue := map[string]bool{id: true}, []Layer{layers[at]}
	for ; len(queue) > 0; queue = queue[1:] {
		for _, other := range layers {
			together := slices.ContainsFunc(other.Projects, func(p string) bool { return slices.Contains(queue[0].Projects, p) })
			if found[other.ID] || !strings.HasPrefix(other.ID, sharedLayer) || !together || other.items[item] != want {
				continue
			}
			found[other.ID] = true
			queue = append(queue, other)
			copies = append(copies, LayerCopy{strings.TrimPrefix(other.ID, sharedLayer), other.Title, other.Projects})
		}
	}
	return copies
}

// itemOf returns the skill or tool that a file belongs to, or "".
func itemOf(file string) string {
	parts := strings.SplitN(file, "/", 3)
	if len(parts) < 2 || parts[0] != "skills" && parts[0] != "tools" {
		return ""
	}
	return strings.ToLower(parts[0] + "/" + parts[1])
}

// markReplaced fills in each layer's files and which layer's copy agents get.
func markReplaced(layers []Layer, sel Selection) {
	effective := sel.Files()
	source := func(layer Layer) string {
		if name, ok := strings.CutPrefix(layer.ID, sharedLayer); ok {
			return ActiveExtension{SharedRef: SharedRef{Name: name}}.source()
		}
		return map[string]string{projectLayer: "repository", releaseLayer: "primary"}[layer.ID]
	}
	titles := map[string]string{}
	for _, layer := range layers {
		titles[source(layer)] = layer.Title
	}
	for i := range layers {
		layer := &layers[i]
		layer.Files = []LayerFile{}
		copies := map[string][]LayerCopy{}
		if strings.HasPrefix(layer.ID, sharedLayer) {
			for item := range layer.items {
				copies[item] = copiesTogether(layers, layer.ID, item)
			}
		}
		for _, f := range layer.files {
			info := DocumentInfo{f.Path, layer.ID, documentRevision(f.Content, f.Executable), f.Executable}
			served := f.Path
			if name, ok := strings.CutPrefix(layer.ID, sharedLayer); ok && !strings.HasPrefix(served, "skills/") && !strings.HasPrefix(served, "tools/") {
				served = ActiveExtension{SharedRef: SharedRef{Name: name}}.directory() + served
			}
			replaced := ""
			if layer.On {
				winner, ok := effective[served]
				if parts := strings.SplitN(served, "/", 3); !ok && len(parts) == 3 && parts[0] == "skills" {
					// The whole skill was replaced, including files the new one lacks.
					winner = effective["skills/"+parts[1]+"/SKILL.md"]
				}
				// Shared subharnesses that are on together have the same copy, so
				// neither replaces the other.
				same := strings.HasPrefix(layer.ID, sharedLayer) && strings.HasPrefix(winner.Source, "extension:")
				if winner.Source != source(*layer) && !same {
					replaced = titles[winner.Source]
				}
			}
			layer.Files = append(layer.Files, LayerFile{info, replaced, copies[itemOf(f.Path)]})
		}
	}
}

// LayerDocument reads one file from a layer's current version.
func (l Library) LayerDocument(dir, id, file string) (Document, error) {
	if id == checkoutLayer {
		view, err := l.viewWithLock(dir, waitForLock)
		if err != nil {
			return Document{}, err
		}
		doc, err := view.Document(file)
		if err != nil || doc.Source != "repository" {
			return Document{}, fmt.Errorf("%s: %w", file, fs.ErrNotExist)
		}
		doc.Source = checkoutLayer
		return doc, nil
	}
	files, err := l.layerFiles(dir, id)
	if err != nil {
		return Document{}, err
	}
	for _, f := range files {
		if f.Path == file {
			return Document{DocumentInfo{f.Path, id, documentRevision(f.Content, f.Executable), f.Executable}, f.Content}, nil
		}
	}
	return Document{}, fmt.Errorf("%s: %w", file, fs.ErrNotExist)
}

func (l Library) layerFiles(dir, id string) ([]File, error) {
	if name, ok := strings.CutPrefix(id, sharedLayer); ok {
		bundle, _, err := l.currentShared(name)
		return bundle.Files, err
	}
	switch id {
	case releaseLayer:
		sel, err := l.Select(dir)
		return sel.Release.Files, err
	case projectLayer:
		repository, err := l.ResolveRepository(dir)
		if err != nil {
			return nil, err
		}
		own, _, err := l.SelectedExtension(repository)
		if err != nil || own == nil {
			return nil, err
		}
		return own.Files, nil
	}
	return nil, fmt.Errorf("unknown layer %q", id)
}

func (l Library) currentShared(name string) (Shared, string, error) {
	refs, err := l.SharedExtensions()
	if err != nil {
		return Shared{}, "", err
	}
	for _, ref := range refs {
		if ref.Name == name {
			bundle, err := l.ReadShared(name, ref.Digest)
			return bundle, ref.Digest, err
		}
	}
	return Shared{}, "", fmt.Errorf("shared subharness %s: %w", name, fs.ErrNotExist)
}

// layerProject confirms the page still describes the checkout it was opened for.
func (l Library) layerProject(dir, seen string) (string, error) {
	repository, err := l.layerRepository(dir)
	if err != nil {
		return "", err
	}
	if repository == "" || repository != seen {
		return "", fmt.Errorf("%w: this checkout now belongs to another project; refresh the page", ErrConflict)
	}
	return repository, nil
}

// SwitchLayers turns subharnesses on and off for the project at dir.
func (l Library) SwitchLayers(dir, seen string, on, off []string) (ProjectLayers, error) {
	repository, err := l.layerProject(dir, seen)
	if err != nil {
		return ProjectLayers{}, err
	}
	if err := l.SwitchExtensions(repository, on, off); err != nil {
		return ProjectLayers{}, err
	}
	return l.ProjectLayers(dir)
}

// LayerEdit is one file change. Base is the file revision it was edited from,
// empty for a new file. Projects lists every project the user was told a shared
// subharness is on in; a save that would reach any other is refused.
type LayerEdit struct {
	Layer      string   `json:"layer"`
	File       string   `json:"file"`
	Content    *string  `json:"content"`
	Base       *string  `json:"base"`
	Executable *bool    `json:"executable"`
	Projects   []string `json:"projects"`
}

// SaveLayerFile stores the layer's next version with one file changed.
func (l Library) SaveLayerFile(dir, seen string, edit LayerEdit) (ProjectLayers, error) {
	if edit.Content == nil || edit.Base == nil || edit.File == "" {
		return ProjectLayers{}, errors.New("file path, content and base revision are required")
	}
	repository, err := l.layerProject(dir, seen)
	if err != nil {
		return ProjectLayers{}, err
	}
	for _, id := range edit.Projects {
		if !ValidRepositoryID(id) {
			return ProjectLayers{}, fmt.Errorf("%q is not a project", id)
		}
	}
	name, isShared := strings.CutPrefix(edit.Layer, sharedLayer)
	switch {
	case edit.Layer == checkoutLayer:
		_, err = l.SaveDocument(dir, edit.File, *edit.Content, *edit.Base, edit.Executable)
		if errors.Is(err, ErrConflict) {
			// The earlier attempt may have been saved without its reply arriving.
			if doc, readErr := l.LayerDocument(dir, checkoutLayer, edit.File); readErr == nil && edit.matches(File{edit.File, doc.Content, doc.Executable}) {
				err = nil
			}
		}
	case isShared:
		var bundle Shared
		var digest string
		if bundle, digest, err = l.currentShared(name); err != nil {
			break
		}
		var changed bool
		if bundle.Files, changed, err = edit.apply(bundle.Files); err != nil || !changed {
			break
		}
		changes := []sharedChange{{bundle, digest}}
		var layers []Layer
		if layers, err = l.sharedLayers(ProjectConfig{}); err != nil {
			break
		}
		// Copies that a project uses together have to stay the same.
		for _, twin := range copiesTogether(layers, edit.Layer, itemOf(edit.File)) {
			var next sharedChange
			if next.bundle, next.base, err = l.currentShared(twin.Name); err != nil {
				return ProjectLayers{}, err
			}
			if next.bundle.Files, _, err = edit.apply(next.bundle.Files); err != nil {
				return ProjectLayers{}, err
			}
			changes = append(changes, next)
		}
		for i := range changes {
			if changes[i].bundle.Version, err = l.nextStoredVersion(changes[i].bundle.Name); err != nil {
				return ProjectLayers{}, err
			}
		}
		reach := Reach{Also: edit.Projects}
		if _, err = l.saveSharedTogether(changes, reach); err != nil && !errors.Is(err, ErrConflict) {
			if x, readErr := l.sharedIndex(); readErr == nil {
				for _, change := range changes {
					if reach.Check(change.bundle.Name, x.projectsUsing(change.bundle.Name)...) != nil {
						err = fmt.Errorf("%s is now on in projects this page did not list; refresh it and save again", change.bundle.Name)
						break
					}
				}
			}
		}
	case edit.Layer == projectLayer:
		var own *Extension
		var digest string
		if own, digest, err = l.SelectedExtension(repository); err != nil {
			break
		}
		if own == nil {
			own = &Extension{Repository: repository}
		}
		var changed bool
		if own.Files, changed, err = edit.apply(own.Files); err != nil || !changed {
			break
		}
		if own.Version, err = l.nextStoredVersion(repository); err == nil {
			_, err = l.SaveExtension(*own, digest)
		}
	default:
		err = fmt.Errorf("files in layer %q are not edited here", edit.Layer)
	}
	if err != nil {
		return ProjectLayers{}, err
	}
	return l.ProjectLayers(dir)
}

func (e LayerEdit) matches(f File) bool {
	return f.Content == *e.Content && (e.Executable == nil || f.Executable == *e.Executable)
}

// apply returns files with the edit made, and false when it was already there.
func (e LayerEdit) apply(files []File) ([]File, bool, error) {
	i := slices.IndexFunc(files, func(f File) bool { return f.Path == e.File })
	if i >= 0 && e.matches(files[i]) {
		return files, false, nil
	}
	next, revision := File{Path: e.File}, ""
	if i >= 0 {
		next, revision = files[i], documentRevision(files[i].Content, files[i].Executable)
	}
	if revision != *e.Base {
		return files, false, fmt.Errorf("%w: %s changed since you opened it", ErrConflict, e.File)
	}
	next.Content = *e.Content
	if e.Executable != nil {
		next.Executable = *e.Executable
	}
	out := slices.Clone(files)
	if i >= 0 {
		out[i] = next
	} else {
		out = append(out, next)
	}
	return out, true, nil
}

func (l Library) nextStoredVersion(name string) (string, error) {
	stored, err := l.StoredVersions(name)
	if err != nil {
		return "", err
	}
	used := []string{}
	for _, v := range stored {
		used = append(used, v.Version)
	}
	return NextVersion(time.Now(), used), nil
}

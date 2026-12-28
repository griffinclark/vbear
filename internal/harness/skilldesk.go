package harness

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const skillsBase = apiBase + "/skills"

// How long vbear skill add waits. A page that reloads comes back within
// skillPageGrace, and Undo stays available for skillUndoWait.
var (
	skillReviewWait = 30 * time.Minute
	skillPageGrace  = 5 * time.Second
	skillUndoWait   = time.Minute
)

// SkillRequest is a file that vbear skill add wants the person to review.
type SkillRequest struct {
	Skill    SkillPackage
	Here     string
	Selected []string
}

// SkillOutcome is what became of a request. Change is empty unless Status is
// added.
type SkillOutcome struct {
	Status string // added, canceled, closed or expired
	Change SkillChange
}

// skillDesk serves the Add a skill page. It holds the files that were reviewed
// in this session, because only those can be saved, and the last changes, because
// only those can be undone.
type skillDesk struct {
	l       Library
	request *SkillRequest
	ended   chan struct{}

	mu       sync.Mutex
	reviewed map[string]SkillPackage
	changes  map[string]SkillChange
	outcome  SkillOutcome
	ending   *time.Timer
	// saving counts changes that are still being written. The review can't end
	// before their result is known, so due remembers that it was about to.
	saving int
	saved  *sync.Cond
	due    bool
}

func newSkillDesk(l Library, request *SkillRequest) *skillDesk {
	d := &skillDesk{l: l, request: request, ended: make(chan struct{}, 1), reviewed: map[string]SkillPackage{}, changes: map[string]SkillChange{}}
	d.outcome.Status = "closed"
	d.saved = sync.NewCond(&d.mu)
	return d
}

// ReviewInEditor opens the editor at a review of request and waits until the
// person decides, closes the page, or doesn't answer.
func (l Library) ReviewInEditor(ctx context.Context, editor fs.FS, port int, request SkillRequest, ready func(string) error) (SkillOutcome, error) {
	ctx, cancel := context.WithTimeout(ctx, skillReviewWait)
	defer cancel()
	desk := newSkillDesk(l, &request)
	failed := make(chan error, 1)
	go func() { failed <- l.serve(ctx, editor, port, desk, ready) }()
	select {
	case <-desk.ended:
		cancel()
		err := <-failed
		return desk.result(), err
	case err := <-failed:
		outcome := desk.result()
		if err == nil && outcome.Status != "added" {
			outcome.Status = "expired"
		}
		return outcome, err
	}
}

// result waits for changes that are still being saved, because they count.
func (d *skillDesk) result() SkillOutcome {
	d.mu.Lock()
	defer d.mu.Unlock()
	for d.saving > 0 {
		d.saved.Wait()
	}
	return d.outcome
}

// endIn ends the review after wait, unless something else happens first.
func (d *skillDesk) endIn(wait time.Duration) {
	d.stay()
	d.ending = time.AfterFunc(wait, func() {
		d.mu.Lock()
		defer d.mu.Unlock()
		if d.saving > 0 {
			d.due = true
			return
		}
		d.end()
	})
}

func (d *skillDesk) end() {
	select {
	case d.ended <- struct{}{}:
	default:
	}
}

// save runs a change and then settles what the review will report. A page that
// went away meanwhile has nobody left who could undo it.
func (d *skillDesk) save(run func() (SkillChange, error), settle func(SkillChange)) (change SkillChange, err error) {
	d.mu.Lock()
	d.saving++
	d.mu.Unlock()
	finished := false
	// Deferred, so that a crash in run can't leave the review waiting.
	defer func() {
		d.mu.Lock()
		defer d.mu.Unlock()
		d.saving--
		d.saved.Broadcast()
		due := d.due
		if finished && err == nil && d.request != nil {
			settle(change)
		}
		if due && d.saving == 0 {
			d.stay()
			d.end()
		}
	}()
	change, err = run()
	finished = true
	return change, err
}

func (d *skillDesk) stay() {
	d.due = false
	if d.ending != nil {
		d.ending.Stop()
	}
}

// remember returns the review of a file and allows it to be saved.
func (d *skillDesk) remember(pkg SkillPackage, here string, selected []string) (SkillReview, error) {
	review, err := d.l.ReviewSkill(pkg, here, selected)
	if err == nil {
		d.mu.Lock()
		defer d.mu.Unlock()
		if len(d.reviewed) >= 20 {
			clear(d.reviewed)
		}
		d.reviewed[pkg.Digest] = pkg
	}
	return review, err
}

// here is the project that the editor was started in, or "".
func (d *skillDesk) here() string {
	if d.request != nil {
		return d.request.Here
	}
	dir, err := os.Getwd()
	if err != nil {
		return ""
	}
	id, _ := d.l.ResolveRepository(dir)
	return id
}

func (d *skillDesk) record(change SkillChange) map[string]any {
	d.mu.Lock()
	defer d.mu.Unlock()
	id := strconv.Itoa(len(d.changes) + 1)
	if len(change.Saved) > 0 {
		d.changes[id] = change
	} else {
		id = ""
	}
	return map[string]any{"change": change, "undo": id, "open": d.whereToLook(change)}
}

// whereToLook names a place that has the skill now, and a checkout in which the
// editor can show it. It returns nil when no checkout uses that place.
func (d *skillDesk) whereToLook(change SkillChange) map[string]string {
	catalog, err := d.l.Catalog()
	if err != nil {
		return nil
	}
	for _, s := range change.Saved {
		if s.Removed {
			continue
		}
		if s.Place == PrimaryTarget {
			return map[string]string{"place": s.Place}
		}
		for _, row := range catalog.Repositories {
			if id, err := d.l.ResolveRepository(row.Path); err == nil && slices.Contains(s.Projects, id) {
				return map[string]string{"place": s.Place, "path": row.Path}
			}
		}
	}
	return nil
}

func (d *skillDesk) api(w http.ResponseWriter, r *http.Request) {
	route := strings.TrimPrefix(r.URL.Path, skillsBase)
	if r.Method == "GET" {
		switch route {
		case "":
			skills, err := d.l.InstalledSkills()
			sendResult(w, http.StatusBadRequest, map[string]any{"skills": skills, "here": d.here()}, err)
		case "/pending":
			if d.request == nil {
				sendJSON(w, 200, nil)
				return
			}
			d.mu.Lock()
			if d.stay(); d.outcome.Status == "added" {
				d.endIn(skillUndoWait)
			}
			d.mu.Unlock()
			review, err := d.remember(d.request.Skill, d.request.Here, d.request.Selected)
			sendResult(w, http.StatusBadRequest, review, err)
		default:
			http.NotFound(w, r)
		}
		return
	}
	if media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); r.Method != "POST" || media != "application/json" {
		sendResult(w, http.StatusUnsupportedMediaType, nil, errors.New("expected application/json"))
		return
	}
	result, err := d.post(route, http.MaxBytesReader(w, r.Body, MaxSkillFileBytes*4/3+16384))
	if errors.Is(err, errNoSkillRoute) {
		http.NotFound(w, r)
		return
	}
	sendResult(w, http.StatusBadRequest, result, err)
}

var errNoSkillRoute = errors.New("no such route")

func (d *skillDesk) post(route string, body io.Reader) (any, error) {
	switch route {
	case "/preview":
		// A new file, a file reviewed before, or a skill that a place has.
		var input struct {
			File     string   `json:"file"`
			Data     []byte   `json:"data"`
			Digest   string   `json:"digest"`
			Name     string   `json:"name"`
			Place    string   `json:"place"`
			Selected []string `json:"selected"`
			// Checkout is the project that is open in the editor.
			Checkout string `json:"checkout"`
		}
		if err := readJSON(body, &input); err != nil {
			var large *http.MaxBytesError
			if errors.As(err, &large) {
				return nil, errors.New("This file is larger than 2 MB." + nothingAdded)
			}
			return nil, err
		}
		var pkg SkillPackage
		var err error
		switch {
		case input.Digest != "":
			pkg, err = d.known(input.Digest)
		case input.Place != "":
			pkg, err = d.l.InstalledSkill(input.Name, input.Place)
		default:
			pkg, err = ReadSkillFile(input.File, input.Data)
		}
		if err != nil {
			return nil, err
		}
		here := d.here()
		if input.Checkout != "" {
			if id, err := d.l.ResolveRepository(input.Checkout); err == nil {
				here = id
			}
		}
		return d.remember(pkg, here, input.Selected)
	case "/add":
		var input struct {
			Digest  string        `json:"digest"`
			Targets []SkillTarget `json:"targets"`
			Remove  []SkillTarget `json:"remove"`
			Replace bool          `json:"replace"`
		}
		if err := readJSON(body, &input); err != nil {
			return nil, err
		}
		pkg, err := d.known(input.Digest)
		if err != nil {
			return nil, err
		}
		if len(input.Targets)+len(input.Remove) == 0 {
			return nil, errors.New("choose at least one place")
		}
		change, err := d.save(func() (SkillChange, error) {
			return d.l.MoveSkill(pkg, input.Targets, input.Remove, input.Replace)
		}, func(change SkillChange) {
			if pkg.Digest == d.request.Skill.Digest {
				d.outcome = SkillOutcome{"added", change}
				d.endIn(skillUndoWait)
			}
		})
		if err != nil {
			return nil, err
		}
		return d.record(change), nil
	case "/remove":
		var input struct {
			Name    string        `json:"name"`
			Targets []SkillTarget `json:"targets"`
		}
		if err := readJSON(body, &input); err != nil {
			return nil, err
		}
		if len(input.Targets) == 0 {
			return nil, errors.New("choose at least one place")
		}
		change, err := d.save(func() (SkillChange, error) {
			return d.l.MoveSkill(SkillPackage{Name: input.Name}, nil, input.Targets, false)
		}, func(SkillChange) {})
		if err != nil {
			return nil, err
		}
		return d.record(change), nil
	case "/undo":
		var input struct {
			ID string `json:"id"`
		}
		if err := readJSON(body, &input); err != nil {
			return nil, err
		}
		d.mu.Lock()
		change, ok := d.changes[input.ID]
		d.mu.Unlock()
		if !ok {
			return nil, errors.New("this change can't be undone here anymore")
		}
		undone, err := d.save(func() (SkillChange, error) { return d.l.UndoSkill(change) }, func(SkillChange) {
			d.stay()
			d.outcome = SkillOutcome{Status: "closed"}
		})
		if err != nil {
			return nil, err
		}
		return map[string]any{"change": undone}, nil
	case "/close":
		var input struct {
			// Reason is done or cancel for a button, and leave for a page that
			// goes away, which can also be a reload.
			Reason string `json:"reason"`
		}
		if err := readJSON(body, &input); err != nil {
			return nil, err
		}
		if d.request != nil {
			d.mu.Lock()
			defer d.mu.Unlock()
			switch input.Reason {
			case "leave":
				d.endIn(skillPageGrace)
			case "cancel":
				if d.outcome.Status != "added" {
					d.outcome.Status = "canceled"
				}
				d.endIn(0)
			default:
				d.endIn(0)
			}
		}
		return map[string]bool{"ok": true}, nil
	}
	return nil, errNoSkillRoute
}

func (d *skillDesk) known(digest string) (SkillPackage, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	pkg, ok := d.reviewed[digest]
	if !ok {
		return pkg, errors.New("vbear doesn't have this file anymore; choose it again")
	}
	return pkg, nil
}

package harness

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const apiBase = "/api/v1/harness-library"

func readJSON(in io.Reader, target any) error {
	decoder := json.NewDecoder(in)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return errors.New("expected one JSON value")
	}
	return nil
}

func sendJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (l Library) api(w http.ResponseWriter, r *http.Request) {
	if part, ok := strings.CutPrefix(r.URL.Path, apiBase+"/setup"); ok {
		l.setupAPI(w, r, part)
		return
	}
	var result any
	var err error
	status := http.StatusBadRequest
	route := strings.TrimPrefix(r.URL.Path, apiBase)
	switch {
	case r.Method == "GET" && route == "/runtime":
		result = map[string]bool{"local": true, "layers": true, "skills": true}
	case r.Method == "GET" && route == "":
		result, err = l.Catalog()
	case r.Method == "GET" && route == "/history":
		var versions []VersionChanges
		versions, err = l.History()
		result = map[string]any{"versions": versions}
	case r.Method == "GET" && strings.HasPrefix(route, "/releases/"):
		result, err = l.Read(strings.TrimPrefix(route, "/releases/"))
	case r.Method == "POST":
		media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if media != "application/json" {
			status = http.StatusUnsupportedMediaType
			err = errors.New("expected application/json")
			break
		}
		switch {
		case route == "/primary":
			var input struct {
				Base   *string `json:"base"`
				Digest string  `json:"digest"`
			}
			if err = readJSON(http.MaxBytesReader(w, r.Body, 4096), &input); err != nil {
				break
			}
			if input.Base == nil {
				err = errors.New("primary base is required")
				break
			}
			err = l.SelectPrimary(*input.Base, input.Digest)
			result = map[string]string{"primary": input.Digest, "digest": input.Digest}
		case route == "/repositories/view" || route == "/repositories/register":
			var input struct {
				Path string `json:"path"`
			}
			if err = readJSON(http.MaxBytesReader(w, r.Body, 16384), &input); err != nil {
				break
			}
			if route == "/repositories/register" {
				result, err = l.Register(input.Path)
			} else if err = l.projectPresent(input.Path); err == nil {
				result, err = l.editorView(input.Path)
			}
		case route == "/repositories/remove" || route == "/repositories/move":
			var input struct {
				Path string `json:"path"`
				To   string `json:"to"`
			}
			if err = readJSON(http.MaxBytesReader(w, r.Body, 16384), &input); err != nil {
				break
			}
			if route == "/repositories/move" {
				result, err = l.MoveMissing(input.Path, input.To)
				break
			}
			err = l.RemoveMissing(input.Path)
			result = map[string]bool{"ok": err == nil}
		case route == "/repositories/layers" || strings.HasPrefix(route, "/repositories/layers/"):
			var input struct {
				Path       string   `json:"path"`
				Repository string   `json:"repository"`
				On         []string `json:"on"`
				Off        []string `json:"off"`
				LayerEdit
			}
			if err = readJSON(http.MaxBytesReader(w, r.Body, MaxJSONBytes), &input); err != nil {
				break
			}
			switch strings.TrimPrefix(route, "/repositories/layers") {
			case "":
				if err = l.projectPresent(input.Path); err == nil {
					result, err = l.ProjectLayers(input.Path)
				}
			case "/document":
				result, err = l.LayerDocument(input.Path, input.Layer, input.File)
			case "/switch":
				result, err = l.SwitchLayers(input.Path, input.Repository, input.On, input.Off)
			case "/save":
				result, err = l.SaveLayerFile(input.Path, input.Repository, input.LayerEdit)
			default:
				http.NotFound(w, r)
				return
			}
		case route == "/repositories/document" || route == "/repositories/save-document":
			var input struct {
				Path       string  `json:"path"`
				File       string  `json:"file"`
				Content    *string `json:"content"`
				Base       *string `json:"base"`
				Executable *bool   `json:"executable"`
			}
			if err = readJSON(http.MaxBytesReader(w, r.Body, MaxJSONBytes), &input); err != nil {
				break
			}
			if input.Path == "" || input.File == "" {
				err = errors.New("repository and file path are required")
				break
			}
			if route == "/repositories/document" {
				result, err = l.ReadDocument(input.Path, input.File)
				break
			}
			if input.Base == nil || input.Content == nil {
				err = errors.New("file content and base revision are required")
				break
			}
			result, err = l.SaveDocument(input.Path, input.File, *input.Content, *input.Base, input.Executable)
		case route == "/repositories/skill":
			var input struct {
				Path    string  `json:"path"`
				Name    string  `json:"name"`
				Content string  `json:"content"`
				Base    *string `json:"base"`
			}
			if err = readJSON(http.MaxBytesReader(w, r.Body, MaxJSONBytes), &input); err != nil {
				break
			}
			if input.Base == nil {
				err = errors.New("skill base is required")
				break
			}
			result, err = l.SaveSkill(input.Path, input.Name, input.Content, *input.Base)
		case route == "/releases":
			var input struct {
				Base    *string `json:"base"`
				Release Release `json:"release"`
			}
			bounded := &io.LimitedReader{R: r.Body, N: MaxJSONBytes + 1}
			err = readJSON(bounded, &input)
			consumed := MaxJSONBytes + 1 - bounded.N
			if consumed > MaxJSONBytes {
				status = http.StatusRequestEntityTooLarge
				err = errors.New("harness publication exceeds the transfer limit")
				break
			}
			if err != nil {
				break
			}
			if input.Base == nil {
				err = errors.New("release base is required")
				break
			}
			var digest string
			digest, err = l.Publish(*input.Base, input.Release)
			result = map[string]string{"digest": digest}
		case strings.HasPrefix(route, "/repositories/"):
			var input struct {
				Path   string `json:"path"`
				Digest string `json:"digest"`
			}
			if err = readJSON(http.MaxBytesReader(w, r.Body, MaxBytes*3), &input); err != nil {
				break
			}
			if strings.TrimSpace(input.Path) == "" || !digestPattern.MatchString(input.Digest) {
				err = errors.New("repository and release digest are required")
				break
			}
			err = l.RepositoryAction(strings.TrimPrefix(route, "/repositories/"), input.Path, input.Digest)
			result = map[string]bool{"ok": err == nil}
		default:
			http.NotFound(w, r)
			return
		}
	default:
		http.NotFound(w, r)
		return
	}
	sendResult(w, status, result, err)
}

func sendResult(w http.ResponseWriter, status int, result any, err error) {
	if err != nil {
		if errors.Is(err, ErrConflict) {
			status = http.StatusConflict
		}
		if errors.Is(err, os.ErrNotExist) {
			status = http.StatusNotFound
		}
		if errors.Is(err, ErrAgentRefresh) {
			status = http.StatusBadGateway
		}
		body := map[string]any{"detail": err.Error()}
		if errors.As(err, new(missingProject)) {
			body["gone"] = true
		}
		sendJSON(w, status, body)
		return
	}
	sendJSON(w, 200, result)
}

// Serve runs the editor until ctx ends.
func (l Library) Serve(ctx context.Context, editor fs.FS, port int, ready func(string) error) error {
	return l.serve(ctx, editor, port, newSkillDesk(l, nil), ready)
}

func (l Library) serve(ctx context.Context, editor fs.FS, port int, desk *skillDesk, ready func(string) error) error {
	listener, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return err
	}
	defer listener.Close()
	host := listener.Addr().String()
	token := make([]byte, 32)
	if _, err = rand.Read(token); err != nil {
		return err
	}
	session := hex.EncodeToString(token)
	cookieName := "vbear_harness_" + strings.Split(host, ":")[1]
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		if r.Host != host || (r.Header.Get("Origin") != "" && r.Header.Get("Origin") != "http://"+host) {
			http.Error(w, "Invalid local origin", http.StatusForbidden)
			return
		}
		if r.Method == "GET" && r.URL.Path == "/open" && subtle.ConstantTimeCompare([]byte(r.URL.Query().Get("session")), []byte(session)) == 1 {
			http.SetCookie(w, &http.Cookie{Name: cookieName, Value: session, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		cookie, err := r.Cookie(cookieName)
		if err != nil || subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(session)) != 1 {
			http.Error(w, "Open the harness editor with vbear harness ui.", http.StatusUnauthorized)
			return
		}
		if r.URL.Path == skillsBase || strings.HasPrefix(r.URL.Path, skillsBase+"/") {
			desk.api(w, r)
			return
		}
		if r.URL.Path == apiBase || strings.HasPrefix(r.URL.Path, apiBase+"/") {
			l.api(w, r)
			return
		}
		if r.Method != "GET" && r.Method != "HEAD" {
			http.Error(w, "Method not allowed", 405)
			return
		}
		file := strings.TrimPrefix(r.URL.Path, "/")
		if file == "" {
			file = "index.html"
		}
		if !fs.ValidPath(file) || strings.Contains(file, "\\") {
			http.NotFound(w, r)
			return
		}
		f, err := editor.Open(file)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil || !info.Mode().IsRegular() {
			http.NotFound(w, r)
			return
		}
		content, ok := f.(io.ReadSeeker)
		if !ok {
			http.NotFound(w, r)
			return
		}
		http.ServeContent(w, r, file, info.ModTime(), content)
	})
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 35 * time.Second, WriteTimeout: 90 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16384}
	if err = ready("http://" + host + "/open?session=" + url.QueryEscape(session)); err != nil {
		return err
	}
	done, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		select {
		case <-ctx.Done():
			// Let the page get the answer that ended a review.
			wait, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			if server.Shutdown(wait) != nil {
				_ = server.Close()
			}
		case <-done:
		}
	}()
	err = server.Serve(listener)
	close(done)
	<-stopped
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

// terms holds the open terminals. What the phone prints is streamed as the
// reply to "open"; typing and resizing arrive as separate requests.
type terms struct {
	mu sync.Mutex
	m  map[string]*term
}

type term struct {
	s  *ssh.Session
	mu sync.Mutex // keeps typed keys in order
	in io.Writer
}

func (t *terms) get(id string) *term {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.m[id]
}

type termReq struct {
	ID   string `json:"id"`
	Root bool   `json:"root"`
	Path string `json:"path"` // the folder to start in, or ""
	Cols int    `json:"cols"`
	Rows int    `json:"rows"`
	Data string `json:"data"`
}

func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func size(n, def int) int {
	if n < 2 || n > 1000 {
		return def
	}
	return n
}

func (a *app) termRoutes(mux *http.ServeMux) {
	post := func(path string, h func(http.ResponseWriter, *http.Request, termReq)) {
		mux.HandleFunc("POST /api/term/"+path, func(w http.ResponseWriter, r *http.Request) {
			if !a.ok(r.Header.Get("X-Token")) {
				http.Error(w, "bad token", http.StatusForbidden)
				return
			}
			var v termReq
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20)).Decode(&v); err != nil {
				reply(w, nil, err)
				return
			}
			h(w, r, v)
		})
	}
	post("open", a.openTerm)
	post("type", func(w http.ResponseWriter, _ *http.Request, v termReq) {
		t := a.terms.get(v.ID)
		if t == nil {
			reply(w, nil, errors.New("This terminal has closed."))
			return
		}
		t.mu.Lock()
		_, err := io.WriteString(t.in, v.Data)
		t.mu.Unlock()
		reply(w, map[string]bool{"ok": true}, err)
	})
	post("size", func(w http.ResponseWriter, _ *http.Request, v termReq) {
		if t := a.terms.get(v.ID); t != nil {
			t.s.WindowChange(size(v.Rows, 24), size(v.Cols, 80))
		}
		reply(w, map[string]bool{"ok": true}, nil)
	})
}

func (a *app) openTerm(w http.ResponseWriter, r *http.Request, v termReq) {
	cl, pass, err := a.client()
	if err != nil {
		reply(w, nil, err)
		return
	}
	s, err := cl.NewSession()
	if err != nil {
		reply(w, nil, errors.New("The connection to the phone was lost. Press Connect again."))
		return
	}
	defer s.Close()
	in, err := s.StdinPipe()
	if err == nil {
		err = s.RequestPty("xterm-256color", size(v.Rows, 24), size(v.Cols, 80), ssh.TerminalModes{})
	}
	out, e := s.StdoutPipe()
	if err == nil {
		err = e
	}
	cmd := "exec bash -l"
	if v.Root {
		// Its own home, or root would leave files in the user's that lock them out.
		cmd = "exec devel-su env HOME=/root bash -l"
	}
	if v.Path != "" { // bash says why if the folder cannot be opened, and starts at home
		cmd = "cd " + shQuote(v.Path) + "; " + cmd
	}
	if err == nil {
		err = s.Start(cmd)
	}
	if err != nil {
		reply(w, nil, err)
		return
	}
	b := make([]byte, 8)
	rand.Read(b)
	id := hex.EncodeToString(b)
	t := &term{s: s, in: in}
	a.terms.mu.Lock()
	if a.terms.m == nil {
		a.terms.m = map[string]*term{}
	}
	a.terms.m[id] = t
	a.terms.mu.Unlock()
	defer func() {
		a.terms.mu.Lock()
		delete(a.terms.m, id)
		a.terms.mu.Unlock()
	}()
	go func() { <-r.Context().Done(); s.Close() }() // the page closed it

	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-Term", id)
	w.WriteHeader(http.StatusOK)
	w.(http.Flusher).Flush()
	buf := make([]byte, 32<<10)
	ask := v.Root // answer devel-su's first question with the password we have
	var seen []byte
	opened := time.Now()
	for {
		n, err := out.Read(buf)
		if n > 0 {
			if ask {
				seen = append(seen, buf[:n]...)
				if p := bytes.ToLower(bytes.TrimSpace(seen)); bytes.Contains(p, []byte("password")) && bytes.HasSuffix(p, []byte(":")) {
					ask = false
					t.mu.Lock()
					io.WriteString(in, pass+"\n")
					t.mu.Unlock()
				} else if len(seen) > 512 || time.Since(opened) > 10*time.Second {
					ask = false // never answer something that only looks like the question
				}
			}
			if _, werr := w.Write(buf[:n]); werr != nil {
				return
			}
			w.(http.Flusher).Flush()
		}
		if err != nil {
			return
		}
	}
}

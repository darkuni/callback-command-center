package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/darkuni/callback-command-center/files"
	"golang.org/x/crypto/ssh"
)

const (
	listLimit = 45 * time.Second
	textMax   = 2 << 20
	picMax    = 60 << 20
)

// fileState is the Files tab's own connection and its one running job.
type fileState struct {
	mu  sync.Mutex
	cl  *ssh.Client
	job *files.Job
}

func (s *fileState) drop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cl != nil {
		s.cl.Close()
		s.cl = nil
	}
}

func (s *fileState) current() *files.Job {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.job
}

func (s *fileState) wait() {
	if j := s.current(); j != nil {
		<-j.Done
	}
}

func (s *fileState) stop() {
	if j := s.current(); j != nil {
		j.Cancel()
		select {
		case <-j.Done:
		case <-time.After(3 * time.Second):
		}
	}
}

// client returns the Files tab's connection, opening it when there is none.
func (a *app) client() (*ssh.Client, string, error) {
	a.mu.Lock()
	c := a.creds
	a.mu.Unlock()
	if c == nil {
		return nil, "", errors.New("Connect to the phone first.")
	}
	a.files.mu.Lock()
	defer a.files.mu.Unlock()
	if a.files.cl == nil {
		cl, err := connect(*c, 0)
		if err != nil {
			return nil, "", err
		}
		a.files.cl = cl
		go a.watch(cl)
	}
	return a.files.cl, c.Password, nil
}

// watch closes the connection once the phone stops answering, for example
// because the cable was pulled. Without it a copy would hang for minutes.
func (a *app) watch(cl *ssh.Client) {
	gone := make(chan struct{})
	go func() { cl.Wait(); close(gone) }()
	for alive := true; alive; {
		select {
		case <-gone:
			alive = false
			continue
		case <-time.After(5 * time.Second):
		}
		ok := make(chan error, 1)
		go func() { _, _, err := cl.SendRequest("keepalive@openssh.com", true, nil); ok <- err }()
		select {
		case err := <-ok:
			alive = err == nil
		case <-time.After(20 * time.Second):
			alive = false
		}
	}
	cl.Close()
	a.files.mu.Lock()
	if a.files.cl == cl {
		a.files.cl = nil
	}
	a.files.mu.Unlock()
}

// loc is a folder on one of the two sides.
type loc struct {
	Side string `json:"side"`
	Root bool   `json:"root"`
	Path string `json:"path"`
}

func (a *app) side(l loc) (files.FS, error) {
	if l.Side == "pc" {
		return files.Local{}, nil
	}
	cl, pass, err := a.client()
	if err != nil {
		return nil, err
	}
	return &files.Phone{Start: files.SSHStart(cl), Pass: pass, Root: l.Root}, nil
}

func (a *app) open(l loc) (files.FS, string, error) {
	f, err := a.side(l)
	if err != nil {
		return nil, "", err
	}
	d, err := f.Clean(l.Path)
	return f, d, err
}

// resolver finds the real file behind a link.
type resolver interface {
	Resolve(ctx context.Context, dir, name string) (string, string, error)
}

func stamp(ctx context.Context, f files.FS, dir, name string) (string, error) {
	es, err := f.Walk(ctx, dir, name)
	if err != nil || len(es) == 0 {
		return "", errors.New("The file is not there any more.")
	}
	return fmt.Sprintf("%d-%d", es[0].Size, es[0].Time), nil
}

func (a *app) fileRoutes(mux *http.ServeMux) {
	raw := func(path string, h func(http.ResponseWriter, *http.Request)) {
		mux.HandleFunc("POST /api/files/"+path, func(w http.ResponseWriter, r *http.Request) {
			if !a.ok(r.Header.Get("X-Token")) {
				http.Error(w, "bad token", http.StatusForbidden)
				return
			}
			h(w, r)
		})
	}
	type req struct {
		loc
		Name     string   `json:"name"`
		To       string   `json:"to"`
		Op       string   `json:"op"`
		Names    []string `json:"names"`
		From     loc      `json:"from"`
		Dest     loc      `json:"dest"`
		Conflict string   `json:"conflict"`
		Text     string   `json:"text"`
		Stamp    string   `json:"stamp"`
		CRLF     bool     `json:"crlf"`
		BOM      bool     `json:"bom"`
	}
	post := func(path string, h func(context.Context, req) (any, error)) {
		raw(path, func(w http.ResponseWriter, r *http.Request) {
			var v req
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<20)).Decode(&v); err != nil {
				reply(w, nil, err)
				return
			}
			ctx, cancel := context.WithTimeout(r.Context(), listLimit)
			defer cancel()
			x, err := h(ctx, v)
			if errors.Is(err, context.DeadlineExceeded) {
				err = errors.New("The phone took too long to answer.")
			}
			reply(w, x, err)
		})
	}
	ok := map[string]bool{"ok": true}

	post("places", func(ctx context.Context, v req) (any, error) {
		f, err := a.side(v.loc)
		if err != nil {
			return nil, err
		}
		return f.Places(ctx)
	})
	post("root", func(ctx context.Context, v req) (any, error) {
		f, err := a.side(loc{Side: "phone", Root: true})
		if err != nil {
			return nil, err
		}
		return ok, f.(*files.Phone).TestRoot(ctx)
	})
	post("list", func(ctx context.Context, v req) (any, error) {
		f, d, err := a.open(v.loc)
		if err != nil {
			return nil, err
		}
		es, err := f.List(ctx, d)
		if es == nil {
			es = []files.Entry{}
		}
		return map[string]any{"path": d, "parent": f.Parent(d), "entries": es}, err
	})
	post("mkdir", func(ctx context.Context, v req) (any, error) {
		f, d, err := a.open(v.loc)
		if err != nil {
			return nil, err
		}
		if err := files.CheckName(f, v.Name); err != nil {
			return nil, err
		}
		return ok, f.Mkdir(ctx, d, v.Name)
	})
	post("rename", func(ctx context.Context, v req) (any, error) {
		f, d, err := a.open(v.loc)
		if err != nil {
			return nil, err
		}
		for _, n := range []string{v.Name, v.To} {
			if err := files.CheckName(f, n); err != nil {
				return nil, err
			}
		}
		return ok, f.Rename(ctx, d, v.Name, d, v.To)
	})
	post("read", func(ctx context.Context, v req) (any, error) {
		f, d, err := a.open(v.loc)
		if err != nil {
			return nil, err
		}
		if err := files.CheckName(f, v.Name); err != nil {
			return nil, err
		}
		if d, v.Name, err = f.(resolver).Resolve(ctx, d, v.Name); err != nil {
			return nil, err
		}
		st, err := stamp(ctx, f, d, v.Name)
		if err != nil {
			return nil, err
		}
		b, err := files.Read(ctx, f, d, v.Name, textMax)
		if err != nil {
			return nil, err
		}
		s := string(b)
		if strings.Contains(s, "\x00") || !utf8.ValidString(s) {
			return nil, errors.New("This is not a text file, so it cannot be shown here.")
		}
		s, bom := strings.CutPrefix(s, "\ufeff")
		// The page's text box turns every line ending into a plain one, so
		// remember which kind the file has. A mix cannot be put back.
		n, crlf := strings.Count(s, "\n"), strings.Count(s, "\r\n")
		mixed := crlf != 0 && crlf != n || strings.Count(s, "\r") != crlf
		return map[string]any{"text": s, "stamp": st, "crlf": crlf > 0, "bom": bom, "mixed": mixed}, nil
	})
	post("write", func(ctx context.Context, v req) (any, error) {
		f, d, err := a.open(v.loc)
		if err != nil {
			return nil, err
		}
		if err := files.CheckName(f, v.Name); err != nil {
			return nil, err
		}
		if d, v.Name, err = f.(resolver).Resolve(ctx, d, v.Name); err != nil {
			return nil, err
		}
		if st, err := stamp(ctx, f, d, v.Name); err != nil {
			return nil, err
		} else if st != v.Stamp {
			return nil, errors.New("The file was changed by something else since you opened it, so it was not saved. Copy your text, then open the file again.")
		}
		s := v.Text
		if v.CRLF {
			s = strings.ReplaceAll(s, "\n", "\r\n")
		}
		if v.BOM {
			s = "\ufeff" + s
		}
		if err := f.Put(ctx, d, v.Name, strings.NewReader(s), int64(len(s)), 0); err != nil {
			return nil, err
		}
		st, err := stamp(ctx, f, d, v.Name)
		return map[string]string{"stamp": st}, err
	})
	raw("picture", func(w http.ResponseWriter, r *http.Request) {
		var v req
		err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&v)
		if err == nil {
			var f files.FS
			var d string
			if f, d, err = a.open(v.loc); err == nil {
				var b []byte
				if b, err = files.Read(r.Context(), f, d, v.Name, picMax); err == nil {
					w.Header().Set("Content-Type", "application/octet-stream")
					w.Write(b)
					return
				}
			}
		}
		reply(w, nil, err)
	})

	// start answers with the names that are already there, and starts nothing,
	// unless there are none or the person has said what to do about them.
	post("start", func(ctx context.Context, v req) (any, error) {
		rq := files.Request{Op: v.Op, Names: v.Names, Conflict: v.Conflict}
		var err error
		if rq.From, rq.FromDir, err = a.open(v.From); err != nil {
			return nil, err
		}
		if v.Op != "delete" {
			if rq.To, rq.ToDir, err = a.open(v.Dest); err != nil {
				return nil, err
			}
		}
		c, err := files.Conflicts(ctx, &rq)
		if err != nil {
			return nil, err
		}
		if len(c) > 0 && v.Conflict != "overwrite" && v.Conflict != "skip" && v.Conflict != "both" {
			return map[string]any{"conflicts": c}, nil
		}
		var after func()
		if v.From.Side == "pc" && a.staged(rq.FromDir) {
			after = func() { os.RemoveAll(rq.FromDir) }
		}
		a.files.mu.Lock()
		defer a.files.mu.Unlock()
		if a.files.job != nil && a.files.job.Progress().Running {
			return nil, errors.New("Wait for the job in progress to finish.")
		}
		a.files.job = files.Start(rq, after)
		return ok, nil
	})
	post("job", func(context.Context, req) (any, error) {
		if j := a.files.current(); j != nil {
			return j.Progress(), nil
		}
		return files.Progress{}, nil
	})
	post("cancel", func(context.Context, req) (any, error) {
		if j := a.files.current(); j != nil {
			j.Cancel()
		}
		return ok, nil
	})
	post("unstage", func(_ context.Context, v req) (any, error) {
		if a.staged(v.Path) {
			os.RemoveAll(v.Path)
		}
		return ok, nil
	})
	// drop receives files dragged in from the desktop. A browser does not say
	// where they came from, so they are kept in a scratch folder and then
	// copied like any others.
	raw("drop", func(w http.ResponseWriter, r *http.Request) {
		dir, err := os.MkdirTemp(a.workdir, "drop-")
		if err == nil {
			err = receive(r, dir)
		}
		if err != nil {
			os.RemoveAll(dir)
			reply(w, nil, fmt.Errorf("The dropped files could not be read. (%w)", err))
			return
		}
		reply(w, map[string]string{"path": dir}, nil)
	})
}

func (a *app) staged(d string) bool {
	return filepath.Dir(d) == filepath.Clean(a.workdir) && strings.HasPrefix(filepath.Base(d), "drop-")
}

// receive saves a multipart upload. Each part's form name is JSON with the
// path inside the drop, because the file name loses its folders on the way.
func receive(r *http.Request, dir string) error {
	mr, err := r.MultipartReader()
	if err != nil {
		return err
	}
	for {
		p, err := mr.NextPart()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		var v struct {
			Path string
			Dir  bool
			Time int64
		}
		n, err := url.PathUnescape(p.FormName())
		if err == nil {
			err = json.Unmarshal([]byte(n), &v)
		}
		if err != nil {
			return err
		}
		rel := filepath.FromSlash(v.Path)
		if !filepath.IsLocal(rel) || rel == "." {
			return fmt.Errorf("%q is not a usable name", v.Path)
		}
		to := filepath.Join(dir, rel)
		if v.Dir {
			if err := os.MkdirAll(to, 0o700); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
			return err
		}
		f, err := os.Create(to)
		if err != nil {
			return err
		}
		_, err = io.Copy(f, p)
		if e := f.Close(); err == nil {
			err = e
		}
		if err != nil {
			return err
		}
		if v.Time > 0 {
			t := time.UnixMilli(v.Time)
			os.Chtimes(to, t, t)
		}
	}
}

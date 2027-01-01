// Callback Command Center: one app for the Commodore Callback 8020. It designs
// the front screen, sets the notification LEDs, routes sound to USB
// headphones (all without root), installs and removes apps, manages files, and opens a terminal.
package main

import (
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"html"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/darkuni/callback-command-center/apps"
	"golang.org/x/crypto/ssh"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

//go:embed web
var web embed.FS

type app struct {
	mu    sync.Mutex
	creds *Creds
	host  string
	token string

	emu     sync.Mutex
	streams int
	idle    *time.Timer
	subs    map[chan string]bool

	pmu     sync.Mutex // the Apps tab's connection and job
	phone   *apps.Phone
	busy    bool
	workdir string

	files fileState
	upd   updater
	terms terms
}

// say sends a line to the Apps tab's log on every open page.
func (a *app) say(line string) {
	a.emu.Lock()
	defer a.emu.Unlock()
	for ch := range a.subs {
		select {
		case ch <- line:
		default:
		}
	}
}

// apps returns the Apps tab's connection, opening it again if it dropped.
// It claims the single job slot; the caller must call a.done.
func (a *app) appPhone() (*apps.Phone, error) {
	a.mu.Lock()
	c := a.creds
	a.mu.Unlock()
	if c == nil {
		return nil, errors.New("Connect to the phone first.")
	}
	a.pmu.Lock()
	defer a.pmu.Unlock()
	if a.busy {
		return nil, errors.New("Wait for the job in progress to finish.")
	}
	if a.phone != nil && !a.phone.Alive() {
		a.phone.Close()
		a.phone = nil
	}
	if a.phone == nil {
		addr := addrOf(c.Host)
		hk := func(_ string, _ net.Addr, k ssh.PublicKey) error {
			return checkHost(addr, ssh.FingerprintSHA256(k), c.Accept)
		}
		p, err := apps.Connect(addr, c.User, c.Password, hk, a.say)
		if err != nil {
			return nil, err
		}
		a.phone = p
	}
	a.busy = true
	return a.phone, nil
}

func (a *app) done(ok, fail int, what string) {
	a.say(fmt.Sprintf("Finished. %d %s, %d failed.", ok, what, fail))
	a.pmu.Lock()
	a.busy = false
	a.pmu.Unlock()
	a.say("@@DONE@@")
}

// backupDir is where apps are backed up before they are removed: next to the
// program, or in Documents for a Mac app, which cannot write inside itself.
func backupDir() string {
	exe, err := os.Executable()
	if err == nil && runtime.GOOS != "darwin" {
		return filepath.Join(filepath.Dir(exe), "CallbackCommandCenter-backups")
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, "Documents", "CallbackCommandCenter-backups")
}

func reply(w http.ResponseWriter, v any, err error) {
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		v = map[string]string{"error": err.Error()}
	}
	json.NewEncoder(w).Encode(v)
}

func (a *app) appRoutes(mux *http.ServeMux) {
	guard := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if !a.ok(r.Header.Get("X-Token")) {
				http.Error(w, "bad token", http.StatusForbidden)
				return
			}
			h(w, r)
		}
	}
	mux.HandleFunc("POST /api/apps", guard(func(w http.ResponseWriter, r *http.Request) {
		var v struct{ Source string }
		json.NewDecoder(r.Body).Decode(&v)
		if v.Source != "sailfish" {
			v.Source = "android"
		}
		p, err := a.appPhone()
		if err != nil {
			reply(w, nil, err)
			return
		}
		a.say("Getting the installed " + v.Source + " apps...")
		list, err := p.ListApps(v.Source)
		a.pmu.Lock()
		a.busy = false
		a.pmu.Unlock()
		if err == nil {
			a.say(fmt.Sprintf("Found %d %s app(s).", len(list), v.Source))
		}
		reply(w, map[string]any{"apps": list}, err)
	}))
	mux.HandleFunc("POST /api/install", guard(func(w http.ResponseWriter, r *http.Request) {
		mr, err := r.MultipartReader()
		if err != nil {
			reply(w, nil, err)
			return
		}
		dir := filepath.Join(a.workdir, "batch-"+strconv.FormatInt(time.Now().UnixNano(), 36))
		os.MkdirAll(dir, 0o700)
		var files []apps.File
		for {
			part, err := mr.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				os.RemoveAll(dir)
				reply(w, nil, err)
				return
			}
			name := filepath.Base(part.FileName())
			if part.FormName() != "files" || name == "" || name == "." || name == string(filepath.Separator) {
				part.Close()
				continue
			}
			dst := filepath.Join(dir, name)
			f, err := os.Create(dst)
			if err != nil {
				os.RemoveAll(dir)
				reply(w, nil, err)
				return
			}
			n, err := io.Copy(f, part)
			f.Close()
			if err != nil {
				os.RemoveAll(dir)
				reply(w, nil, fmt.Errorf("receiving %s: %w", name, err))
				return
			}
			files = append(files, apps.File{Name: name, Path: dst, Size: n})
		}
		if len(files) == 0 {
			os.RemoveAll(dir)
			reply(w, nil, errors.New("No files arrived."))
			return
		}
		p, err := a.appPhone()
		if err != nil {
			os.RemoveAll(dir)
			reply(w, nil, err)
			return
		}
		reply(w, map[string]bool{"ok": true}, nil)
		go func() {
			defer os.RemoveAll(dir)
			ok, fail := p.InstallFiles(files, dir)
			a.done(ok, fail, "installed")
		}()
	}))
	mux.HandleFunc("POST /api/uninstall", guard(func(w http.ResponseWriter, r *http.Request) {
		var v struct {
			Apps   []apps.App `json:"apps"`
			Backup bool       `json:"backup"`
		}
		if err := json.NewDecoder(r.Body).Decode(&v); err != nil || len(v.Apps) == 0 {
			reply(w, nil, errors.New("Nothing is selected."))
			return
		}
		p, err := a.appPhone()
		if err != nil {
			reply(w, nil, err)
			return
		}
		reply(w, map[string]bool{"ok": true}, nil)
		go func() {
			dir := ""
			if v.Backup {
				dir = filepath.Join(backupDir(), time.Now().Format("20060102-150405"))
				a.say("Backups go in " + dir)
			}
			ok, fail := p.UninstallBatch(v.Apps, v.Backup, dir)
			a.done(ok, fail, "removed")
		}()
	}))
}

func (a *app) handler() http.Handler {
	mux := http.NewServeMux()
	file := func(path, name, ctype string) {
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
			b, _ := web.ReadFile("web/" + name)
			w.Header().Set("Content-Type", ctype)
			w.Header().Set("Cache-Control", "no-store")
			w.Write(b)
		})
	}
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		b, _ := web.ReadFile("web/index.html")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Write([]byte(strings.ReplaceAll(string(b), "{{VERSION}}", html.EscapeString(version))))
	})
	file("/font.otf", "font.otf", "font/otf")
	file("/files.js", "files.js", "text/javascript; charset=utf-8")
	file("/files.css", "files.css", "text/css; charset=utf-8")
	file("/term.js", "term.js", "text/javascript; charset=utf-8")
	file("/unlock.js", "unlock.js", "text/javascript; charset=utf-8")
	file("/xterm/xterm.js", "xterm/xterm.js", "text/javascript; charset=utf-8")
	file("/xterm/addon-fit.js", "xterm/addon-fit.js", "text/javascript; charset=utf-8")
	file("/xterm/xterm.css", "xterm/xterm.css", "text/css; charset=utf-8")
	mux.HandleFunc("GET /alive", a.alive)
	a.updateRoutes(mux)
	mux.HandleFunc("POST /api/connect", a.api(func(r *http.Request) (any, error) {
		var c Creds
		if err := json.NewDecoder(r.Body).Decode(&c); err != nil {
			return nil, err
		}
		if err := fillPassword(&c); err != nil {
			return nil, err
		}
		s, _, err := inspect(c)
		if err != nil {
			return nil, err
		}
		save := "" // only a login that worked is saved
		if c.Remember {
			err = saveLogin(c)
		} else {
			err = forgetLogin()
		}
		if err != nil {
			save = err.Error()
		}
		a.creds = &c
		a.files.drop() // the Files tab reconnects with these details too
		a.pmu.Lock()
		if a.phone != nil && !a.busy { // the Apps tab reconnects with these details
			a.phone.Close()
			a.phone = nil
		}
		a.pmu.Unlock()
		return struct {
			Status
			SaveError string `json:"saveError"`
		}{s, save}, nil
	}))
	act := func(f func(Creds, *http.Request) error) http.HandlerFunc {
		return a.api(func(r *http.Request) (any, error) {
			if a.creds == nil {
				return nil, errors.New("Connect to the phone first.")
			}
			if err := f(*a.creds, r); err != nil {
				return nil, err
			}
			s, _, err := inspect(*a.creds)
			return s, err
		})
	}
	mux.HandleFunc("POST /api/apply", act(func(c Creds, r *http.Request) error {
		var d Design
		if err := json.NewDecoder(r.Body).Decode(&d); err != nil {
			return err
		}
		return apply(c, d)
	}))
	mux.HandleFunc("POST /api/restore", act(func(c Creds, _ *http.Request) error { return restore(c) }))
	mux.HandleFunc("POST /api/load", a.api(func(*http.Request) (any, error) {
		if a.creds == nil {
			return nil, errors.New("Connect to the phone first.")
		}
		d, err := load(*a.creds)
		if err != nil {
			return nil, err
		}
		s, _, err := inspect(*a.creds)
		return struct {
			Status
			Design Design `json:"design"`
		}{s, d}, err
	}))
	// Not wrapped in api: quitting must work even while a job is stuck.
	mux.HandleFunc("POST /api/quit", func(w http.ResponseWriter, r *http.Request) {
		if !a.ok(r.Header.Get("X-Token")) {
			http.Error(w, "bad token", http.StatusForbidden)
			return
		}
		fmt.Fprint(w, "{}")
		time.AfterFunc(300*time.Millisecond, func() { // after the reply is out
			a.finish()
			os.Exit(0)
		})
	})
	mux.HandleFunc("POST /api/led", act(func(c Creds, r *http.Request) error {
		var v struct{ Level int }
		if err := json.NewDecoder(r.Body).Decode(&v); err != nil {
			return err
		}
		return setLED(c, v.Level)
	}))
	mux.HandleFunc("POST /api/ledreset", act(func(c Creds, _ *http.Request) error { return resetLED(c) }))
	mux.HandleFunc("POST /api/ledtest", act(func(c Creds, _ *http.Request) error { return testLED(c) }))
	mux.HandleFunc("POST /api/usbon", act(func(c Creds, r *http.Request) error {
		var v struct{ Limit int }
		if err := json.NewDecoder(r.Body).Decode(&v); err != nil {
			return err
		}
		return usbOn(c, v.Limit)
	}))
	mux.HandleFunc("POST /api/usboff", act(func(c Creds, _ *http.Request) error { return usbOff(c) }))
	mux.HandleFunc("POST /api/gestures", act(func(c Creds, r *http.Request) error {
		var v struct{ On bool }
		if err := json.NewDecoder(r.Body).Decode(&v); err != nil {
			return err
		}
		return setGestures(c, v.On)
	}))
	mux.HandleFunc("POST /api/undo", act(func(c Creds, _ *http.Request) error { return undo(c) }))
	a.appRoutes(mux)
	a.fileRoutes(mux)
	a.termRoutes(mux)
	a.savedRoutes(mux)
	a.libRoutes(mux)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != a.host { // refuse other sites pointed at this port
			http.Error(w, "wrong host", http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func (a *app) ok(t string) bool { return subtle.ConstantTimeCompare([]byte(t), []byte(a.token)) == 1 }

func (a *app) api(f func(*http.Request) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !a.ok(r.Header.Get("X-Token")) {
			http.Error(w, "bad token", http.StatusForbidden)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 4<<20)
		a.mu.Lock()
		defer a.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		v, err := f(r)
		if err != nil {
			m := map[string]string{"error": err.Error()}
			var hk hostKeyChanged
			if errors.As(err, &hk) {
				m["newkey"] = hk.fp
			}
			w.WriteHeader(http.StatusBadRequest)
			json.NewEncoder(w).Encode(m)
			return
		}
		json.NewEncoder(w).Encode(v)
	}
}

// alive stays open while the page is; the app quits soon after the last closes.
func (a *app) alive(w http.ResponseWriter, r *http.Request) {
	if !a.ok(r.URL.Query().Get("t")) {
		http.Error(w, "bad token", http.StatusForbidden)
		return
	}
	ch := make(chan string, 256)
	a.emu.Lock()
	a.streams++
	a.subs[ch] = true
	if a.idle != nil {
		a.idle.Stop()
	}
	a.emu.Unlock()
	w.Header().Set("Content-Type", "text/event-stream")
	fmt.Fprint(w, ": hi\n\n")
	w.(http.Flusher).Flush()
	// Regular pings notice a page that vanished without closing its connection.
	ping := time.NewTicker(15 * time.Second)
	defer ping.Stop()
	for open := true; open; {
		select {
		case <-r.Context().Done():
			open = false
		case line := <-ch:
			b, _ := json.Marshal(line)
			if _, err := fmt.Fprintf(w, "data: %s\n\n", b); err != nil {
				open = false
			}
			w.(http.Flusher).Flush()
		case <-ping.C:
			if _, err := fmt.Fprint(w, ": hi\n\n"); err != nil {
				open = false
			}
			w.(http.Flusher).Flush()
		}
	}
	a.emu.Lock()
	defer a.emu.Unlock()
	delete(a.subs, ch)
	if a.streams--; a.streams == 0 {
		a.quitIn(8 * time.Second)
	}
}

// finish gives a job in progress a few seconds to end. Stopping one early is
// safe: the phone's setting is only switched once a design is fully copied.
// An app install cut short leaves nothing half done on the phone either.
func (a *app) finish() {
	defer os.RemoveAll(a.workdir)
	a.files.stop() // a file being copied never replaces the one there half done
	for end := time.Now().Add(4 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if a.mu.TryLock() {
			return
		}
	}
}

// quitIn ends the app after a while unless a page connects first. The caller
// holds emu.
func (a *app) quitIn(d time.Duration) {
	a.idle = time.AfterFunc(d, func() {
		a.files.wait() // let a copy finish
		a.mu.Lock()    // let a send in progress finish
		a.emu.Lock()
		if a.streams == 0 {
			os.RemoveAll(a.workdir)
			os.Exit(0)
		}
		a.emu.Unlock()
		a.mu.Unlock()
	})
}

func openBrowser(u string) error {
	switch runtime.GOOS {
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", u).Start()
	case "darwin":
		return exec.Command("open", u).Start()
	}
	return exec.Command("xdg-open", u).Start()
}

func main() {
	noOpen := flag.Bool("no-browser", false, "print the address instead of opening a browser")
	flag.Parse()
	go cleanOld()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		log.Fatal(err)
	}
	b := make([]byte, 16)
	rand.Read(b)
	wd, err := os.MkdirTemp("", "callback-cc-")
	if err != nil {
		log.Fatal(err)
	}
	a := &app{host: l.Addr().String(), token: hex.EncodeToString(b), subs: map[chan string]bool{}, workdir: wd}
	u := "http://" + a.host + "/#" + a.token
	fmt.Println("Callback Command Center " + version + " is running. If no browser opened, go to:\n" + u)
	go func() { log.Fatal(http.Serve(l, a.handler())) }()
	if *noOpen {
		select {}
	}
	a.emu.Lock()
	a.quitIn(2 * time.Minute) // in case no page ever opens
	a.emu.Unlock()
	runUI(func() {
		fmt.Println("opening the page")
		openBrowser(u)
	}, a.finish)
}

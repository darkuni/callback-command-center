package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// settings is what the app remembers between runs. It lives in a file because
// the page cannot keep anything itself: its address changes at every start.
type settings struct {
	Host   string `json:"host,omitempty"`
	User   string `json:"user,omitempty"`
	Secret []byte `json:"secret,omitempty"` // the password, sealed for this computer's user where the system can
	Hidden bool   `json:"hidden,omitempty"` // the Files tab shows hidden files
}

var settingsMu sync.Mutex

func settingsPath() string { return filepath.Join(filepath.Dir(knownPath()), "settings.json") }

func readSettings() (s settings) {
	if b, err := os.ReadFile(settingsPath()); err == nil {
		json.Unmarshal(b, &s)
	}
	return s
}

// changeSettings writes a new file and swaps it in, readable by this user only.
func changeSettings(f func(*settings) error) error {
	settingsMu.Lock()
	defer settingsMu.Unlock()
	s := readSettings()
	if err := f(&s); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(s, "", "  ")
	p := settingsPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	t, err := os.CreateTemp(filepath.Dir(p), "settings-*") // made with mode 0600
	if err != nil {
		return err
	}
	defer os.Remove(t.Name())
	_, err = t.Write(b)
	if e := t.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(t.Name(), p)
}

func saveLogin(c Creds) error {
	return changeSettings(func(s *settings) (err error) {
		s.Host, s.User = strings.TrimSpace(c.Host), c.User
		s.Secret, err = seal([]byte(c.Password))
		return err
	})
}

func forgetLogin() error {
	if s := readSettings(); s.Host == "" && s.Secret == nil {
		return nil
	}
	return changeSettings(func(s *settings) error { s.Host, s.User, s.Secret = "", "", nil; return nil })
}

// fillPassword puts in the saved password when the box was left empty. It is
// only ever sent to the address and user it was saved for.
func fillPassword(c *Creds) error {
	if c.Password != "" {
		return nil
	}
	s := readSettings()
	if s.Secret == nil || strings.TrimSpace(c.Host) != s.Host || c.User != s.User {
		return errors.New("Type the password. There is none saved for this address and user.")
	}
	b, err := unseal(s.Secret)
	if err != nil {
		return errors.New("The saved password could not be read. Type it again.")
	}
	c.Password = string(b)
	return nil
}

func (a *app) savedRoutes(mux *http.ServeMux) {
	guard := func(path string, f func(*http.Request) (any, error)) {
		mux.HandleFunc("POST /api/"+path, func(w http.ResponseWriter, r *http.Request) {
			if !a.ok(r.Header.Get("X-Token")) {
				http.Error(w, "bad token", http.StatusForbidden)
				return
			}
			v, err := f(r)
			reply(w, v, err)
		})
	}
	// The password itself is never sent to the page, only whether there is one.
	guard("saved", func(*http.Request) (any, error) {
		s := readSettings()
		return map[string]any{"host": s.Host, "user": s.User, "password": s.Secret != nil, "hidden": s.Hidden, "sealed": sealed, "file": settingsPath(), "os": runtime.GOOS}, nil
	})
	guard("forget", func(*http.Request) (any, error) { return map[string]bool{"ok": true}, forgetLogin() })
	guard("hidden", func(r *http.Request) (any, error) {
		var v struct{ On bool }
		if err := json.NewDecoder(r.Body).Decode(&v); err != nil {
			return nil, err
		}
		return map[string]bool{"ok": true}, changeSettings(func(s *settings) error { s.Hidden = v.On; return nil })
	})
}

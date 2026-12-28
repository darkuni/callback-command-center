package main

import (
	"bytes"
	"os"
	"runtime"
	"testing"
)

func TestSavedLogin(t *testing.T) {
	d := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", d)
	t.Setenv("AppData", d)
	t.Setenv("HOME", d)
	c := Creds{Host: " 192.168.2.15 ", User: "defaultuser", Password: "p\u00e4ss word"}
	changeSettings(func(s *settings) error { s.Hidden = true; return nil })
	if err := saveLogin(c); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(settingsPath())
	if sealed && bytes.Contains(b, []byte(b64(c.Password))) {
		t.Error("the password is not encrypted")
	}
	if i, _ := os.Stat(settingsPath()); runtime.GOOS != "windows" && i.Mode().Perm() != 0o600 {
		t.Error(i.Mode())
	}
	got := Creds{Host: "192.168.2.15", User: "defaultuser"}
	if err := fillPassword(&got); err != nil || got.Password != c.Password {
		t.Error(got, err)
	}
	for _, x := range []Creds{{Host: "10.0.0.1", User: "defaultuser"}, {Host: "192.168.2.15", User: "root"}} {
		if fillPassword(&x) == nil || x.Password != "" {
			t.Error("the password was used for", x.Host, x.User)
		}
	}
	if err := forgetLogin(); err != nil {
		t.Fatal(err)
	}
	if s := readSettings(); s.Host != "" || s.Secret != nil || !s.Hidden {
		t.Errorf("%+v", s)
	}
}

func TestHotkeys(t *testing.T) {
	d := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", d)
	t.Setenv("AppData", d)
	t.Setenv("HOME", d)
	if len(readSettings().hotkeys()) != len(exampleHotkeys) {
		t.Error("no examples")
	}
	changeSettings(func(s *settings) error { s.Hotkeys = &[]hotkey{}; return nil })
	saveLogin(Creds{Host: "h", User: "u", Password: "p"})
	if len(readSettings().hotkeys()) != 0 {
		t.Error("removed examples came back")
	}
	if checkHotkeys(exampleHotkeys) != nil || checkHotkeys([]hotkey{{" ", "x"}}) == nil {
		t.Error("check")
	}
}

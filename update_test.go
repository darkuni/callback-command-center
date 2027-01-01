package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestUpdateVersions(t *testing.T) {
	for _, c := range []struct {
		cur, latest string
		want        bool
	}{
		{"v1.3.1", "v1.3.2", true},
		{"v1.3.9", "v1.3.10", true},
		{"v1.3.2", "v1.3.2", false},
		{"v1.4.0", "v1.3.9", false},
		{"v1.3", "v1.3.1", true},
		{"dev", "v9.9.9", false},
		{"main", "v9.9.9", false},
		{"v1.3.1", "nightly", false},
	} {
		if got := newerVersion(c.cur, c.latest); got != c.want {
			t.Errorf("newerVersion(%q, %q) = %v", c.cur, c.latest, got)
		}
	}
	if assetName("windows", "amd64") != "CallbackCommandCenter-windows-x64.exe" ||
		assetName("linux", "arm64") != "CallbackCommandCenter-linux-arm64" ||
		assetName("darwin", "arm64") != "" {
		t.Fatal("asset names")
	}
}

// fakeGitHub serves a "latest release" with one file for this computer.
func fakeGitHub(t *testing.T, tag string, body []byte, digest string) {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/file" {
			w.Write(body)
			return
		}
		json.NewEncoder(w).Encode(Release{Tag: tag, Page: srv.URL + "/page", Assets: []Asset{{
			Name: assetName(runtime.GOOS, runtime.GOARCH), URL: srv.URL + "/file", Size: int64(len(body)), Digest: digest,
		}}})
	}))
	t.Cleanup(srv.Close)
	old := releasesURL
	releasesURL = srv.URL + "/latest"
	t.Cleanup(func() { releasesURL = old })
}

func TestUpdateCheck(t *testing.T) {
	old := version
	t.Cleanup(func() { version = old })
	fakeGitHub(t, "v1.3.2", []byte("x"), "")
	for _, c := range []struct {
		ver          string
		newer, canIn bool
	}{{"v1.3.1", true, assetName(runtime.GOOS, runtime.GOARCH) != ""}, {"v1.3.2", false, false}, {"dev", false, false}} {
		version = c.ver
		var u updater
		i, err := u.check(context.Background())
		if err != nil || i.Newer != c.newer || i.CanInstall != c.canIn || i.Latest != "v1.3.2" || i.Current != c.ver {
			t.Fatalf("%s: %+v %v", c.ver, i, err)
		}
	}
}

func TestUpdateDownload(t *testing.T) {
	body := []byte("the new program")
	sum := sha256.Sum256(body)
	good := "sha256:" + hex.EncodeToString(sum[:])
	fakeGitHub(t, "v9.0.0", body, good)
	rel, err := latestRelease(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	a := rel.Assets[0]
	dir := t.TempDir()
	p := filepath.Join(dir, "next")
	if err := download(context.Background(), a.URL, p, a.Size, a.Digest); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); string(b) != string(body) {
		t.Fatal("wrong bytes")
	}
	// A wrong checksum or size leaves nothing behind.
	bad := filepath.Join(dir, "bad")
	if err := download(context.Background(), a.URL, bad, a.Size, "sha256:00"); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatal("checksum not caught", err)
	}
	if err := download(context.Background(), a.URL, bad, a.Size+1, ""); err == nil || !strings.Contains(err.Error(), "size") {
		t.Fatal("size not caught", err)
	}
	if _, err := os.Stat(bad); err == nil {
		t.Fatal("failed download left a file")
	}
}

func TestUpdateSwap(t *testing.T) {
	dir := t.TempDir()
	exe, next := filepath.Join(dir, "prog"), filepath.Join(dir, "prog.new")
	os.WriteFile(exe, []byte("old"), 0o755)
	os.WriteFile(next, []byte("new"), 0o644)
	if err := swapExe(exe, next); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(exe); string(b) != "new" {
		t.Fatal("not swapped")
	}
	if _, err := os.Stat(next); err == nil {
		t.Fatal(".new left behind")
	}
}

// TestUpdateHelperSleep is started as a child by TestUpdateSwapWindows so a
// program is really running from the file being replaced.
func TestUpdateHelperSleep(t *testing.T) {
	if os.Getenv("CCC_SLEEP") == "" {
		t.Skip("helper")
	}
	time.Sleep(20 * time.Second)
}

// Windows will not let a running program be overwritten, only renamed. This
// swaps a copy of the test program while it runs, as a real update does.
func TestUpdateSwapWindows(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("windows only")
	}
	self, _ := os.Executable()
	b, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "prog.exe")
	os.WriteFile(exe, b, 0o755)
	cmd := exec.Command(exe, "-test.run=TestUpdateHelperSleep")
	cmd.Env = append(os.Environ(), "CCC_SLEEP=1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	time.Sleep(time.Second)
	if err := os.WriteFile(exe, []byte("x"), 0o755); err == nil {
		t.Fatal("expected Windows to refuse overwriting a running program")
	}
	next := exe + ".new"
	os.WriteFile(next, []byte("new"), 0o644)
	if err := swapExe(exe, next); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(exe); string(got) != "new" {
		t.Fatal("not swapped")
	}
	if _, err := os.Stat(exe + ".old"); err != nil {
		t.Fatal("old copy not moved aside", err)
	}
}

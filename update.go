package main

// Updates. At start the page asks GitHub for the newest release and, when it
// is newer than this build, offers it. On Windows and Linux "Update now"
// downloads the matching file, checks it against GitHub's SHA-256, swaps it in
// for the running program and starts it; the page then says so and the new
// version opens in a fresh tab. A Mac app lives inside a signed bundle in a
// disk image, so there it only links to the download.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

// releasesURL is GitHub's "newest release" address. A variable so tests can
// point it at a local server.
var releasesURL = "https://api.github.com/repos/darkuni/Callback-Command-Center/releases/latest"

// Release is the part of GitHub's answer the updater uses.
type Release struct {
	Tag    string  `json:"tag_name"`
	Name   string  `json:"name"`
	Page   string  `json:"html_url"`
	Draft  bool    `json:"draft"`
	Pre    bool    `json:"prerelease"`
	Assets []Asset `json:"assets"`
}

// Asset is one downloadable file of a release.
type Asset struct {
	Name   string `json:"name"`
	URL    string `json:"browser_download_url"`
	Size   int64  `json:"size"`
	Digest string `json:"digest"` // "sha256:<hex>"
}

// UpdateInfo is what the page gets back from a check.
type UpdateInfo struct {
	Current    string `json:"current"`
	Latest     string `json:"latest"`
	Newer      bool   `json:"newer"`
	Page       string `json:"page"`
	CanInstall bool   `json:"canInstall"` // false on a Mac, or with no file for this computer
}

var semver = regexp.MustCompile(`^v?\d+(\.\d+){1,3}$`)

// newerVersion reports whether latest is a later release than current. A build
// without a release number (a test or main-branch build) is never offered one.
func newerVersion(current, latest string) bool {
	if !semver.MatchString(current) || !semver.MatchString(latest) {
		return false
	}
	return cmpVersion(strings.TrimPrefix(latest, "v"), strings.TrimPrefix(current, "v")) > 0
}

// assetName is the release file built for this computer, or "" if none is.
func assetName(goos, goarch string) string {
	switch goos + "/" + goarch {
	case "windows/amd64":
		return "CallbackCommandCenter-windows-x64.exe"
	case "linux/amd64":
		return "CallbackCommandCenter-linux-x64"
	case "linux/arm64":
		return "CallbackCommandCenter-linux-arm64"
	}
	return ""
}

var client = &http.Client{Timeout: 5 * time.Minute}

func latestRelease(ctx context.Context) (Release, error) {
	var rel Release
	req, _ := http.NewRequestWithContext(ctx, "GET", releasesURL, nil)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "CallbackCommandCenter/"+version)
	r, err := client.Do(req)
	if err != nil {
		return rel, fmt.Errorf("Could not reach GitHub to check for updates. (%v)", err)
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return rel, fmt.Errorf("GitHub answered %s when checking for updates.", r.Status)
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&rel); err != nil {
		return rel, fmt.Errorf("GitHub's answer could not be read. (%v)", err)
	}
	return rel, nil
}

// updater holds the last check, so "Update now" installs exactly what the page
// was shown, and only one install runs at a time.
type updater struct {
	mu   sync.Mutex
	rel  *Release
	busy bool
}

func (u *updater) check(ctx context.Context) (UpdateInfo, error) {
	info := UpdateInfo{Current: version}
	rel, err := latestRelease(ctx)
	if err != nil {
		return info, err
	}
	u.mu.Lock()
	u.rel = &rel
	u.mu.Unlock()
	info.Latest, info.Page = rel.Tag, rel.Page
	info.Newer = !rel.Draft && !rel.Pre && newerVersion(version, rel.Tag)
	info.CanInstall = info.Newer && pickAsset(rel) != nil
	return info, nil
}

func pickAsset(rel Release) *Asset {
	want := assetName(runtime.GOOS, runtime.GOARCH)
	for i := range rel.Assets {
		if want != "" && rel.Assets[i].Name == want {
			return &rel.Assets[i]
		}
	}
	return nil
}

// download fetches url into path, checking its size and, when GitHub gives
// one, its SHA-256. path is removed again on any failure.
func download(ctx context.Context, url, path string, size int64, digest string) (err error) {
	req, _ := http.NewRequestWithContext(ctx, "GET", url, nil)
	req.Header.Set("User-Agent", "CallbackCommandCenter/"+version)
	r, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("The download failed. (%v)", err)
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return fmt.Errorf("The download failed: %s.", r.Status)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return fmt.Errorf("Could not write next to the program, so it cannot update itself here. Download the new version from GitHub instead. (%v)", err)
	}
	defer func() {
		f.Close()
		if err != nil {
			os.Remove(path)
		}
	}()
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(r.Body, 512<<20))
	if err != nil {
		return fmt.Errorf("The download was cut off. (%v)", err)
	}
	if size > 0 && n != size {
		return fmt.Errorf("The download was the wrong size (%d of %d bytes). Nothing was changed.", n, size)
	}
	if want, ok := strings.CutPrefix(digest, "sha256:"); ok && !strings.EqualFold(want, hex.EncodeToString(h.Sum(nil))) {
		return errors.New("The download did not match GitHub's checksum. Nothing was changed.")
	}
	return f.Sync()
}

// swapExe puts the file at next in place of exe. Windows cannot replace a running
// program, but it can rename one, so the old one moves aside to exe.old and
// is deleted at the next start. Linux renames straight over it.
func swapExe(exe, next string) error {
	if runtime.GOOS == "windows" {
		old := exe + ".old"
		os.Remove(old)
		if err := os.Rename(exe, old); err != nil {
			return fmt.Errorf("Could not move the running program aside. (%v)", err)
		}
		if err := os.Rename(next, exe); err != nil {
			os.Rename(old, exe) // put it back
			return fmt.Errorf("Could not put the new version in place. Nothing was changed. (%v)", err)
		}
		return nil
	}
	if err := os.Chmod(next, 0o755); err != nil {
		return err
	}
	if err := os.Rename(next, exe); err != nil {
		return fmt.Errorf("Could not put the new version in place. Nothing was changed. (%v)", err)
	}
	return nil
}

// cleanOld deletes what a Windows update moved aside, once the old copy has
// exited and let go of it.
func cleanOld() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	old := exe + ".old"
	for i := 0; i < 10; i++ {
		if _, err := os.Stat(old); err != nil || os.Remove(old) == nil {
			return
		}
		time.Sleep(time.Second)
	}
}

// install downloads the release last shown, swaps it in and starts it. The
// caller quits this copy once the page has its answer.
func (u *updater) install(ctx context.Context) (string, error) {
	u.mu.Lock()
	if u.busy {
		u.mu.Unlock()
		return "", errors.New("An update is already being installed.")
	}
	rel := u.rel
	u.busy = true
	u.mu.Unlock()
	defer func() { u.mu.Lock(); u.busy = false; u.mu.Unlock() }()
	if rel == nil || !newerVersion(version, rel.Tag) {
		return "", errors.New("There is no newer version to install.")
	}
	a := pickAsset(*rel)
	if a == nil || runtime.GOOS == "darwin" {
		return "", errors.New("This computer updates by downloading the new version from GitHub.")
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return "", err
	}
	next := exe + ".new"
	if err := download(ctx, a.URL, next, a.Size, a.Digest); err != nil {
		return "", err
	}
	if err := swapExe(exe, next); err != nil {
		os.Remove(next)
		return "", err
	}
	cmd := exec.Command(exe, os.Args[1:]...)
	cmd.Dir = filepath.Dir(exe)
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("%s is installed, but it did not start. Open it yourself. (%v)", rel.Tag, err)
	}
	cmd.Process.Release()
	return rel.Tag, nil
}

func (a *app) updateRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/update/check", a.api(func(r *http.Request) (any, error) {
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		return a.upd.check(ctx)
	}))
	// Not wrapped in api, which would hold the app's lock for the whole download.
	mux.HandleFunc("POST /api/update/install", func(w http.ResponseWriter, r *http.Request) {
		if !a.ok(r.Header.Get("X-Token")) {
			http.Error(w, "bad token", http.StatusForbidden)
			return
		}
		a.pmu.Lock()
		busy := a.busy
		a.pmu.Unlock()
		if j := a.files.current(); j != nil {
			select {
			case <-j.Done:
			default:
				busy = true
			}
		}
		if busy {
			reply(w, nil, errors.New("Wait for the job in progress to finish, then update."))
			return
		}
		tag, err := a.upd.install(r.Context())
		if err != nil {
			reply(w, nil, err)
			return
		}
		reply(w, map[string]string{"installed": tag}, nil)
		time.AfterFunc(500*time.Millisecond, func() { // after the reply is out
			a.finish()
			os.Exit(0)
		})
	})
}

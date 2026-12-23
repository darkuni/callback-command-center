package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

const dconfStub = `#!/bin/bash
f="$HOME/dconf$(echo "$2" | tr / _)"
case $1 in
 read) if [ -f "$f" ]; then cat "$f"; else case $2 in *view) echo "'/usr/share/feature-commodore/auxdisplay/AuxDisplay.qml'";; *lipstick-jolla) echo false;; *) echo "'green'";; esac; fi;;
 write) if [ -f "$HOME/deny" ]; then exit 0; fi; echo "$3" > "$f";;
 reset) rm -f "$f";;
esac
`

// fakePhone is an SSH server that runs what it is sent in a scratch home, as
// user 65534 because the real scripts refuse root.
func fakePhone(t *testing.T) (string, string) {
	home, _ := os.MkdirTemp("/tmp", "phone")
	t.Cleanup(func() { os.RemoveAll(home) })
	os.MkdirAll(home+"/bin", 0o755)
	os.WriteFile(home+"/bin/dconf", []byte(dconfStub), 0o755)
	os.MkdirAll(home+"/led", 0o755)
	os.WriteFile(home+"/led/brightness", []byte("32\n"), 0o666)
	os.WriteFile(home+"/cards", []byte(" 1 [KA11           ]: USB-Audio - FIIO KA11\n"), 0o644)
	os.WriteFile(home+"/bin/systemctl", []byte("#!/bin/sh\necho \"$@\" >> $HOME/systemctl.log\n"), 0o755)
	os.WriteFile(home+"/bin/pactl", []byte("#!/bin/sh\necho \"$@\" >> $HOME/pactl.log\n"), 0o755)
	os.WriteFile(home+"/bin/dbus-send", []byte("#!/bin/sh\necho \"$@\" >> $HOME/dbus.log\n"), 0o755)
	os.WriteFile(home+"/.bash_profile", []byte("PATH=$HOME/bin:$PATH; echo NOTICE noise\n"), 0o644)
	exec.Command("chown", "-R", "65534:65534", home).Run()
	os.Chmod(home, 0o755)
	_, k, _ := ed25519.GenerateKey(rand.Reader)
	sg, _ := ssh.NewSignerFromKey(k)
	cfg := &ssh.ServerConfig{PasswordCallback: func(_ ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
		if string(p) == "test" {
			return nil, nil
		}
		return nil, os.ErrPermission
	}}
	cfg.AddHostKey(sg)
	l, err := net.Listen("tcp", "127.0.0.1:"+os.Getenv("PHONE_PORT"))
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				_, chans, reqs, err := ssh.NewServerConn(c, cfg)
				if err != nil {
					return
				}
				go ssh.DiscardRequests(reqs)
				for n := range chans {
					ch, rq, _ := n.Accept()
					go func() {
						pty := false
						for r := range rq {
							pty = pty || r.Type == "pty-req"
							if r.Type != "exec" {
								r.Reply(true, nil)
								continue
							}
							cmd := exec.Command("setpriv", "--reuid=65534", "--regid=65534", "--clear-groups", "bash", "-c", string(r.Payload[4:]))
							cmd.Env = []string{"HOME=" + home, "PATH=" + home + "/bin:" + os.Getenv("PATH"), "CB_LED_DIR=" + home + "/led", "CB_CARDS=" + home + "/cards"}
							cmd.Dir, cmd.Stdout, cmd.Stderr = home, ch, ch.Stderr()
							in, _ := cmd.StdinPipe()
							r.Reply(cmd.Start() == nil, nil)
							go func() { // like sshd, never wait for the client to close its input
								io.Copy(in, ch)
								in.Close()
							}()
							go func() {
								cmd.Wait()
								ch.CloseWrite()
								ch.SendRequest("exit-status", false, []byte{0, 0, 0, 0})
								ch.Close()
							}()
						}
					}()
				}
			}()
		}
	}()
	return l.Addr().String(), home
}

func TestPhone(t *testing.T) {
	if _, err := os.Stat("/usr/share/feature-commodore/auxdisplay/AuxDisplay.qml"); err != nil || os.Getuid() != 0 {
		t.Skip("needs root and a copy of the phone's own files, which are not ours to share")
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	addr, home := fakePhone(t)
	c := Creds{Host: addr, User: "defaultuser", Password: "test"}
	want := func(mode string, stale bool) {
		t.Helper()
		s, _, err := inspect(c)
		if err != nil || s.Mode != mode || s.Stale != stale || s.Color != "green" {
			t.Fatalf("got %+v %v", s, err)
		}
	}
	bad := c
	bad.Password = "x"
	if _, _, err := inspect(bad); err == nil || !strings.Contains(err.Error(), "refused") {
		t.Fatal(err)
	}
	want("stock", false)
	var b bytes.Buffer
	png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 128, 160)))
	img := base64.StdEncoding.EncodeToString(b.Bytes())
	for _, d := range []Design{{}, {Lines: 1, Ghosts: 1, Color: "#ffffff", Image: img}} {
		if err := apply(c, d); err != nil {
			t.Fatal(err)
		}
		want("editor", false)
	}
	dirs, _ := filepath.Glob(home + "/.local/share/callback-front/fs-*")
	if len(dirs) != 2 { // the current design and the one undo returns to
		t.Fatal("wrong designs kept", dirs)
	}
	view := func() string {
		b, _ := os.ReadFile(home + "/dconf_desktop_lipstick-jolla-home_aux_display_view")
		return string(b)
	}
	for _, d := range []string{dirs[0], dirs[1]} {
		if err := undo(c); err != nil || !strings.Contains(view(), d+"/") {
			t.Fatal("undo", err, view(), d)
		}
	}
	if d, err := load(c); err != nil || d != (Design{Lines: 1, Ghosts: 1, Color: "#ffffff", Image: img}) {
		t.Fatalf("load %.80v %v", d, err)
	}
	dirs = dirs[1:]
	got, _ := os.ReadFile(dirs[0] + "/background.png")
	if !bytes.Equal(got, b.Bytes()) {
		t.Fatal("picture damaged")
	}
	q, _ := os.ReadFile(dirs[0] + "/AuxDisplay.qml")
	for _, s := range []string{`litColor: "#ffffff"`, `unlitColor: "#808080"`, "rainbow: false", "background.png", "opacity: 0.850"} {
		if !strings.Contains(string(q), s) {
			t.Fatal("missing", s)
		}
	}
	os.WriteFile(dirs[0]+"/stock.sha", []byte("old"), 0o644)
	want("editor", true)
	if err := restore(c); err != nil {
		t.Fatal(err)
	}
	want("stock", false)
	if d, err := load(c); err != nil || d != (Design{Lines: 1, Ghosts: 1}) {
		t.Fatal("load stock", d, err)
	}
	if err := undo(c); err != nil {
		t.Fatal(err)
	}
	want("editor", true)
	if err := undo(c); err != nil {
		t.Fatal(err)
	}
	want("stock", false)
	// LEDs: set, kept after restarts, tested, then put back.
	led := func() string { b, _ := os.ReadFile(home + "/led/brightness"); return strings.TrimSpace(string(b)) }
	unit := home + "/.config/systemd/user/callback-front-leds.service"
	if setLED(c, 300) == nil {
		t.Fatal("bad level accepted")
	}
	for _, v := range []int{4, 0} {
		if err := setLED(c, v); err != nil || led() != strconv.Itoa(v) {
			t.Fatal("set led", v, err, led())
		}
	}
	if s, _, _ := inspect(c); s.LED != 0 || !s.Kept {
		t.Fatalf("led status %+v", s)
	}
	if u, _ := os.ReadFile(unit); !strings.Contains(string(u), "echo 0 > "+home+"/led/brightness") {
		t.Fatal("unit", string(u))
	}
	if _, err := os.Readlink(home + "/.config/systemd/user/default.target.wants/callback-front-leds.service"); err != nil {
		t.Fatal("not enabled", err)
	}
	if err := testLED(c); err != nil {
		t.Fatal(err)
	}
	if err := resetLED(c); err != nil || led() != "32" {
		t.Fatal("reset", err, led())
	}
	if _, err := os.Stat(unit); err == nil {
		t.Fatal("unit left behind")
	}
	if s, _, _ := inspect(c); s.LED != 32 || s.Kept {
		t.Fatalf("led status after reset %+v", s)
	}
	os.Chmod(home+"/led/brightness", 0o444)
	if s, _, _ := inspect(c); s.LED != -1 {
		t.Fatal("unwritable LED not reported")
	}
	if err := setLED(c, 5); err == nil || !strings.Contains(err.Error(), "cannot be changed") {
		t.Fatal(err)
	}
	// USB headphones: installed, started, then removed.
	svc := home + "/.config/systemd/user/callback-front-usb-audio.service"
	if usbOn(c, 0) == nil {
		t.Fatal("bad limit accepted")
	}
	if err := usbOn(c, 35); err != nil {
		t.Fatal(err)
	}
	if s, _, _ := inspect(c); !s.USB || s.USBIn != "FIIO KA11" {
		t.Fatalf("usb status %+v", s)
	}
	if u, _ := os.ReadFile(svc); !strings.Contains(string(u), "LIMIT=35") {
		t.Fatal("service", string(u))
	}
	if sh, _ := os.ReadFile(home + "/.local/share/callback-front/usb-audio.sh"); string(sh) != usbAudioScript {
		t.Fatal("watcher script damaged")
	}
	if out, err := exec.Command("bash", "-n", home+"/.local/share/callback-front/usb-audio.sh").CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
	if l, _ := os.ReadFile(home + "/systemctl.log"); !strings.Contains(string(l), "--user restart callback-front-usb-audio.service") {
		t.Fatal("not started", string(l))
	}
	if err := usbOff(c); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(svc); err == nil {
		t.Fatal("service left behind")
	}
	if s, _, _ := inspect(c); s.USB {
		t.Fatal("still on")
	}
	os.WriteFile(home+"/deny", nil, 0o644)
	if err := apply(c, Design{}); err == nil || !strings.Contains(err.Error(), "did not accept") {
		t.Fatal(err)
	}
	want("stock", false)
	if apply(c, Design{Color: `red"; evil`}) == nil || apply(c, Design{Image: "AAAA"}) == nil {
		t.Fatal("bad input accepted")
	}
	if checkHost(addr, "other", "") == nil || checkHost(addr, "other", "other") != nil {
		t.Fatal("host key check")
	}
	if _, err := patchDisplay("new firmware", Design{}); err == nil {
		t.Fatal("unknown firmware accepted")
	}
}

// A phone that accepts the connection and then says nothing must not hang the
// app, nor stop it from quitting.
func TestQuietPhone(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	old := signInLimit
	signInLimit = time.Second
	defer func() { signInLimit = old }()
	start := time.Now()
	_, _, err = inspect(Creds{Host: l.Addr().String(), User: "x", Password: "x"})
	if err == nil || time.Since(start) > 5*time.Second {
		t.Fatal(err, time.Since(start))
	}
	a := &app{}
	a.mu.Lock()
	start = time.Now()
	a.finish()
	if time.Since(start) > 6*time.Second {
		t.Fatal("quit waits for a stuck job")
	}
}

func TestServePhone(t *testing.T) {
	if os.Getenv("PHONE_PORT") == "" {
		t.Skip("manual")
	}
	fakePhone(t)
	select {}
}

// The Apps tab against a fake phone: list apps, install a Sailfish package,
// remove an Android app, all through the same server the page talks to.
func TestApps(t *testing.T) {
	if os.Getuid() != 0 {
		t.Skip("needs root to act as the phone's user")
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	addr, home := fakePhone(t)
	stub := map[string]string{
		"devel-su":          "#!/bin/sh\necho devel-su >> $HOME/root.log\nexec \"$@\"\n",
		"appsupport-attach": "#!/bin/sh\necho \"$@\" >> $HOME/android.log\ncase \"$*\" in *'list packages'*) echo package:com.example.game; echo package:org.demo;; *uninstall*) echo Success;; esac\n",
		"pkcon":             "#!/bin/sh\necho \"$@\" >> $HOME/pkcon.log\necho Finished\n",
		"rpm":               "#!/bin/sh\nprintf 'harbour-demo\\t1.0-1\\n'\n",
	}
	for n, s := range stub {
		os.WriteFile(home+"/bin/"+n, []byte(s), 0o755)
	}
	exec.Command("chown", "-R", "65534:65534", home).Run()
	os.MkdirAll("/home/defaultuser/android_storage/Download", 0o755)
	exec.Command("chown", "-R", "65534:65534", "/home/defaultuser").Run()

	a := &app{host: "x", token: "tok", subs: map[chan string]bool{}, workdir: t.TempDir()}
	ch := make(chan string, 999)
	a.subs[ch] = true
	h := a.handler()
	do := func(path, ctype string, body io.Reader) (int, string) {
		r := httptest.NewRequest("POST", "http://x/api/"+path, body)
		r.Host = "x"
		r.Header.Set("X-Token", "tok")
		if ctype != "" {
			r.Header.Set("Content-Type", ctype)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	wait := func() []string {
		var got []string
		for {
			select {
			case l := <-ch:
				if l == "@@DONE@@" {
					return got
				}
				got = append(got, l)
			case <-time.After(20 * time.Second):
				t.Fatal("no end", got)
			}
		}
	}
	if c, b := do("apps", "", strings.NewReader(`{}`)); c != 400 || !strings.Contains(b, "Connect") {
		t.Fatal(c, b)
	}
	if c, b := do("connect", "", strings.NewReader(`{"host":"`+addr+`","user":"defaultuser","password":"test"}`)); c != 200 {
		t.Fatal(c, b)
	}
	if c, b := do("apps", "", strings.NewReader(`{"source":"android"}`)); c != 200 || !strings.Contains(b, "com.example.game") {
		lg, _ := os.ReadFile(home + "/android.log")
		for len(ch) > 0 {
			t.Log(<-ch)
		}
		t.Fatal(c, b, string(lg))
	}
	if c, b := do("apps", "", strings.NewReader(`{"source":"sailfish"}`)); c != 200 || !strings.Contains(b, "harbour-demo") {
		t.Fatal(c, b)
	}
	var mb bytes.Buffer
	mw := multipart.NewWriter(&mb)
	fw, _ := mw.CreateFormFile("files", "harbour-demo-1.0-1.aarch64.rpm")
	fw.Write([]byte("not really an rpm"))
	mw.Close()
	if c, b := do("install", mw.FormDataContentType(), &mb); c != 200 {
		t.Fatal(c, b)
	}
	log := strings.Join(wait(), "\n")
	if !strings.Contains(log, "1 installed, 0 failed") {
		t.Fatal(log)
	}
	if b, _ := os.ReadFile(home + "/pkcon.log"); !strings.Contains(string(b), "install-local -y /home/defaultuser/android_storage/Download/harbour-demo") {
		t.Fatal(string(b))
	}
	if c, b := do("uninstall", "", strings.NewReader(`{"apps":[{"id":"org.demo","source":"android"}]}`)); c != 200 {
		t.Fatal(c, b)
	}
	if log := strings.Join(wait(), "\n"); !strings.Contains(log, "1 removed, 0 failed") {
		t.Fatal(log)
	}
	if b, _ := os.ReadFile(home + "/android.log"); !strings.Contains(string(b), "uninstall org.demo") {
		t.Fatal(string(b))
	}
}

func TestGestures(t *testing.T) {
	if _, err := os.Stat("/usr/share/feature-commodore/auxdisplay/AuxDisplay.qml"); err != nil || os.Getuid() != 0 {
		t.Skip("needs root and a copy of the phone's own files")
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	addr, _ := fakePhone(t)
	c := Creds{Host: addr, User: "defaultuser", Password: "test"}
	for _, on := range []bool{false, true, false} {
		if err := setGestures(c, on); err != nil {
			t.Fatal(err)
		}
		if s, _, err := inspect(c); err != nil || s.Swipe != on {
			t.Fatal(on, s, err)
		}
	}
}

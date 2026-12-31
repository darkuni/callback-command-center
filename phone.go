package main

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/crypto/ssh"
)

const key = "/desktop/lipstick-jolla-home/aux_display_view"

// prelude finds the session bus when SSH did not hand it over, and names the
// stock and private folders.
const prelude = `
if [ "$(id -u)" = 0 ]; then echo "@@ERR Log in as the normal phone user, not root."; exit 0; fi
R=/run/user/$(id -u)
if [ -z "$DBUS_SESSION_BUS_ADDRESS" ]; then
  for s in $R/dbus/user_bus_socket $R/bus; do
    if [ -S "$s" ]; then export DBUS_SESSION_BUS_ADDRESS=unix:path=$s; break; fi
  done
fi
S=/usr/share/feature-commodore/auxdisplay
B="$HOME/.local/share/callback-front"
K=` + key + `
view() { dconf read $K | tr -d "'"; }
LD=${CB_LED_DIR:-/sys/class/leds/aw91xxx_led}
U="$HOME/.config/systemd/user"
CARDS=${CB_CARDS:-/proc/asound/cards}
[ -n "$XDG_RUNTIME_DIR" ] || export XDG_RUNTIME_DIR=$R
if [ ! -f "$S/AuxDisplay.qml" ]; then echo "@@ERR This does not look like a Commodore Callback: its front screen files are missing."; exit 0; fi
`

type Creds struct {
	Host     string `json:"host"`
	User     string `json:"user"`
	Password string `json:"password"`
	Accept   string `json:"accept"`   // a changed host key the person approved
	Remember bool   `json:"remember"` // save the address and password on this computer
}

type hostKeyChanged struct{ fp string }

func (h hostKeyChanged) Error() string {
	return "This phone's identity has changed since last time. That is normal after a factory reset, or if another device now has this address."
}

func knownPath() string {
	d, err := os.UserConfigDir()
	if err != nil {
		d = os.TempDir()
	}
	return filepath.Join(d, "callback-command-center", "known-phones.json")
}

// oldKnownPath is where the Front Screen Editor kept the phones it trusts.
func oldKnownPath() string {
	d, _ := os.UserConfigDir()
	return filepath.Join(d, "callback-front-screen-editor", "known-phones.json")
}

func checkHost(host, fp, accept string) error {
	known := map[string]string{}
	p := knownPath()
	if b, err := os.ReadFile(p); err == nil {
		json.Unmarshal(b, &known)
	} else if b, err := os.ReadFile(oldKnownPath()); err == nil {
		json.Unmarshal(b, &known)
	}
	if old := known[host]; old == fp {
		return nil
	} else if old != "" && accept != fp {
		return hostKeyChanged{fp}
	}
	known[host] = fp
	b, _ := json.MarshalIndent(known, "", "  ")
	os.MkdirAll(filepath.Dir(p), 0o700)
	return os.WriteFile(p, b, 0o600)
}

var signInLimit, jobLimit = 20 * time.Second, 60 * time.Second

// dial puts a time limit on everything: ssh.Dial's own limit covers only the
// TCP connection, so a phone that then goes quiet would hang it forever.
//
// A limit of 0 leaves the connection open for as long as it is used.
func dial(addr string, cfg *ssh.ClientConfig, limit time.Duration) (*ssh.Client, error) {
	conn, err := net.DialTimeout("tcp", addr, 10*time.Second)
	if err != nil {
		return nil, err
	}
	conn.SetDeadline(time.Now().Add(signInLimit))
	c, chans, reqs, err := ssh.NewClientConn(conn, addr, cfg)
	if err != nil {
		conn.Close()
		return nil, err
	}
	if conn.SetDeadline(time.Time{}); limit > 0 {
		conn.SetDeadline(time.Now().Add(limit))
	}
	return ssh.NewClient(c, chans, reqs), nil
}

func addrOf(host string) string {
	addr := strings.TrimSpace(host)
	if _, _, err := net.SplitHostPort(addr); err != nil {
		addr = net.JoinHostPort(addr, "22")
	}
	return addr
}

// connect signs in to the phone and explains in plain words when it cannot.
func connect(c Creds, limit time.Duration) (*ssh.Client, error) {
	addr := addrOf(c.Host)
	var hostErr error
	cl, err := dial(addr, &ssh.ClientConfig{
		User: c.User,
		Auth: []ssh.AuthMethod{ssh.Password(c.Password), ssh.KeyboardInteractive(func(_, _ string, q []string, _ []bool) ([]string, error) {
			a := make([]string, len(q))
			for i := range a {
				a[i] = c.Password
			}
			return a, nil
		})},
		HostKeyCallback: func(_ string, _ net.Addr, k ssh.PublicKey) error {
			hostErr = checkHost(addr, ssh.FingerprintSHA256(k), c.Accept)
			return hostErr
		},
	}, limit)
	if hostErr != nil {
		return nil, hostErr
	}
	if err != nil {
		if strings.Contains(err.Error(), "unable to authenticate") {
			return nil, errors.New("The phone refused that password. Use the one shown in Settings > Developer tools.")
		}
		if runtime.GOOS == "darwin" && (errors.Is(err, syscall.EHOSTUNREACH) || errors.Is(err, os.ErrDeadlineExceeded)) {
			return nil, fmt.Errorf("Could not reach the phone at %s. macOS may be blocking it: open System Settings > Privacy & Security > Local Network, turn on Callback Command Center, then quit and reopen this app. Also check that the phone is awake, plugged in or on the same Wi-Fi, and has remote connection turned on. (%v)", addr, err)
		}
		return nil, fmt.Errorf("Could not reach the phone at %s. Check that it is awake, plugged in with a USB cable (address 192.168.2.15, not on a Mac) or on the same Wi-Fi, and has remote connection turned on in Developer tools. (%v)", addr, err)
	}
	return cl, nil
}

func run(c Creds, script string) (map[string]string, error) {
	cl, err := connect(c, jobLimit)
	if err != nil {
		return nil, err
	}
	defer cl.Close()
	s, err := cl.NewSession()
	if err != nil {
		return nil, err
	}
	defer s.Close()
	var out, errb bytes.Buffer
	s.Stdin, s.Stdout, s.Stderr = strings.NewReader(prelude+script), &out, &errb
	rerr := s.Run("bash -l -s")
	res := map[string]string{}
	for _, l := range strings.Split(out.String(), "\n") {
		if strings.HasPrefix(l, "@@") {
			k, v, _ := strings.Cut(l[2:], " ")
			res[k] = strings.TrimSpace(v)
		}
	}
	if e := res["ERR"]; e != "" {
		return nil, errors.New(e)
	}
	if _, ok := res["OK"]; !ok {
		return nil, fmt.Errorf("The phone did not finish the job. (%v) %s", rerr, strings.TrimSpace(errb.String()))
	}
	return res, nil
}

func unb64(s string) string { b, _ := base64.StdEncoding.DecodeString(s); return string(b) }
func b64(s string) string   { return base64.StdEncoding.EncodeToString([]byte(s)) }
func sum(a, b string) string {
	h := sha256.Sum256([]byte(a + "\x00" + b))
	return hex.EncodeToString(h[:])
}

type Status struct {
	Mode  string `json:"mode"`  // stock, editor or other
	Color string `json:"color"` // the phone's own color name
	Undo  bool   `json:"undo"`  // there is an earlier screen to go back to
	Stale bool   `json:"stale"` // the firmware's files changed since the design was sent
	LED   int    `json:"led"`   // notification LED brightness 0-255, -1 if it cannot be set
	Kept  bool   `json:"kept"`  // the LED level is set again at every start
	USB   bool   `json:"usb"`   // USB headphone routing is turned on
	USBIn string `json:"usbIn"` // name of the USB audio device plugged in now
	Swipe bool   `json:"swipe"` // Sailfish's edge-swipe gestures are on
}

// gestureKey is the home screen's entry in the phone's per-app touch list.
// Commodore sets it false, which also turns off Sailfish's edge swipes.
const gestureKey = "/desktop/sailfish/touch_input/apps/lipstick-jolla"

func setGestures(c Creds, on bool) error {
	cmd := "dconf reset " + gestureKey
	if on {
		cmd = "dconf write " + gestureKey + " true"
	}
	r, err := run(c, cmd+`
echo "@@NOW $(dconf read `+gestureKey+`)"
echo "@@OK 1"
`)
	if err != nil {
		return err
	}
	if on != (r["NOW"] == "true") {
		return errors.New("The phone did not take the change.")
	}
	return nil
}

type stock struct{ display, text string }

func inspect(c Creds) (Status, stock, error) {
	r, err := run(c, `
echo "@@DISPLAY $(base64 < "$S/AuxDisplay.qml" | tr -d '\n')"
echo "@@TEXT $(base64 < "$S/VfdText.qml" | tr -d '\n')"
V=$(view)
P=$(cat "$B/previous" 2>/dev/null)
if [ -f "$P" ] && [ "$P" != "$V" ]; then echo "@@UNDO 1"; fi
echo "@@VIEW $V"
echo "@@COLOR $(dconf read /desktop/lipstick-jolla-home/aux_display_color | tr -d "'")"
echo "@@MADE $(cat "$(dirname "$V")/stock.sha" 2>/dev/null)"
if [ -w "$LD/brightness" ]; then echo "@@LED $(cat "$LD/brightness")"; fi
if [ -f "$U/callback-front-leds.service" ]; then echo "@@KEPT 1"; fi
if [ -f "$U/callback-front-usb-audio.service" ]; then echo "@@USB 1"; fi
echo "@@GESTURES $(dconf read `+gestureKey+`)"
echo "@@USBIN $(awk -F' - ' '/USB-Audio/ {print $2; exit}' "$CARDS" 2>/dev/null)"
echo "@@OK 1"
`)
	if err != nil {
		return Status{}, stock{}, err
	}
	st := stock{unb64(r["DISPLAY"]), unb64(r["TEXT"])}
	s := Status{Mode: "other", Color: r["COLOR"], Undo: r["UNDO"] != "", LED: -1, Kept: r["KEPT"] != "", USB: r["USB"] != "", USBIn: r["USBIN"], Swipe: r["GESTURES"] == "true"}
	if v, err := strconv.Atoi(r["LED"]); err == nil {
		s.LED = v
	}
	if strings.HasPrefix(r["VIEW"], "/usr/share/") {
		s.Mode = "stock"
	} else if strings.Contains(r["VIEW"], "/callback-front/fs-") {
		s.Mode = "editor"
		s.Stale = r["MADE"] != sum(st.display, st.text)
	}
	return s, st, nil
}

func apply(c Creds, d Design) error {
	if d.Image != "" {
		raw, err := base64.StdEncoding.DecodeString(d.Image)
		if err != nil || len(raw) > 1<<20 {
			return errors.New("The background picture could not be read.")
		}
		if cfg, err := png.DecodeConfig(bytes.NewReader(raw)); err != nil || cfg.Width != 128 || cfg.Height != 160 {
			return errors.New("The background picture must be a 128x160 PNG.")
		}
	}
	_, st, err := inspect(c)
	if err != nil {
		return err
	}
	disp, err := patchDisplay(st.display, d)
	if err != nil {
		return err
	}
	text, err := patchText(st.text, d)
	if err != nil {
		return err
	}
	// A new folder each time: the phone caches these files by path, so
	// overwriting them in place would not show until a restart.
	name := fmt.Sprintf("fs-%d", time.Now().UnixMilli())
	var b strings.Builder
	fmt.Fprintf(&b, "N=%s\nset -e\ntrap 'echo \"@@ERR The phone could not save the design. Its storage may be full.\"' ERR\n", name)
	b.WriteString("mkdir -p \"$B\"\ncp -r \"$S\" \"$B/$N\"\n")
	put := func(f, data64 string) {
		fmt.Fprintf(&b, "base64 -d > \"$B/$N/%s\" <<'EOF'\n%s\nEOF\n", f, wrap(data64))
	}
	put("AuxDisplay.qml", b64(disp))
	put("VfdText.qml", b64(text))
	put("stock.sha", b64(sum(st.display, st.text)))
	if d.Image != "" {
		put("background.png", d.Image)
	}
	b.WriteString(`trap - ERR
set +e
P=$(view)
dconf write $K "'$B/$N/AuxDisplay.qml'"
sync
if [ "$(dconf read $K)" != "'$B/$N/AuxDisplay.qml'" ]; then
  rm -rf "$B/$N"
  echo "@@ERR The phone did not accept the setting. Your front screen was not changed."
  exit 0
fi
printf %s "$P" > "$B/previous"
sleep 1
for o in "$B"/fs-*; do
  if [ -d "$o" ] && [ "$o" != "$B/$N" ] && [ "$o" != "$(dirname "$P")" ]; then rm -rf "$o"; fi
done
echo "@@OK 1"
`)
	_, err = run(c, b.String())
	return err
}

func restore(c Creds) error {
	_, err := run(c, `
P=$(view)
dconf reset $K
sync
case "$(view)" in
  "$S/"*)
    if [ "$P" != "$(view)" ]; then mkdir -p "$B"; printf %s "$P" > "$B/previous"; fi
    echo "@@OK 1" ;;
  *) echo "@@ERR The phone did not go back to stock." ;;
esac
`)
	return err
}

// load reads the design the phone is showing now.
func load(c Creds) (Design, error) {
	r, err := run(c, `
D=$(dirname "$(view)")
if [ ! -f "$D/AuxDisplay.qml" ] || [ ! -f "$D/VfdText.qml" ]; then echo "@@ERR The phone's current screen was made in a way this editor cannot read."; exit 0; fi
echo "@@DISPLAY $(base64 < "$D/AuxDisplay.qml" | tr -d '\n')"
echo "@@TEXT $(base64 < "$D/VfdText.qml" | tr -d '\n')"
if [ -f "$D/background.png" ]; then echo "@@IMAGE $(head -c 2000000 "$D/background.png" | base64 | tr -d '\n')"; fi
echo "@@OK 1"
`)
	if err != nil {
		return Design{}, err
	}
	return readDesign(unb64(r["DISPLAY"]), unb64(r["TEXT"]), r["IMAGE"])
}

// undo swaps the current screen with the one before it, so undoing twice
// returns to where it started.
func undo(c Creds) error {
	_, err := run(c, `
V=$(view)
P=$(cat "$B/previous" 2>/dev/null)
if [ ! -f "$P" ]; then echo "@@ERR There is no earlier screen to go back to."; exit 0; fi
case "$P" in
  "$S/"*) dconf reset $K ;;
  *) dconf write $K "'$P'" ;;
esac
sync
if [ "$(view)" != "$P" ]; then echo "@@ERR The phone did not accept the change."; exit 0; fi
printf %s "$V" > "$B/previous"
echo "@@OK 1"
`)
	return err
}

const noLED = "This phone's notification LED brightness cannot be changed from here. Nothing was changed."

// mceLEDRepaint makes MCE repaint the dome LEDs so a freshly written
// brightness takes effect right away. Writing the driver's brightness file
// alone leaves the LEDs showing the old level until MCE next touches them, so
// after lowering the level they can stay stuck lit with nothing pending until
// a reboot (reported on Pop!_OS over Discord). This is the same silent-mode
// pattern the Test blink plays, which clears the stuck state. Best-effort: if
// MCE or dbus-send is not there, the brightness write still stands, so it runs
// only after the write has been verified.
const mceLEDRepaint = `
if command -v dbus-send >/dev/null 2>&1; then
  mce() { dbus-send --system --type=method_call --dest=com.nokia.mce /com/nokia/mce/request com.nokia.mce.request.$1 string:PatternSilentModeEnabled >/dev/null 2>&1; }
  mce req_led_pattern_activate; sleep 1; mce req_led_pattern_deactivate
fi
`

// setLED sets the notification LEDs' brightness now, and installs a small
// job in the user's own systemd folder that sets it again after each start.
// No root and no system files: the driver lets any user write the level.
func setLED(c Creds, level int) error {
	if level < 0 || level > 255 {
		return errors.New("The LED level must be from 0 to 255.")
	}
	_, err := run(c, fmt.Sprintf(`
N=%d
if [ ! -w "$LD/brightness" ]; then echo "@@ERR %s"; exit 0; fi
mkdir -p "$B" "$U/default.target.wants"
[ -f "$B/led-stock" ] || cat "$LD/brightness" > "$B/led-stock"
echo $N > "$LD/brightness"
cat > "$U/callback-front-leds.service" <<EOF
[Unit]
Description=Callback Command Center: notification LED brightness

[Service]
Type=oneshot
# Waits for the phone to finish starting, which also lights the LEDs.
ExecStart=/bin/sh -c 'sleep 20; echo $N > $LD/brightness'

[Install]
WantedBy=default.target
EOF
ln -sf ../callback-front-leds.service "$U/default.target.wants/callback-front-leds.service"
systemctl --user daemon-reload >/dev/null 2>&1
sync
if [ "$(cat "$LD/brightness")" != "$N" ]; then echo "@@ERR The phone did not accept the new LED level."; exit 0; fi
`, level, noLED)+mceLEDRepaint+`
echo "@@OK 1"
`)
	return err
}

// resetLED puts back the level the phone had before this editor changed it,
// and removes the start-up job.
func resetLED(c Creds) error {
	_, err := run(c, `
if [ ! -w "$LD/brightness" ]; then echo "@@ERR `+noLED+`"; exit 0; fi
O=$(cat "$B/led-stock" 2>/dev/null); case "$O" in ''|*[!0-9]*) O=32 ;; esac
echo $O > "$LD/brightness"
rm -f "$U/default.target.wants/callback-front-leds.service" "$U/callback-front-leds.service" "$B/led-stock"
systemctl --user daemon-reload >/dev/null 2>&1
`+mceLEDRepaint+`
echo "@@OK 1"
`)
	return err
}

// testLED asks the phone to play a short animation so the level can be seen.
func testLED(c Creds) error {
	_, err := run(c, `
m() { dbus-send --system --print-reply --type=method_call --dest=com.nokia.mce /com/nokia/mce/request com.nokia.mce.request.$1 string:PatternSilentModeEnabled >/dev/null 2>&1; }
if ! m req_led_pattern_activate; then echo "@@ERR The phone would not play a test animation. Turn Silent mode on and off to see the LEDs instead."; exit 0; fi
sleep 2
m req_led_pattern_deactivate
echo "@@OK 1"
`)
	return err
}

//go:embed phonefiles/usb-audio.sh
var usbAudioScript string

// usbOn installs a small watcher, run by the user's own systemd, that sends
// all sound to USB headphones or a USB DAC while one is plugged in.
func usbOn(c Creds, limit int) error {
	if limit < 5 || limit > 100 {
		return errors.New("The volume limit must be from 5% to 100%.")
	}
	_, err := run(c, fmt.Sprintf(`
if ! command -v pactl >/dev/null || ! command -v systemctl >/dev/null; then echo "@@ERR This phone is missing a tool the USB headphone feature needs. Nothing was changed."; exit 0; fi
mkdir -p "$B" "$U/default.target.wants"
base64 -d > "$B/usb-audio.sh" <<'EOF'
%s
EOF
chmod 755 "$B/usb-audio.sh"
cat > "$U/callback-front-usb-audio.service" <<EOF
[Unit]
Description=Callback Command Center: sound to USB headphones

[Service]
Environment=LIMIT=%d
ExecStart=/bin/bash $B/usb-audio.sh
Restart=always
RestartSec=3

[Install]
WantedBy=default.target
EOF
ln -sf ../callback-front-usb-audio.service "$U/default.target.wants/callback-front-usb-audio.service"
systemctl --user daemon-reload
if ! systemctl --user restart callback-front-usb-audio.service; then echo "@@ERR The phone would not start the USB headphone feature."; exit 0; fi
sleep 1
if ! systemctl --user is-active --quiet callback-front-usb-audio.service; then echo "@@ERR The USB headphone feature stopped right after starting."; exit 0; fi
echo "@@OK 1"
`, wrap(b64(usbAudioScript)), limit))
	return err
}

// usbOff removes the watcher and puts sound back on the phone.
func usbOff(c Creds) error {
	_, err := run(c, `
systemctl --user stop callback-front-usb-audio.service >/dev/null 2>&1
rm -f "$U/default.target.wants/callback-front-usb-audio.service" "$U/callback-front-usb-audio.service" "$B/usb-audio.sh"
systemctl --user daemon-reload >/dev/null 2>&1
M=$(pactl list short modules 2>/dev/null | awk '/sink_name=usb_dac/ {print $1; exit}')
[ -n "$M" ] && pactl unload-module "$M"
pactl set-default-sink sink.primary_output >/dev/null 2>&1
echo "@@OK 1"
`)
	return err
}

func wrap(s string) string {
	var b strings.Builder
	for len(s) > 76 {
		b.WriteString(s[:76] + "\n")
		s = s[76:]
	}
	return b.String() + s
}

package main

// The Unlock tab. It removes the Callback's restrictions on what you can
// install, open, and reach, using root (devel-su) over the same connection the
// Apps tab uses. The method - stubbing out Sailfish's two auditors and pointing
// systemd-resolved's blocked-domain file at an empty one - was shared publicly
// as "commodore-liberator" by garnetgrimm, building on Jose Briones' guide.
//
// Commodore may patch any of this in a firmware update, so everything here is
// wrapped around the phone's Sailfish OS version: the tab always shows it, and
// libPatchedFrom marks the first version known to re-block the method, so a
// user can decide whether to stay put.

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"

	"github.com/darkuni/callback-command-center/apps"
	"golang.org/x/crypto/ssh"
)

// libBase holds the backups of the files this tab replaces, so Restore can put
// the originals back. Root-owned and outside any user folder, so it survives
// and only this tab touches it.
const libBase = "/var/lib/callback-command-center/liberate"

// libMark goes in a comment line inside every stub this tab writes, so status
// can tell a stub of ours from Commodore's own file without guessing.
const libMark = "callback-command-center liberate"

// libPatchedFrom is the first Sailfish OS VERSION_ID known to re-block this
// method (fail-closed blocklist, checksum-pinned, or integrity-checked
// auditors). Empty means no patched version is confirmed yet. Set it once a
// build is known to defeat the bypass, e.g. "4.6.0.15". Compared part by part,
// numerically, so "4.6.0.9" counts as older than "4.6.0.11".
const libPatchedFrom = ""

// LibStatus is the Unlock tab's whole picture: the Sailfish version, whether
// that version is past the known patch line, and the state of each of the
// three bypasses. A state is "on", "off", or "na" (this firmware has no such
// file to change).
type LibStatus struct {
	OS      string `json:"os"`      // pretty version, e.g. "4.6.0.11 (Sauntered)"
	OSID    string `json:"osid"`    // VERSION_ID, e.g. "4.6.0.11"
	Patched bool   `json:"patched"` // OSID is at or past libPatchedFrom
	Install string `json:"install"` // verified-auditor stub
	Open    string `json:"open"`    // desktop-audit stub
	Web     string `json:"web"`     // empty blocked-domain file
}

// libStatusProbe reports the version and the state of each file. It never
// fails: a missing file just means the matching marker is absent.
const libStatusProbe = `
B=` + libBase + `
OPEN=/usr/libexec/sailfish-desktop-audit
INST=/usr/libexec/sailfish-verified-auditor
WEBF=/etc/commodore-empty-blocked-domains.txt
WEBC=/etc/systemd/resolved.conf.d/70-feature-commodore.conf
I=$(. /etc/os-release 2>/dev/null; printf '%s' "$VERSION_ID"); echo "@@OSID $I"
P=$(. /etc/os-release 2>/dev/null; printf '%s' "$VERSION"); echo "@@OSVER $P"
[ -e "$OPEN" ] && echo "@@OPEN_LIVE 1"
[ -e "$INST" ] && echo "@@INST_LIVE 1"
[ -f "$B/sailfish-desktop-audit" ] && echo "@@OPEN_BAK 1"
[ -f "$B/sailfish-verified-auditor" ] && echo "@@INST_BAK 1"
grep -q '` + libMark + `' "$OPEN" 2>/dev/null && echo "@@OPEN_MARK 1"
grep -q '` + libMark + `' "$INST" 2>/dev/null && echo "@@INST_MARK 1"
[ -f "$WEBF" ] && echo "@@WEBFILE 1"
[ -f "$WEBC" ] && echo "@@WEBCONF 1"
echo "@@OK 1"
`

// allowWeb empties the domain blocklist by pointing systemd-resolved at an
// empty file, instead of editing the blocklist Commodore ships.
const libAllowWeb = `
mkdir -p /etc/systemd/resolved.conf.d 2>/dev/null || echo "@@ERR Could not create the resolved config folder."
: > /etc/commodore-empty-blocked-domains.txt 2>/dev/null || echo "@@ERR Could not create the empty blocklist file. /etc may be read-only on this firmware."
printf '[Resolve]\nBlockedDomainFile=/etc/commodore-empty-blocked-domains.txt\n' > /etc/systemd/resolved.conf.d/70-feature-commodore.conf 2>/dev/null || echo "@@ERR Could not write the resolved drop-in."
systemctl restart systemd-resolved 2>/dev/null || echo "@@WARN systemd-resolved did not restart; the change takes effect after a reboot."
`

// libStub writes one auditor stub, backing up the original first the one time.
// body is the stub's contents after its shebang and marker comment.
func libStub(path, body string) string {
	return fmt.Sprintf(`
P=%s
if [ ! -e "$P" ]; then echo "@@ERR This firmware has no %s to change."; else
  mkdir -p %s 2>/dev/null; chmod 700 %s 2>/dev/null
  BK=%s/$(basename "$P")
  if ! grep -q '%s' "$P" 2>/dev/null; then cp -p "$P" "$BK" 2>/dev/null || echo "@@ERR Could not back up the original before changing it."; fi
  cat > "$P" <<'STUB' 2>/dev/null || echo "@@ERR Could not write the stub. /usr may be read-only, or the firmware may protect this file."
#!/bin/sh
# %s
%s
STUB
  chmod 755 "$P" 2>/dev/null || echo "@@ERR Could not make the new file runnable."
fi
`, path, path, libBase, libBase, libBase, libMark, libMark, body)
}

// libRestore puts one backed-up original back and drops the backup. Doing
// nothing when there is no backup is fine - nothing of ours is there to undo.
func libRestore(path string) string {
	return fmt.Sprintf(`
P=%s
BK=%s/$(basename "$P")
if [ -f "$BK" ]; then cp -p "$BK" "$P" 2>/dev/null && rm -f "$BK" || echo "@@ERR Could not restore the original file."; fi
`, path, libBase)
}

const libRestoreWeb = `
F=/etc/commodore-empty-blocked-domains.txt
C=/etc/systemd/resolved.conf.d/70-feature-commodore.conf
if [ -f "$F" ] || [ -f "$C" ]; then rm -f "$F" "$C" 2>/dev/null && systemctl restart systemd-resolved 2>/dev/null || echo "@@WARN Removed the files, but systemd-resolved did not restart; reboot to be sure."; fi
`

var (
	libOpenStub  = libStub("/usr/libexec/sailfish-desktop-audit", `printf '%s\n' '{"outcome":"no-objection","packageName":"","reason":"policy-accepted","version":1}'`+"\nexit 0")
	libInstStub  = libStub("/usr/libexec/sailfish-verified-auditor", "exit 0")
	libOpenBack  = libRestore("/usr/libexec/sailfish-desktop-audit")
	libInstBack  = libRestore("/usr/libexec/sailfish-verified-auditor")
	libAllOn     = libInstStub + libOpenStub + libAllowWeb
	libAllOffAct = libInstBack + libOpenBack + libRestoreWeb
)

// libMarkers pulls the @@KEY value lines out of a root script's output.
func libMarkers(out string) map[string]string {
	res := map[string]string{}
	for _, l := range strings.Split(out, "\n") {
		l = strings.TrimRight(l, "\r")
		if strings.HasPrefix(l, "@@") {
			k, v, _ := strings.Cut(l[2:], " ")
			res[k] = strings.TrimSpace(v)
		}
	}
	return res
}

// libStatus runs a script as root (the action, if any) followed by the status
// probe, and reads the result back into a LibStatus. An @@ERR line from the
// action becomes the returned error, but the status is still read so the page
// can show where things actually ended up.
func (a *app) libStatus(action string) (LibStatus, error) {
	if a.creds == nil {
		return LibStatus{}, errors.New("Connect to the phone first.")
	}
	c := *a.creds
	addr := addrOf(c.Host)
	hk := func(_ string, _ net.Addr, k ssh.PublicKey) error {
		return checkHost(addr, ssh.FingerprintSHA256(k), c.Accept)
	}
	p, err := apps.Connect(addr, c.User, c.Password, hk, nil)
	if err != nil {
		return LibStatus{}, err
	}
	defer p.Close()
	out, err := p.RunRoot(action + "\n" + libStatusProbe)
	if err != nil {
		return LibStatus{}, err
	}
	m := libMarkers(out)
	if _, ok := m["OK"]; !ok {
		return LibStatus{}, fmt.Errorf("The phone did not finish. %s", strings.TrimSpace(out))
	}
	state := func(mark, live, bak string) string {
		if m[mark] != "" {
			return "on"
		}
		if m[live] != "" || m[bak] != "" {
			return "off"
		}
		return "na"
	}
	s := LibStatus{
		OS:      m["OSVER"],
		OSID:    m["OSID"],
		Patched: libIsPatched(m["OSID"]),
		Open:    state("OPEN_MARK", "OPEN_LIVE", "OPEN_BAK"),
		Install: state("INST_MARK", "INST_LIVE", "INST_BAK"),
		Web:     map[bool]string{true: "on", false: "off"}[m["WEBFILE"] != "" && m["WEBCONF"] != ""],
	}
	if e := m["ERR"]; e != "" {
		return s, errors.New(e)
	}
	return s, nil
}

// libIsPatched reports whether id is at or past libPatchedFrom, comparing the
// dotted parts as numbers so 4.6.0.9 sorts before 4.6.0.11.
func libIsPatched(id string) bool {
	if libPatchedFrom == "" || id == "" {
		return false
	}
	return cmpVersion(id, libPatchedFrom) >= 0
}

func cmpVersion(a, b string) int {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var x, y int
		if i < len(pa) {
			fmt.Sscanf(pa[i], "%d", &x)
		}
		if i < len(pb) {
			fmt.Sscanf(pb[i], "%d", &y)
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	return 0
}

func (a *app) libRoutes(mux *http.ServeMux) {
	do := func(action string) http.HandlerFunc {
		return a.api(func(*http.Request) (any, error) {
			s, err := a.libStatus(action)
			if err != nil {
				return nil, err
			}
			return s, nil
		})
	}
	mux.HandleFunc("POST /api/lib/status", do(""))
	mux.HandleFunc("POST /api/lib/install-on", do(libInstStub))
	mux.HandleFunc("POST /api/lib/install-off", do(libInstBack))
	mux.HandleFunc("POST /api/lib/open-on", do(libOpenStub))
	mux.HandleFunc("POST /api/lib/open-off", do(libOpenBack))
	mux.HandleFunc("POST /api/lib/web-on", do(libAllowWeb))
	mux.HandleFunc("POST /api/lib/web-off", do(libRestoreWeb))
	mux.HandleFunc("POST /api/lib/all-on", do(libAllOn))
	mux.HandleFunc("POST /api/lib/all-off", do(libAllOffAct))
	// Reboot drops the connection, so it does not read status back.
	mux.HandleFunc("POST /api/lib/reboot", a.api(func(*http.Request) (any, error) {
		if a.creds == nil {
			return nil, errors.New("Connect to the phone first.")
		}
		c := *a.creds
		addr := addrOf(c.Host)
		hk := func(_ string, _ net.Addr, k ssh.PublicKey) error {
			return checkHost(addr, ssh.FingerprintSHA256(k), c.Accept)
		}
		p, err := apps.Connect(addr, c.User, c.Password, hk, nil)
		if err != nil {
			return nil, err
		}
		defer p.Close()
		// The phone goes down mid-command, so a dropped connection here is success.
		p.RunRoot("systemctl reboot >/dev/null 2>&1 &\nexit 0")
		return map[string]bool{"ok": true}, nil
	}))
}

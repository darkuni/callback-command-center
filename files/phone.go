package files

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/crypto/ssh"
)

// Proc is a command running on the phone.
type Proc struct {
	In   io.WriteCloser
	Out  io.Reader
	Kill func()
}

// Phone is the phone's side. With Root set, everything goes through devel-su.
type Phone struct {
	Start func(cmd string, tty bool) (*Proc, error)
	Pass  string
	Root  bool
}

// SSHStart runs commands over an SSH connection.
func SSHStart(cl *ssh.Client) func(string, bool) (*Proc, error) {
	return func(cmd string, tty bool) (*Proc, error) {
		s, err := cl.NewSession()
		if err != nil {
			return nil, err
		}
		if tty {
			if err := s.RequestPty("xterm", 40, 80, ssh.TerminalModes{ssh.ECHO: 0}); err != nil {
				s.Close()
				return nil, err
			}
		}
		in, err := s.StdinPipe()
		if err != nil {
			s.Close()
			return nil, err
		}
		out, err := s.StdoutPipe()
		if err != nil {
			s.Close()
			return nil, err
		}
		if err := s.Start(cmd); err != nil {
			s.Close()
			return nil, err
		}
		return &Proc{In: in, Out: out, Kill: func() { s.Close() }}, nil
	}
}

func q(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

const (
	goMark   = "@@GO@@"
	footLen  = len("@@END000000@@")
	maxErr   = 400
	notAFile = 7 // exit code for errNotFile
	sameFile = 8 // exit code for errSame
)

type phoneErr struct {
	code int
	text string
}

func (e phoneErr) Error() string {
	if e.text == "" {
		return fmt.Sprintf("The phone could not do that (code %d).", e.code)
	}
	return e.text
}

// tail passes everything on except the last few bytes, which hold the
// script's error text and exit code.
type tail struct {
	w   io.Writer
	buf []byte
}

func (t *tail) Write(b []byte) (int, error) {
	t.buf = append(t.buf, b...)
	if n := len(t.buf) - maxErr - footLen; n > 0 {
		if _, err := t.w.Write(t.buf[:n]); err != nil {
			return 0, err
		}
		t.buf = append(t.buf[:0], t.buf[n:]...)
	}
	return len(b), nil
}

func (t *tail) finish() error {
	n := len(t.buf) - footLen
	if n < 0 || !bytes.HasPrefix(t.buf[n:], []byte("@@END")) || !bytes.HasSuffix(t.buf, []byte("@@")) {
		return errors.New("The phone stopped answering before the job was finished.")
	}
	code, e1 := strconv.Atoi(string(t.buf[n+5 : n+8]))
	el, e2 := strconv.Atoi(string(t.buf[n+8 : n+11]))
	if e1 != nil || e2 != nil || el > n {
		return errors.New("The phone's answer could not be read.")
	}
	if _, err := t.w.Write(t.buf[:n-el]); err != nil {
		return err
	}
	if code == 0 {
		return nil
	}
	switch code {
	case notAFile:
		return errNotFile
	case sameFile:
		return errSame
	}
	return phoneErr{code, tidy(string(t.buf[n-el : n]))}
}

// tidy turns "bash: line 7: x: Permission denied" into something readable.
func tidy(s string) string {
	l, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	if strings.HasPrefix(l, "bash: ") {
		p := strings.SplitN(l, ": ", 3)
		l = p[len(p)-1]
	}
	return l
}

// run runs a bash script on the phone, feeding it in and sending what it
// prints to out. Data is binary-safe both ways.
//
// devel-su asks for its password on a terminal, so root scripts get one. It is
// switched to raw mode before any data moves, which makes it pass every byte
// unchanged. Nothing is left on the phone for other programs to reuse.
//
// hup also asks for a terminal, for long jobs that read no input: closing it
// is what stops them when the person cancels.
func (p *Phone) run(ctx context.Context, script string, in io.Reader, out io.Writer, hup bool) error {
	if out == nil {
		out = io.Discard
	}
	tty := p.Root || hup
	var w strings.Builder
	w.WriteString("export LC_ALL=C\n")
	if tty {
		w.WriteString("stty raw -echo || exit 1\n")
	}
	// Older phones have bash 3.2, which needs both parentheses on case patterns
	// inside $( ). The script's error text is collected while its output goes straight out.
	w.WriteString("printf " + goMark + "\nexec 3>&1\nE=$( {\n" + script + "\n} 2>&1 >&3 3>&- ); r=$?\nE=${E:0:" + strconv.Itoa(maxErr) + "}\nprintf '%s@@END%03d%03d@@' \"$E\" \"$r\" \"${#E}\"\n")
	cmd := "bash -c " + q(w.String())
	if p.Root {
		cmd = "devel-su " + cmd
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	pr, err := p.Start(cmd, tty)
	if err != nil {
		return fmt.Errorf("The connection to the phone was lost. (%w)", err)
	}
	defer pr.Kill()
	stop := context.AfterFunc(ctx, pr.Kill)
	defer stop()

	var pre []byte
	asked := false
	b := make([]byte, 32<<10)
	t := &tail{w: out}
	var inErr error
	var mu sync.Mutex
	var sent chan struct{}
	for started := false; ; {
		n, rerr := pr.Out.Read(b)
		d := b[:n]
		if !started && n > 0 {
			pre = append(pre, d...)
			d = nil
			if i := bytes.Index(pre, []byte(goMark)); i >= 0 {
				started, d = true, pre[i+len(goMark):]
				if in == nil {
					if !tty {
						pr.In.Close()
					}
				} else {
					sent = make(chan struct{})
					go func() {
						defer close(sent)
						_, err := io.CopyBuffer(struct{ io.Writer }{pr.In}, in, make([]byte, 64<<10))
						if err != nil {
							mu.Lock()
							inErr = err
							mu.Unlock()
							pr.Kill()
						} else if !tty {
							pr.In.Close()
						}
					}()
				}
			} else if p.Root && !asked && bytes.Contains(bytes.ToLower(pre), []byte("password")) && bytes.HasSuffix(bytes.TrimRight(pre, " "), []byte(":")) {
				asked = true
				io.WriteString(pr.In, p.Pass+"\n")
			}
		}
		if len(d) > 0 {
			if _, err := t.Write(d); err != nil {
				return err
			}
		}
		if rerr != nil {
			if err := ctx.Err(); err != nil {
				return err
			}
			if !started {
				if p.Root {
					if asked {
						return errors.New("The phone refused root access. Root uses the developer password you connected with.")
					}
					return fmt.Errorf("The phone could not start root access. %s", tidy(string(pre)))
				}
				return errors.New("The phone did not answer.")
			}
			break
		}
	}
	err = t.finish()
	mu.Lock()
	defer mu.Unlock()
	var pe phoneErr
	errors.As(err, &pe)
	if inErr != nil && pe.code == 0 && !errors.Is(inErr, io.EOF) && err != nil {
		return inErr
	}
	if pe.code != 0 && !p.Root && strings.HasSuffix(pe.text, "Permission denied") {
		return errors.New("The phone does not let the normal user do that. Turn on root access if you are sure.")
	}
	return err
}

func (p *Phone) Side() string          { return "phone" }
func (p *Phone) Fold(n string) string  { return n }
func (p *Phone) Fix(rel string) string { return rel }
func (p *Phone) Clean(d string) (string, error) {
	if !strings.HasPrefix(d, "/") || strings.Contains(d, "\x00") {
		return "", errors.New("Type a full path that starts with /.")
	}
	return path.Clean(d), nil
}
func (p *Phone) Parent(d string) string {
	if d == "/" {
		return ""
	}
	return path.Dir(d)
}

func (p *Phone) text(ctx context.Context, script string) (string, error) {
	var b strings.Builder
	err := p.run(ctx, script, nil, &b, false)
	return b.String(), err
}

// TestRoot checks that devel-su really gives root.
func (p *Phone) TestRoot(ctx context.Context) error {
	s, err := p.text(ctx, "id -u")
	if err == nil && strings.TrimSpace(s) != "0" {
		err = errors.New("The phone did not give root access.")
	}
	return err
}

func (p *Phone) Real(ctx context.Context, d string) (string, error) {
	s, err := p.text(ctx, "cd "+q(d)+" && pwd -P")
	return strings.TrimSuffix(s, "\n"), err
}

// Records end in "//" and a line break, which no path can contain, so any file
// name at all is read correctly.
const recEnd = "//\n"

func parseEntries(s string, owner bool) ([]Entry, error) {
	var es []Entry
	at := map[string]int{}
	fields := 4
	if owner {
		fields = 5
	}
	for _, r := range strings.Split(s, recEnd) {
		if r == "" {
			continue
		}
		if n, ok := strings.CutPrefix(r, "L:"); ok { // a link that leads to a folder
			if i, ok := at[n]; ok {
				es[i].Dir = true
			}
			continue
		}
		f := strings.SplitN(r, ":", fields)
		if len(f) != fields {
			return nil, errors.New("The phone's file list could not be read.")
		}
		m, e1 := strconv.ParseUint(f[0], 16, 32)
		sz, e2 := strconv.ParseInt(f[1], 10, 64)
		tm, e3 := strconv.ParseInt(f[2], 10, 64)
		if e1 != nil || e2 != nil || e3 != nil {
			return nil, errors.New("The phone's file list could not be read.")
		}
		e := Entry{Name: strings.TrimPrefix(f[fields-1], "./"), Size: sz, Time: tm, Mode: modeText(uint32(m))}
		if owner {
			e.Owner = f[3]
		}
		switch m & 0o170000 {
		case 0o040000:
			e.Dir, e.Size = true, 0
		case 0o120000:
			e.Link, e.Size = true, 0
		case 0o100000:
		default:
			e.Special = true
		}
		e.Hidden = strings.HasPrefix(path.Base(e.Name), ".")
		at[e.Name] = len(es)
		es = append(es, e)
	}
	return es, nil
}

func modeText(m uint32) string {
	b := []byte("rwxrwxrwx")
	for i := range b {
		if m&(1<<(8-i)) == 0 {
			b[i] = '-'
		}
	}
	return string(b)
}

func (p *Phone) List(ctx context.Context, d string) ([]Entry, error) {
	hint := "The phone does not let the normal user open this folder. Turn on root access to see it."
	if p.Root {
		hint = "The phone does not allow this folder to be opened, even as root."
	}
	s, err := p.text(ctx, `D=`+q(d)+`
[ -d "$D" ] || { echo "There is no such folder on the phone: $D" >&2; exit 1; }
{ [ -r "$D" ] && cd "$D" 2>/dev/null; } || { echo "`+hint+`" >&2; exit 1; }
shopt -s dotglob nullglob
set -- *
[ $# -gt 0 ] || exit 0
printf '%s\0' "$@" | xargs -0 stat -c '%f:%s:%Y:%U:%n//' -- 2>/dev/null
for f in "$@"; do if [ -L "$f" ] && [ -d "$f" ]; then printf 'L:%s//\n' "$f"; fi; done
exit 0`)
	if err != nil {
		return nil, err
	}
	return parseEntries(s, true)
}

func (p *Phone) Walk(ctx context.Context, d, name string) ([]Entry, error) {
	s, err := p.text(ctx, "cd "+q(d)+" || exit 1\nfind "+q("./"+name)+" -exec stat -c '%f:%s:%Y:%n//' {} +")
	if err != nil {
		return nil, err
	}
	return parseEntries(s, false)
}

// own gives something new made as root the owner of the folder it is in.
// Without it, files root puts in the user's folders would be locked to them.
const own = `own() { if [ "$(id -u)" = 0 ]; then chown -h "$(stat -Lc %u:%g "$(dirname "$1")")" "$1" 2>/dev/null; fi; return 0; }
`

func (p *Phone) Mkdirs(ctx context.Context, d string, rels []string) error {
	for len(rels) > 0 {
		var b strings.Builder
		b.WriteString(own + "cd " + q(d) + " || exit 1\nmk() { [ -d \"$1\" ] || { mkdir \"$1\" && own \"$1\"; } || exit 1; }\n")
		n := 0
		for n < len(rels) && b.Len() < 40000 {
			b.WriteString("mk " + q("./"+rels[n]) + "\n")
			n++
		}
		if _, err := p.text(ctx, b.String()); err != nil {
			return err
		}
		rels = rels[n:]
	}
	return nil
}

func (p *Phone) Mkdir(ctx context.Context, d, name string) error {
	_, err := p.text(ctx, own+"cd "+q(d)+" || exit 1\nN="+q("./"+name)+`
if [ -e "$N" ] || [ -L "$N" ]; then echo "Something with that name is already there." >&2; exit 1; fi
mkdir "$N" && own "$N"`)
	return err
}

// vital refuses the folders the phone cannot live without, and folders with
// other storage mounted inside, which would be emptied too.
const vital = `R=$(readlink -f "$(dirname "$N")")/$(basename "$N")
case "$R" in (//*) R=${R#/} ;; esac
K=""
case "$R" in
  (/*/*/*) ;;
  (/etc/*|/home/*|/usr/*|/var/*|/boot/*|/lib/*|/lib64/*|/system/*|/vendor/*|/dev/*|/proc/*|/sys/*|/run/*|/media/*) [ -d "$N" ] && [ ! -L "$N" ] && K=1 ;;
  (/*/*) ;;
  (*) K=1 ;;
esac
if [ "$K" ]; then echo "The phone needs $R to work, so it is left alone." >&2; exit 1; fi
if [ ! -L "$N" ] && awk -v r="$R" '$5 == r || index($5, r "/") == 1 {f=1} END {exit !f}' /proc/self/mountinfo; then echo "$R has other storage attached inside it, so it is left alone." >&2; exit 1; fi
`

func (p *Phone) Rename(ctx context.Context, d, name, nd, nn string) error {
	return p.run(ctx, "N="+q(d+"/"+name)+"\nT="+q(nd+"/"+nn)+"\n"+vital+`
if [ -e "$T" ] || [ -L "$T" ]; then echo "Something with that name is already there." >&2; exit 1; fi
mv "$N" "$T"`, nil, nil, true)
}

func (p *Phone) Remove(ctx context.Context, d, name string) error {
	return p.run(ctx, "N="+q(d+"/"+name)+"\n"+vital+`rm -rf "$N"`, nil, nil, true)
}

func (p *Phone) Get(ctx context.Context, d, rel string, w io.Writer) error {
	return p.run(ctx, "F="+q(d+"/"+rel)+"\n[ -f \"$F\" ] || exit "+strconv.Itoa(notAFile)+"\ncat \"$F\"", nil, w, false)
}

// place refuses to put a file where a folder is.
const place = `[ -d "$F" ] && { echo "There is a folder with that name in the way." >&2; exit 1; }
`

func (p *Phone) Put(ctx context.Context, d, rel string, r io.Reader, size, mtime int64) error {
	script := own + "F=" + q(path.Join(d, rel)) + "\nN=" + strconv.FormatInt(size, 10) + "\n" + place + `
T="$(dirname "$F")/.ccc-part-$$"
trap 'rm -f "$T"' EXIT
trap 'exit 1' HUP INT TERM PIPE
head -c "$N" > "$T" || exit 1
[ "$(stat -c %s "$T")" = "$N" ] || { echo "The file did not arrive whole." >&2; exit 1; }
if [ -e "$F" ]; then
  chown "$(stat -Lc %u:%g "$F")" "$T" 2>/dev/null
  chmod "$(stat -Lc %a "$F")" "$T" 2>/dev/null
else own "$T"; fi
` + touch(mtime) + `mv -f "$T" "$F"`
	return p.run(ctx, script, &exactly{r, size}, nil, false)
}

func touch(m int64) string {
	if m <= 0 {
		return ""
	}
	return fmt.Sprintf("touch -d @%d \"$T\" 2>/dev/null\n", m)
}

func (p *Phone) CopyWithin(ctx context.Context, d, rel, td, trel string) error {
	return p.run(ctx, "S="+q(path.Join(d, rel))+"\nF="+q(path.Join(td, trel))+"\n"+place+`
[ "$S" -ef "$F" ] && [ ! -L "$S" ] && [ ! -L "$F" ] && exit `+strconv.Itoa(sameFile)+`
T="$(dirname "$F")/.ccc-part-$$"
trap 'rm -f "$T"' EXIT
trap 'exit 1' HUP INT TERM PIPE
cp -a "$S" "$T" || exit 1
mv -f "$T" "$F"`, nil, nil, true)
}

// Resolve follows links to the real file, so that saving an edit changes the
// file and does not replace the link.
func (p *Phone) Resolve(ctx context.Context, d, name string) (string, string, error) {
	s, err := p.text(ctx, "readlink -f "+q(d+"/"+name))
	s = strings.TrimSuffix(s, "\n")
	if err != nil {
		return "", "", err
	}
	return path.Dir(s), path.Base(s), nil
}

func (p *Phone) Places(ctx context.Context) ([]Place, error) {
	// Home is the connected user's even in root mode, where $HOME is /root.
	n := *p
	n.Root = false
	s, err := n.text(ctx, `cd; shopt -s nullglob
o() { [ -d "$2" ] && printf '%s:%s//\n' "$1" "$2"; }
o Home "$HOME"
for f in Pictures Music Videos Documents Downloads; do o $f "$HOME/$f"; done
o "Android storage" "$HOME/android_storage"
for f in /run/media/"$(id -un)"/* /media/sdcard/*; do [ -L "$f" ] || o "SD card" "$f"; done
o "Whole phone" /
exit 0`)
	if err != nil {
		return nil, err
	}
	var ps []Place
	for _, r := range strings.Split(s, recEnd) {
		if n, d, ok := strings.Cut(r, ":"); ok {
			ps = append(ps, Place{n, d})
		}
	}
	return ps, nil
}

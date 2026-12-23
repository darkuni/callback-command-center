package apps

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

// Phone is a live SSH connection to the Callback. It holds the developer
// password so root commands (devel-su) can answer their own prompt without
// bothering the user a second time.
type Phone struct {
	cl   *ssh.Client
	pass string
	log  func(string)
}

// Connect opens an SSH session to the phone. host is normally 192.168.2.15
// and user is normally defaultuser - the fixed Sailfish-over-USB defaults.
//
// hostKey checks the phone's identity; nil accepts any (tests only).
func Connect(host, user, pass string, hostKey ssh.HostKeyCallback, log func(string)) (*Phone, error) {
	if hostKey == nil {
		hostKey = ssh.InsecureIgnoreHostKey()
	}
	cfg := &ssh.ClientConfig{
		User: user,
		Auth: []ssh.AuthMethod{ssh.Password(pass), ssh.KeyboardInteractive(func(_, _ string, q []string, _ []bool) ([]string, error) {
			a := make([]string, len(q))
			for i := range a {
				a[i] = pass
			}
			return a, nil
		})},
		HostKeyCallback: hostKey,
		Timeout:         12 * time.Second,
	}
	addr := host
	if !strings.Contains(addr, ":") {
		addr = addr + ":22"
	}
	cl, err := dial(addr, cfg)
	if err != nil {
		return nil, friendlyDialErr(err, host)
	}
	return &Phone{cl: cl, pass: pass, log: log}, nil
}

var signInLimit = 20 * time.Second

// dial limits the whole sign-in. ssh.Dial's own timeout covers only the TCP
// connection, so a phone that then went quiet would hang it forever. The
// limit is lifted once signed in, because installs can run for minutes.
func dial(addr string, cfg *ssh.ClientConfig) (*ssh.Client, error) {
	conn, err := net.DialTimeout("tcp", addr, cfg.Timeout)
	if err != nil {
		return nil, err
	}
	conn.SetDeadline(time.Now().Add(signInLimit))
	c, chans, reqs, err := ssh.NewClientConn(conn, addr, cfg)
	if err != nil {
		conn.Close()
		return nil, err
	}
	conn.SetDeadline(time.Time{})
	return ssh.NewClient(c, chans, reqs), nil
}

func friendlyDialErr(err error, host string) error {
	s := err.Error()
	switch {
	case strings.Contains(s, "unable to authenticate"):
		return fmt.Errorf("the phone refused that password - it's the DEVELOPER password you set on the phone, not your PC login")
	case strings.Contains(s, "connection refused"):
		return fmt.Errorf("nothing is listening on %s - make sure the phone is plugged in, Developer Mode is on, and you picked Developer Mode on the USB prompt", host)
	case strings.Contains(s, "i/o timeout"), strings.Contains(s, "no route"), strings.Contains(s, "deadline exceeded"):
		return fmt.Errorf("can't reach %s - check the USB cable and that Developer Mode is on", host)
	default:
		return err
	}
}

func (p *Phone) Close() {
	if p.cl != nil {
		p.cl.Close()
	}
}

func (p *Phone) logf(f string, a ...any) {
	if p.log != nil {
		p.log(fmt.Sprintf(f, a...))
	}
}

// Run executes a plain command as the normal user and returns combined output.
func (p *Phone) Run(cmd string) (string, error) {
	sess, err := p.cl.NewSession()
	if err != nil {
		return "", err
	}
	defer sess.Close()
	var buf lockedBuffer
	sess.Stdout = &buf
	sess.Stderr = &buf
	err = sess.Run(cmd)
	return buf.String(), err
}

// lockedWriter lets the output and error output goroutines share a writer.
type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

// lockedBuffer collects output and error output together. The SSH library
// copies the two in separate goroutines, and a plain bytes.Buffer shared by
// both loses data now and then.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// RunRoot runs a command as root via devel-su, answering the password prompt
// itself over a PTY. The command should be plain text (no binary stdin) - a
// PTY will mangle binary. Returns combined output.
func (p *Phone) RunRoot(script string) (string, error) {
	sess, err := p.cl.NewSession()
	if err != nil {
		return "", err
	}
	defer sess.Close()

	modes := ssh.TerminalModes{ssh.ECHO: 0, ssh.TTY_OP_ISPEED: 14400, ssh.TTY_OP_OSPEED: 14400}
	if err := sess.RequestPty("xterm", 80, 40, modes); err != nil {
		return "", err
	}
	stdin, err := sess.StdinPipe()
	if err != nil {
		return "", err
	}
	var out lockedBuffer
	pr, pw := io.Pipe()
	both := &lockedWriter{w: io.MultiWriter(&out, pw)}
	sess.Stdout, sess.Stderr = both, both

	// devel-su runs: devel-su sh -c '<script>' as root (the -c flag belongs to
	// sh, not devel-su - devel-su itself takes a command to exec).
	full := "devel-su sh -c " + shellQuote(script)
	if err := sess.Start(full); err != nil {
		return "", err
	}

	// Watch the stream for the password prompt and answer it once.
	var once sync.Once
	go func() {
		rd := bufio.NewReader(pr)
		acc := make([]byte, 0, 256)
		b := make([]byte, 1)
		for {
			n, e := rd.Read(b)
			if n > 0 {
				acc = append(acc, b[0])
				if b[0] == '\n' || b[0] == '\r' {
					acc = acc[:0]
				}
				low := strings.ToLower(string(acc))
				if strings.Contains(low, "password") && strings.HasSuffix(low, ": ") {
					once.Do(func() { io.WriteString(stdin, p.pass+"\n") })
					acc = acc[:0]
				}
			}
			if e != nil {
				return
			}
		}
	}()

	err = sess.Wait()
	pw.Close()
	text := stripPrompt(out.String())
	if err != nil {
		return text, fmt.Errorf("%v: %s", err, lastLine(text))
	}
	return text, nil
}

// Push streams a local file to destPath on the phone as the normal user,
// binary-safe (no PTY). Reports progress through the log.
func (p *Phone) Push(r io.Reader, size int64, destPath, label string) error {
	// Make sure the directory exists first.
	if i := strings.LastIndex(destPath, "/"); i > 0 {
		if _, err := p.Run("mkdir -p " + shellQuote(destPath[:i])); err != nil {
			return fmt.Errorf("could not make folder on phone: %w", err)
		}
	}
	sess, err := p.cl.NewSession()
	if err != nil {
		return err
	}
	defer sess.Close()
	cr := &countingReader{r: r, total: size, label: label, log: p.logf}
	sess.Stdin = cr
	var errb bytes.Buffer
	sess.Stderr = &errb
	if err := sess.Run("cat > " + shellQuote(destPath)); err != nil {
		return fmt.Errorf("transfer failed: %v %s", err, errb.String())
	}
	cr.done()
	return nil
}

// Pull streams a file from the phone (remotePath) into w, binary-safe.
func (p *Phone) Pull(remotePath string, w io.Writer) error {
	sess, err := p.cl.NewSession()
	if err != nil {
		return err
	}
	defer sess.Close()
	sess.Stdout = w
	var eb bytes.Buffer
	sess.Stderr = &eb
	if err := sess.Run("cat " + shellQuote(remotePath)); err != nil {
		return fmt.Errorf("could not read %s: %v %s", remotePath, err, eb.String())
	}
	return nil
}

type countingReader struct {
	r          io.Reader
	total      int64
	n          int64
	lastPct    int
	label      string
	log        func(string, ...any)
	lastReport time.Time
}

func (c *countingReader) Read(b []byte) (int, error) {
	n, err := c.r.Read(b)
	c.n += int64(n)
	if c.total > 0 && time.Since(c.lastReport) > 400*time.Millisecond {
		pct := int(c.n * 100 / c.total)
		if pct != c.lastPct {
			c.lastPct = pct
			c.lastReport = time.Now()
			c.log("  %s %d%% (%s of %s)", c.label, pct, human(c.n), human(c.total))
		}
	}
	return n, err
}
func (c *countingReader) done() {
	if c.total > 0 && c.lastPct < 100 {
		c.log("  %s 100%% (%s)", c.label, human(c.total))
	}
}

func human(n int64) string {
	const u = "KMGT"
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	f := float64(n)
	i := -1
	for f >= 1024 && i < len(u)-1 {
		f /= 1024
		i++
	}
	return fmt.Sprintf("%.1f %cB", f, u[i])
}

// shellQuote wraps a string in single quotes safely for /bin/sh.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func stripPrompt(s string) string {
	// Drop the echoed "Password: " line devel-su prints.
	var keep []string
	for _, ln := range strings.Split(s, "\n") {
		t := strings.TrimRight(ln, "\r")
		if strings.TrimSpace(strings.ToLower(t)) == "password:" {
			continue
		}
		keep = append(keep, t)
	}
	return strings.Join(keep, "\n")
}

func lastLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.LastIndex(s, "\n"); i >= 0 {
		return strings.TrimSpace(s[i+1:])
	}
	return s
}

package files

import (
	"bytes"
	"context"
	"crypto/rand"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"
)

// bashPhone runs the phone's scripts in this computer's own bash. With box
// set, BusyBox stands in for the usual tools, as on some phone software.
func bashPhone(t *testing.T, box bool) *Phone {
	if runtime.GOOS != "linux" {
		t.Skip("the phone's scripts need Linux tools")
	}
	env := os.Environ()
	if box {
		bb, err := exec.LookPath("busybox")
		if err != nil {
			t.Skip("no busybox here")
		}
		d := t.TempDir()
		for _, n := range strings.Fields("stat xargs find head cat mv cp rm mkdir touch chown chmod readlink dirname basename awk id sort sleep") {
			os.Symlink(bb, filepath.Join(d, n))
		}
		bash, _ := exec.LookPath("bash")
		os.Symlink(bash, filepath.Join(d, "bash"))
		env = append(env, "PATH="+d)
	}
	return &Phone{Start: func(cmd string, tty bool) (*Proc, error) {
		if tty { // there is no terminal here
			cmd = strings.Replace(cmd, "stty raw -echo || exit 1\n", "", 1)
		}
		c := exec.Command("bash", "-c", cmd)
		c.Env = env
		in, _ := c.StdinPipe()
		out, _ := c.StdoutPipe()
		if err := c.Start(); err != nil {
			return nil, err
		}
		return &Proc{In: in, Out: out, Kill: func() { c.Process.Kill(); in.Close(); c.Wait() }}, nil
	}}
}

func put(t *testing.T, p string, b []byte) {
	t.Helper()
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
	old := time.Unix(1600000000, 0)
	os.Chtimes(p, old, old)
}

// tree reads a folder into a map; folders end in a slash.
func tree(d string) map[string]string {
	m := map[string]string{}
	filepath.Walk(d, func(p string, i os.FileInfo, err error) error {
		r, _ := filepath.Rel(d, p)
		if r == "." || err != nil {
			return nil
		}
		if i.IsDir() {
			m[r+"/"] = ""
		} else if l, err := os.Readlink(p); err == nil {
			m[r] = "-> " + l
		} else {
			b, _ := os.ReadFile(p)
			m[r] = string(b)
		}
		return nil
	})
	return m
}

func same(t *testing.T, what string, a, b map[string]string) {
	t.Helper()
	for k, v := range a {
		if w, ok := b[k]; !ok || w != v {
			t.Errorf("%s: %q is missing or different (%d and %d bytes)", what, k, len(v), len(w))
		}
	}
	for k := range b {
		if _, ok := a[k]; !ok {
			t.Errorf("%s: %q should not be there", what, k)
		}
	}
}

func do(t *testing.T, r Request) Progress {
	t.Helper()
	if _, err := Conflicts(context.Background(), &r); err != nil {
		t.Fatal(err)
	}
	j := Start(r, nil)
	<-j.Done
	return j.Progress()
}

func names(d string) (n []string) {
	es, _ := os.ReadDir(d)
	for _, e := range es {
		n = append(n, e.Name())
	}
	return
}

func eachPhone(t *testing.T, f func(*testing.T, *Phone)) {
	t.Run("gnu", func(t *testing.T) { f(t, bashPhone(t, false)) })
	t.Run("busybox", func(t *testing.T) { f(t, bashPhone(t, true)) })
}

func sample(t *testing.T) string {
	d := t.TempDir()
	bin := make([]byte, 3<<20)
	rand.Read(bin)
	put(t, d+"/photo.jpg", bin)
	put(t, d+"/empty", nil)
	put(t, d+"/marks", []byte("x@@END000000@@"))
	for _, n := range []string{"-rf", "it's \"odd\" $HOME `id`", "new\nline", "caf\u00e9 \U0001F600", ".hidden", "a:b\\c"} {
		put(t, d+"/deep/"+n, []byte("content of "+n))
	}
	os.MkdirAll(d+"/deep/nothing here/-e", 0o755)
	return d
}

func TestCopyBothWays(t *testing.T) {
	eachPhone(t, func(t *testing.T, ph *Phone) {
		src, phone, back, again := sample(t), t.TempDir(), t.TempDir(), t.TempDir()
		pc := Local{}
		for _, s := range []Request{
			{Op: "copy", From: pc, FromDir: src, To: ph, ToDir: phone},
			{Op: "copy", From: ph, FromDir: phone, To: pc, ToDir: back},
			{Op: "copy", From: ph, FromDir: phone, To: ph, ToDir: again},
		} {
			s.Names = names(s.FromDir)
			p := do(t, s)
			if p.Failed != 0 || len(p.Notes) != 0 || p.Files != p.AllFiles || p.Bytes != p.AllBytes || p.Files != 9 {
				t.Fatalf("%+v", p)
			}
			same(t, s.From.Side()+" to "+s.To.Side(), tree(src), tree(s.ToDir))
			if i, _ := os.Stat(s.ToDir + "/photo.jpg"); i.ModTime().Unix() != 1600000000 {
				t.Error("the file's date was not kept")
			}
		}
		a, err := ph.List(context.Background(), src+"/deep")
		b, _ := pc.List(context.Background(), src+"/deep")
		if err != nil || len(a) != len(b) || len(a) != 7 {
			t.Fatal(a, b, err)
		}
		sort.Slice(a, func(i, j int) bool { return a[i].Name < a[j].Name })
		for i := range a {
			b[i].Owner, a[i].Owner = "", ""
			if a[i] != b[i] {
				t.Errorf("%+v\n%+v", a[i], b[i])
			}
		}
	})
}

func TestConflicts(t *testing.T) {
	eachPhone(t, func(t *testing.T, ph *Phone) {
		for _, to := range []FS{ph, Local{}} {
			for _, how := range []string{"overwrite", "skip", "both"} {
				a, b := t.TempDir(), t.TempDir()
				put(t, a+"/d/one", []byte("new"))
				put(t, a+"/d/two", []byte("new"))
				put(t, a+"/f.txt", []byte("new"))
				put(t, b+"/d/one", []byte("old"))
				put(t, b+"/d/mine", []byte("old"))
				put(t, b+"/f.txt", []byte("old"))
				r := Request{Op: "move", From: Local{}, FromDir: a, Names: []string{"d", "f.txt"}, To: to, ToDir: b, Conflict: how}
				if to.Side() == "phone" {
					if c, err := Conflicts(context.Background(), &r); err != nil || len(c) != 2 {
						t.Fatal(c, err)
					}
				}
				p := do(t, r)
				if p.Failed != 0 {
					t.Fatalf("%+v", p)
				}
				same(t, to.Side()+" "+how, map[string]map[string]string{
					"overwrite": {"d/": "", "d/one": "new", "d/two": "new", "d/mine": "old", "f.txt": "new"},
					"skip":      {"d/": "", "d/one": "old", "d/two": "new", "d/mine": "old", "f.txt": "old"},
					"both":      {"d/": "", "d/one": "old", "d/mine": "old", "f.txt": "old", "d (2)/": "", "d (2)/one": "new", "d (2)/two": "new", "f (2).txt": "new"},
				}[how], tree(b))
				// What was skipped must still be at the source.
				left := map[string]string{}
				if how == "skip" {
					left = map[string]string{"d/": "", "d/one": "new", "d/two": "new", "f.txt": "new"}
				}
				same(t, "source after "+how, left, tree(a))
			}
		}
	})
}

func TestNeverLosesFiles(t *testing.T) {
	eachPhone(t, func(t *testing.T, ph *Phone) {
		ctx := context.Background()
		d := t.TempDir()
		put(t, d+"/a/x", []byte("1"))
		put(t, d+"/keep", []byte("1"))
		os.Symlink(d, d+"-link")
		defer os.Remove(d + "-link")
		for _, f := range []FS{ph, Local{}} {
			before := tree(d)
			for _, r := range []Request{
				{Op: "move", FromDir: d, Names: []string{"keep"}, ToDir: d + "-link", Conflict: "overwrite"},
				{Op: "copy", FromDir: d, Names: []string{"a"}, ToDir: d + "-link/a"},
				{Op: "delete", FromDir: d, Names: []string{".."}},
				{Op: "delete", FromDir: d, Names: []string{"a/x"}},
			} {
				r.From, r.To = f, f
				if _, err := Conflicts(ctx, &r); err == nil {
					t.Errorf("%s %v was allowed", r.Op, r.Names)
				}
			}
			same(t, "refused jobs", before, tree(d))
			// Copying onto itself makes a second copy.
			if p := do(t, Request{Op: "copy", From: f, FromDir: d, Names: []string{"keep"}, To: f, ToDir: d + "-link", Conflict: "overwrite"}); p.Failed != 0 {
				t.Fatal(p)
			}
			if b, _ := os.ReadFile(d + "/keep (2)"); string(b) != "1" {
				t.Error("no second copy")
			}
			if err := f.Remove(ctx, d, "keep (2)"); err != nil {
				t.Fatal(err)
			}
			same(t, "second copy removed", before, tree(d))
			if err := f.Rename(ctx, d, "keep", d, "a"); err == nil {
				t.Error("rename replaced something")
			}
			// A transfer that ends early leaves the old file alone.
			if err := f.Put(ctx, d, "keep", strings.NewReader("sho"), 5, 0); err == nil {
				t.Error("a short file was accepted")
			}
			time.Sleep(100 * time.Millisecond)
			same(t, "short transfer", before, tree(d))
		}
		// Hard links are the same file under two names.
		os.MkdirAll(d+"/h", 0o755)
		os.Link(d+"/keep", d+"/h/keep")
		for _, f := range []FS{ph, Local{}} {
			p := do(t, Request{Op: "move", From: f, FromDir: d, Names: []string{"keep"}, To: f, ToDir: d + "/h", Conflict: "overwrite"})
			if p.Failed != 1 || len(tree(d)["keep"]) != 1 {
				t.Errorf("%+v", p)
			}
		}
		for _, v := range [][2]string{{"/", "etc"}, {"/", "tmp"}, {"/home", "defaultuser"}, {"/usr", "lib"}} {
			if i, err := os.Lstat(filepath.Join(v[0], v[1])); err != nil || !i.IsDir() {
				continue
			}
			// Only the check is run, so a mistake here cannot hurt anything.
			err := ph.run(ctx, "N="+q(v[0]+"/"+v[1])+"\n"+vital+"exit 0", nil, nil, false)
			if err == nil || !strings.Contains(err.Error(), "left alone") {
				t.Errorf("%v could be deleted: %v", v, err)
			}
		}
	})
}

func TestLinksAndSpecials(t *testing.T) {
	eachPhone(t, func(t *testing.T, ph *Phone) {
		a := t.TempDir()
		put(t, a+"/s/real", []byte("r"))
		os.Symlink("real", a+"/s/tofile")
		os.Symlink("..", a+"/s/todir")
		os.Symlink("gone", a+"/s/broken")
		exec.Command("mkfifo", a+"/s/pipe").Run()
		b, c := t.TempDir(), t.TempDir()
		p := do(t, Request{Op: "move", From: ph, FromDir: a, Names: []string{"s"}, To: Local{}, ToDir: b})
		if p.Failed != 0 || len(p.Notes) != 4 {
			t.Errorf("%+v", p)
		}
		same(t, "phone to pc", map[string]string{"s/": "", "s/real": "r", "s/tofile": "r"}, tree(b))
		if _, err := os.Stat(a + "/s/real"); err != nil {
			t.Error("the original went although not all of it was moved")
		}
		do(t, Request{Op: "copy", From: ph, FromDir: a, Names: []string{"s"}, To: ph, ToDir: c})
		same(t, "phone to phone", map[string]string{"s/": "", "s/real": "r", "s/tofile": "-> real", "s/todir": "-> ..", "s/broken": "-> gone"}, tree(c))
	})
}

func TestReadAndErrors(t *testing.T) {
	eachPhone(t, func(t *testing.T, ph *Phone) {
		ctx := context.Background()
		b, err := Read(ctx, ph, "/proc", "version", 1000)
		if err != nil || !bytes.Contains(b, []byte("Linux")) {
			t.Error(string(b), err)
		}
		if _, err := Read(ctx, ph, "/proc", "version", 3); err != errTooBig {
			t.Error(err)
		}
		if _, err := ph.List(ctx, "/no/such"); err == nil || !strings.Contains(err.Error(), "no such folder") {
			t.Error(err)
		}
		c, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
		defer cancel()
		at := time.Now()
		if err := ph.run(c, "sleep 5", nil, nil, true); err != context.DeadlineExceeded || time.Since(at) > 3*time.Second {
			t.Error(err, time.Since(at))
		}
	})
}

func TestWindowsNames(t *testing.T) {
	for in, want := range map[string]string{
		`..\..\evil.exe`: ".._.._evil.exe", "a:b": "a_b", "x/con.txt": "x/_con.txt", "dots..": "dots_", "ok é.txt": "ok é.txt", "COM1": "_COM1", "common": "common",
	} {
		if got := fixWindows(in); got != want {
			t.Errorf("%q became %q", in, got)
		}
	}
}

// caseless is a computer that ignores upper and lower case in names.
type caseless struct{ Local }

func (caseless) Fold(n string) string { return strings.ToLower(n) }

func TestNamesThatDifferOnlyInCase(t *testing.T) {
	ph := bashPhone(t, false)
	a, b := t.TempDir(), t.TempDir()
	put(t, a+"/d/A.txt", []byte("1"))
	put(t, a+"/d/a.txt", []byte("2"))
	put(t, a+"/T", []byte("1"))
	put(t, a+"/t", []byte("2"))
	if p := do(t, Request{Op: "copy", From: ph, FromDir: a, Names: []string{"d", "T", "t"}, To: caseless{}, ToDir: b, Conflict: "overwrite"}); p.Failed != 0 || p.Files != 4 {
		t.Fatalf("%+v", p)
	}
	seen := map[string]bool{}
	for k := range tree(b) {
		seen[strings.ToLower(k)] = true
	}
	if len(seen) != 5 {
		t.Error("one file replaced the other", tree(b))
	}
}

package files

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Local is this computer's side.
type Local struct{}

func (Local) Side() string { return "pc" }

func (Local) Fold(n string) string {
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.ToLower(n)
	}
	return n
}

// Fix replaces what Windows cannot have in a name. A backslash or a colon
// would otherwise let a phone's file name point somewhere else entirely.
func (Local) Fix(rel string) string {
	if runtime.GOOS != "windows" {
		return rel
	}
	return fixWindows(rel)
}

func fixWindows(rel string) string {
	parts := strings.Split(rel, "/")
	for i, p := range parts {
		p = strings.Map(func(r rune) rune {
			if r < 32 || strings.ContainsRune(`<>:"\|?*`, r) {
				return '_'
			}
			return r
		}, p)
		if t := strings.TrimRight(p, ". "); t != p {
			p = t + "_"
		}
		base, _, _ := strings.Cut(strings.ToUpper(p), ".")
		base = strings.TrimSpace(base)
		switch base {
		case "CON", "PRN", "AUX", "NUL":
			p = "_" + p
		default:
			if len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) && base[3] >= '0' && base[3] <= '9' {
				p = "_" + p
			}
		}
		parts[i] = p
	}
	return strings.Join(parts, "/")
}

func (Local) Clean(d string) (string, error) {
	if runtime.GOOS == "windows" && len(d) == 2 && d[1] == ':' {
		d += `\`
	}
	if !filepath.IsAbs(d) || strings.Contains(d, "\x00") {
		return "", errors.New("Type a full path.")
	}
	return filepath.Clean(d), nil
}

func (Local) Parent(d string) string {
	if p := filepath.Dir(d); p != d {
		return p
	}
	return ""
}

func (Local) Real(_ context.Context, d string) (string, error) { return filepath.EvalSymlinks(d) }

func entryOf(name, full string, i fs.FileInfo) Entry {
	m := i.Mode()
	e := Entry{Name: name, Size: i.Size(), Time: i.ModTime().Unix(), Mode: m.Perm().String()[1:]}
	e.Hidden = strings.HasPrefix(i.Name(), ".") || hiddenAttr(i)
	switch {
	case m.IsDir():
		e.Dir, e.Size = true, 0
	case m&(fs.ModeSymlink|fs.ModeIrregular) != 0: // Windows junctions are irregular
		e.Link, e.Size = true, 0
		if t, err := os.Stat(full); err == nil {
			if e.Dir = t.IsDir(); !e.Dir {
				e.Size = t.Size()
			}
		}
	case !m.IsRegular():
		e.Special = true
	}
	return e
}

func (Local) List(_ context.Context, d string) ([]Entry, error) {
	ds, err := os.ReadDir(d)
	if err != nil {
		return nil, plain(err)
	}
	es := make([]Entry, 0, len(ds))
	for _, x := range ds {
		if i, err := x.Info(); err == nil {
			es = append(es, entryOf(x.Name(), filepath.Join(d, x.Name()), i))
		}
	}
	return es, nil
}

func (Local) Walk(ctx context.Context, d, name string) ([]Entry, error) {
	var es []Entry
	err := filepath.WalkDir(filepath.Join(d, name), func(p string, x fs.DirEntry, err error) error {
		if err == nil {
			err = ctx.Err()
		}
		if err != nil {
			return err
		}
		i, err := x.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(d, p)
		if err != nil {
			return err
		}
		es = append(es, entryOf(filepath.ToSlash(rel), p, i))
		return nil
	})
	return es, plain(err)
}

func (Local) Mkdirs(_ context.Context, d string, rels []string) error {
	for _, r := range rels {
		if err := os.MkdirAll(filepath.Join(d, filepath.FromSlash(r)), 0o755); err != nil {
			return plain(err)
		}
	}
	return nil
}

func (Local) Mkdir(_ context.Context, d, name string) error {
	err := os.Mkdir(filepath.Join(d, name), 0o755)
	if errors.Is(err, fs.ErrExist) {
		return errors.New("Something with that name is already there.")
	}
	return plain(err)
}

func (Local) Rename(_ context.Context, d, name, nd, nn string) error {
	from, to := filepath.Join(d, name), filepath.Join(nd, nn)
	a, err := os.Lstat(from)
	if err != nil {
		return plain(err)
	}
	if err := vitalLocal(from); err != nil {
		return err
	}
	if b, err := os.Lstat(to); err == nil && !(os.SameFile(a, b) && filepath.Clean(d) == filepath.Clean(nd) && strings.EqualFold(name, nn)) {
		return errors.New("Something with that name is already there.")
	}
	return plain(os.Rename(from, to))
}

func vitalLocal(p string) error {
	home, _ := os.UserHomeDir()
	if filepath.Dir(p) == p || Local.Fold(Local{}, p) == Local.Fold(Local{}, home) || strings.HasPrefix(Local.Fold(Local{}, home), Local.Fold(Local{}, p)+string(filepath.Separator)) {
		return errors.New("Your home folder is in there, so it is left alone.")
	}
	return nil
}

func (Local) Remove(_ context.Context, d, name string) error {
	p := filepath.Join(d, name)
	if err := vitalLocal(p); err != nil {
		return err
	}
	return plain(os.RemoveAll(p))
}

func (Local) Get(ctx context.Context, d, rel string, w io.Writer) error {
	p := filepath.Join(d, filepath.FromSlash(rel))
	if i, err := os.Stat(p); err != nil {
		return plain(err)
	} else if !i.Mode().IsRegular() {
		return errNotFile
	}
	f, err := os.Open(p)
	if err != nil {
		return plain(err)
	}
	defer f.Close()
	_, err = io.Copy(w, ctxReader{ctx, f})
	return err
}

type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(b []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := c.r.Read(b)
	if f, ok := c.ctx.Value(countKey{}).(func(int)); ok {
		f(n)
	}
	return n, err
}

// countKey carries a function that is told of every byte copied within this
// computer.
type countKey struct{}

func (Local) Put(ctx context.Context, d, rel string, r io.Reader, size, mtime int64) error {
	to := filepath.Join(d, filepath.FromSlash(rel))
	mode := fs.FileMode(0o644)
	if i, err := os.Stat(to); err == nil {
		if i.IsDir() {
			return errors.New("There is a folder with that name in the way.")
		}
		mode = i.Mode().Perm()
	}
	t, err := os.CreateTemp(filepath.Dir(to), ".ccc-part-*")
	if err != nil {
		return plain(err)
	}
	defer os.Remove(t.Name()) // gone already if all went well
	if size >= 0 {
		r = &exactly{r, size}
	}
	_, err = io.Copy(t, ctxReader{ctx, r})
	if e := t.Close(); err == nil {
		err = e
	}
	if err != nil {
		return plain(err)
	}
	os.Chmod(t.Name(), mode)
	if mtime > 0 {
		os.Chtimes(t.Name(), time.Now(), time.Unix(mtime, 0))
	}
	return plain(os.Rename(t.Name(), to))
}

func (l Local) CopyWithin(ctx context.Context, d, rel, td, trel string) error {
	from, to := filepath.Join(d, filepath.FromSlash(rel)), filepath.Join(td, filepath.FromSlash(trel))
	a, err := os.Stat(from)
	if err != nil {
		return plain(err)
	}
	if !a.Mode().IsRegular() {
		return errNotFile
	}
	if b, err := os.Stat(to); err == nil && os.SameFile(a, b) {
		return errSame
	}
	f, err := os.Open(from)
	if err != nil {
		return plain(err)
	}
	defer f.Close()
	if err := l.Put(ctx, td, trel, f, a.Size(), a.ModTime().Unix()); err != nil {
		return err
	}
	if a.Mode()&0o111 != 0 { // programs stay runnable
		os.Chmod(to, a.Mode().Perm())
	}
	return nil
}

// Resolve follows links to the real file.
func (Local) Resolve(_ context.Context, d, name string) (string, string, error) {
	p, err := filepath.EvalSymlinks(filepath.Join(d, name))
	return filepath.Dir(p), filepath.Base(p), plain(err)
}

func (Local) Places(context.Context) ([]Place, error) {
	var ps []Place
	add := func(n, p string) {
		if i, err := os.Stat(p); err == nil && i.IsDir() {
			ps = append(ps, Place{n, p})
		}
	}
	if h, err := os.UserHomeDir(); err == nil {
		add("Home", h)
		for _, n := range []string{"Desktop", "Downloads", "Documents", "Pictures", "Music", "Videos", "Movies"} {
			add(n, filepath.Join(h, n))
		}
	}
	return append(ps, drives()...), nil
}

// plain drops the system call and path from an error, keeping the reason.
func plain(err error) error {
	var pe *fs.PathError
	var le *os.LinkError
	switch {
	case err == nil, errors.Is(err, errNotFile), errors.Is(err, context.Canceled):
		return err
	case errors.Is(err, fs.ErrNotExist):
		return errors.New("It is not there any more.")
	case errors.Is(err, fs.ErrPermission):
		return errors.New("This computer does not allow that (permission denied).")
	case errors.As(err, &pe):
		return pe.Err
	case errors.As(err, &le):
		return le.Err
	}
	return err
}

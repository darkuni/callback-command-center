// Package files is the two-pane file manager: it lists, copies, moves, renames
// and deletes files on this computer and on the phone.
package files

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
)

// Entry is one thing in a folder. In a walk, Name is the path below the folder
// that was walked, with forward slashes.
type Entry struct {
	Name    string `json:"name"`
	Dir     bool   `json:"dir"`     // a folder, or a link to one
	Link    bool   `json:"link"`    // a symbolic link
	Special bool   `json:"special"` // a device, socket or pipe
	Hidden  bool   `json:"hidden"`
	Size    int64  `json:"size"`
	Time    int64  `json:"time"` // seconds since 1970
	Mode    string `json:"mode"`
	Owner   string `json:"owner"`
}

// Place is a shortcut to a folder.
type Place struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// FS is one side of the file manager. Every dir is an absolute path and every
// name is a single name inside it, except rel, which may go deeper with
// forward slashes.
type FS interface {
	Side() string
	Clean(dir string) (string, error)
	Parent(dir string) string // "" at the top
	Real(ctx context.Context, dir string) (string, error)
	List(ctx context.Context, dir string) ([]Entry, error)
	Walk(ctx context.Context, dir, name string) ([]Entry, error)
	Mkdirs(ctx context.Context, dir string, rels []string) error
	Mkdir(ctx context.Context, dir, name string) error
	Rename(ctx context.Context, dir, name, newDir, newName string) error
	Remove(ctx context.Context, dir, name string) error
	Get(ctx context.Context, dir, rel string, w io.Writer) error
	// Put writes size bytes from r. The file only appears, or replaces the one
	// there, once all of it has arrived.
	Put(ctx context.Context, dir, rel string, r io.Reader, size, mtime int64) error
	// CopyWithin copies one file or link on the same side.
	CopyWithin(ctx context.Context, dir, rel, toDir, toRel string) error
	Fold(name string) string // names that fold alike are the same file
	Fix(rel string) string   // rel with characters this side cannot store replaced
	Places(ctx context.Context) ([]Place, error)
}

var errNotFile = errors.New("not a regular file")
var errSame = errors.New("the source and the destination are the same file")

// checkName refuses anything that is not a plain name inside a folder.
func checkName(f FS, n string) error {
	if n == "" || n == "." || n == ".." || strings.ContainsAny(n, "/\x00") {
		return fmt.Errorf("%q is not a usable name.", n)
	}
	if f.Side() == "pc" && f.Fix(n) != n {
		return fmt.Errorf("This computer cannot store the name %q.", n)
	}
	return nil
}

// CheckName is checkName for names typed by the person.
func CheckName(f FS, n string) error { return checkName(f, n) }

// exactly gives an error if r ends before n bytes, so that a file that shrank
// while it was read is never mistaken for a finished one.
type exactly struct {
	r io.Reader
	n int64
}

func (e *exactly) Read(b []byte) (int, error) {
	if e.n <= 0 {
		return 0, io.EOF
	}
	if int64(len(b)) > e.n {
		b = b[:e.n]
	}
	n, err := e.r.Read(b)
	e.n -= int64(n)
	if err == io.EOF && e.n > 0 {
		err = io.ErrUnexpectedEOF
	}
	return n, err
}

// limited stops a read that grows past what the viewer can show.
type limited struct {
	w io.Writer
	n int64
}

var errTooBig = errors.New("This file is too big to open here. Copy it to the computer instead.")

func (l *limited) Write(b []byte) (int, error) {
	if l.n -= int64(len(b)); l.n < 0 {
		return 0, errTooBig
	}
	return l.w.Write(b)
}

// Read returns a whole file of at most max bytes.
func Read(ctx context.Context, f FS, dir, name string, max int64) ([]byte, error) {
	if err := checkName(f, name); err != nil {
		return nil, err
	}
	var b strings.Builder
	if err := f.Get(ctx, dir, name, &limited{&b, max}); err != nil {
		return nil, err
	}
	return []byte(b.String()), nil
}

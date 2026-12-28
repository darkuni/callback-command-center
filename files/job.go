package files

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
	"sync"
)

// Request is one copy, move or delete.
type Request struct {
	Op       string // copy, move or delete
	From     FS
	FromDir  string
	Names    []string
	To       FS
	ToDir    string
	Conflict string // overwrite, skip or both; "" when there are none
}

// Progress is what the page shows while a job runs.
type Progress struct {
	Running  bool     `json:"running"`
	Op       string   `json:"op"`
	Current  string   `json:"current"`
	Files    int      `json:"files"`
	AllFiles int      `json:"allFiles"` // 0 while still counting
	Bytes    int64    `json:"bytes"`
	AllBytes int64    `json:"allBytes"`
	Skipped  int      `json:"skipped"`
	Notes    []string `json:"notes"`
	Errors   []string `json:"errors"`
	Failed   int      `json:"failed"`
	Canceled bool     `json:"canceled"`
}

// Job runs one Request.
type Job struct {
	mu     sync.Mutex
	p      Progress
	cancel context.CancelFunc
	Done   chan struct{}
}

func (j *Job) Progress() Progress {
	j.mu.Lock()
	defer j.mu.Unlock()
	p := j.p
	p.Notes = append([]string{}, p.Notes...)
	p.Errors = append([]string{}, p.Errors...)
	return p
}

func (j *Job) Cancel() { j.cancel() }

func (j *Job) set(f func(*Progress)) { j.mu.Lock(); f(&j.p); j.mu.Unlock() }

const maxLines = 200 // of notes and of errors kept for the page

func (j *Job) fail(name string, err error) {
	j.set(func(p *Progress) {
		if p.Failed++; len(p.Errors) < maxLines {
			p.Errors = append(p.Errors, name+": "+err.Error())
		}
	})
}

func (j *Job) note(s string) {
	j.set(func(p *Progress) {
		if len(p.Notes) < maxLines {
			p.Notes = append(p.Notes, s)
		}
	})
}

// Conflicts checks a request and lists the names already at the destination.
func Conflicts(ctx context.Context, r *Request) ([]string, error) {
	if len(r.Names) == 0 {
		return nil, errors.New("Nothing is selected.")
	}
	for _, n := range r.Names {
		// Names came from a listing, so only their shape matters here.
		if n == "" || n == "." || n == ".." || strings.ContainsAny(n, "/\x00") || r.From.Side() == "pc" && r.From.Fix(n) != n {
			return nil, fmt.Errorf("%q cannot be handled here.", n)
		}
	}
	if r.Op == "delete" {
		return nil, nil
	}
	if r.Op != "copy" && r.Op != "move" {
		return nil, errors.New("Unknown job.")
	}
	if r.From.Side() == r.To.Side() {
		a, err := r.From.Real(ctx, r.FromDir)
		if err != nil {
			return nil, err
		}
		b, err := r.To.Real(ctx, r.ToDir)
		if err != nil {
			return nil, err
		}
		a, b = slash(r.From, a), slash(r.To, b)
		if a == b && r.Op == "move" {
			return nil, errors.New("Both panes show the same folder, so there is nowhere to move to.")
		}
		for _, n := range r.Names {
			s := strings.TrimSuffix(a, "/") + "/" + r.From.Fold(n)
			if b == s || strings.HasPrefix(b, s+"/") {
				return nil, fmt.Errorf("%q cannot go inside itself.", n)
			}
		}
		if a == b { // copying in place can only make a second copy
			r.Conflict = "both"
			return nil, nil
		}
	}
	have, err := r.To.List(ctx, r.ToDir)
	if err != nil {
		return nil, err
	}
	there := map[string]bool{}
	for _, e := range have {
		there[r.To.Fold(e.Name)] = true
	}
	var c []string
	for _, n := range r.Names {
		if there[r.To.Fold(r.To.Fix(n))] {
			c = append(c, n)
		}
	}
	return c, nil
}

func slash(f FS, p string) string { return f.Fold(strings.ReplaceAll(p, `\`, "/")) }

// Start begins a job. Conflicts must have been called first.
func Start(r Request, after func()) *Job {
	ctx, cancel := context.WithCancel(context.Background())
	j := &Job{cancel: cancel, Done: make(chan struct{})}
	j.p = Progress{Running: true, Op: r.Op, Notes: []string{}, Errors: []string{}}
	go func() {
		defer close(j.Done)
		if after != nil {
			defer after()
		}
		if r.Op == "delete" {
			j.remove(ctx, r)
		} else {
			j.transfer(ctx, r)
		}
		j.set(func(p *Progress) { p.Running = false; p.Canceled = ctx.Err() != nil })
		cancel()
	}()
	return j
}

func (j *Job) remove(ctx context.Context, r Request) {
	j.set(func(p *Progress) { p.AllFiles = len(r.Names) })
	for _, n := range r.Names {
		if ctx.Err() != nil {
			return
		}
		j.set(func(p *Progress) { p.Current = n })
		if err := r.From.Remove(ctx, r.FromDir, n); err != nil && ctx.Err() == nil {
			j.fail(n, err)
			continue
		}
		j.set(func(p *Progress) { p.Files++ })
	}
}

type item struct {
	name, to string // top-level name here and at the destination
	exists   bool
	list     []Entry
}

func (j *Job) transfer(ctx context.Context, r Request) {
	have, err := r.To.List(ctx, r.ToDir)
	if err != nil {
		if ctx.Err() == nil {
			j.fail(r.ToDir, err)
		}
		return
	}
	taken, mine := map[string]bool{}, map[string]bool{} // names there before, and names from this job
	for _, e := range have {
		taken[r.To.Fold(e.Name)] = true
	}
	same := r.From.Side() == r.To.Side()
	var items []item
	files, bytes := 0, int64(0)
	for _, n := range r.Names {
		if ctx.Err() != nil {
			return
		}
		it := item{name: n, to: r.To.Fix(n)}
		if it.to != n {
			j.note(fmt.Sprintf("%s was saved as %s, because Windows cannot store that name.", n, it.to))
		}
		if it.exists = taken[r.To.Fold(it.to)]; it.exists && r.Conflict == "both" {
			it.to, it.exists = free(r.To, it.to, taken), false
		} else if mine[r.To.Fold(it.to)] {
			it.to, it.exists = free(r.To, it.to, taken), false
			j.note(n + " was saved as " + it.to + ", because names here ignore upper and lower case.")
		}
		mine[r.To.Fold(it.to)] = true
		// A move with nothing in the way is instant on the same storage.
		if r.Op == "move" && same && !it.exists {
			j.set(func(p *Progress) { p.Current = n })
			err := r.From.Rename(ctx, r.FromDir, n, r.ToDir, it.to)
			if err == nil {
				taken[r.To.Fold(it.to)] = true
				files++
				j.set(func(p *Progress) { p.Files++ })
				continue
			}
			if ctx.Err() != nil {
				return
			}
			if r.From.Side() == "phone" || !crossDevice(err) { // the phone's mv copes with other storage by itself
				j.fail(n, plain(err))
				continue
			}
		}
		taken[r.To.Fold(it.to)] = true
		if it.list, err = r.From.Walk(ctx, r.FromDir, n); err != nil {
			if ctx.Err() == nil {
				j.fail(n, err)
			}
			continue
		}
		for _, e := range it.list {
			if !e.Dir || e.Link {
				files++
				bytes += e.Size
			}
		}
		items = append(items, it)
	}
	j.set(func(p *Progress) { p.AllFiles, p.AllBytes = files, bytes })
	for _, it := range items {
		whole := j.one(ctx, r, it, same)
		if ctx.Err() != nil {
			return
		}
		if r.Op == "move" && whole { // only once every part of it is safely across
			if err := r.From.Remove(ctx, r.FromDir, it.name); err != nil && ctx.Err() == nil {
				j.fail(it.name, fmt.Errorf("copied, but the original could not be removed: %w", err))
			}
		} else if r.Op == "move" {
			j.note(it.name + " was left where it was, because not all of it was moved.")
		}
	}
}

// free finds an unused name: photo.jpg becomes photo (2).jpg.
func free(f FS, n string, taken map[string]bool) string {
	ext := path.Ext(n)
	if ext == n {
		ext = ""
	}
	for i := 2; ; i++ {
		t := fmt.Sprintf("%s (%d)%s", strings.TrimSuffix(n, ext), i, ext)
		if !taken[f.Fold(t)] {
			return t
		}
	}
}

type counter struct {
	w io.Writer
	j *Job
	n int64
}

func (c *counter) Write(b []byte) (int, error) {
	n, err := c.w.Write(b)
	c.n += int64(n)
	c.j.set(func(p *Progress) { p.Bytes += int64(n) })
	return n, err
}

// one copies one selected file or folder. It reports whether all of it made
// it across.
func (j *Job) one(ctx context.Context, r Request, it item, same bool) bool {
	whole := true
	there := map[string]bool{} // files already at the destination
	if it.exists {
		old, err := r.To.Walk(ctx, r.ToDir, it.to)
		if err != nil {
			if ctx.Err() == nil {
				j.fail(it.name, err)
			}
			return false
		}
		for _, e := range old {
			there[r.To.Fold(e.Name)] = !e.Dir || e.Link
		}
	}
	dest := func(rel string) string {
		f := r.To.Fix(rel)
		if i := strings.IndexByte(f, '/'); i >= 0 {
			return it.to + f[i:]
		}
		return it.to
	}
	var dirs []string
	for _, e := range it.list {
		if e.Dir && !e.Link {
			d := dest(e.Name)
			if there[r.To.Fold(d)] {
				j.fail(e.Name, errors.New("there is a file with that name in the way"))
				return false
			}
			dirs = append(dirs, d)
		}
	}
	if len(dirs) > 0 {
		if err := r.To.Mkdirs(ctx, r.ToDir, dirs); err != nil {
			if ctx.Err() == nil {
				j.fail(it.name, err)
			}
			return false
		}
	}
	made := map[string]bool{}
	for _, e := range it.list {
		if e.Dir && !e.Link {
			continue
		}
		if ctx.Err() != nil {
			return false
		}
		j.set(func(p *Progress) { p.Current = e.Name })
		onPhone := same && r.From.Side() == "phone"
		if e.Special || e.Link && e.Dir && !onPhone {
			j.note(e.Name + " was skipped, because it is a " + map[bool]string{true: "device, socket or pipe", false: "link to a folder"}[e.Special] + ".")
			whole = false
			continue
		}
		d := dest(e.Name)
		k := r.To.Fold(d)
		if made[k] { // two phone names that this computer sees as one
			d = path.Join(path.Dir(d), free(r.To, path.Base(d), siblings(made, there, path.Dir(k))))
			k = r.To.Fold(d)
			j.note(e.Name + " was saved as " + d + ", because names here ignore upper and lower case.")
		} else if there[k] && r.Conflict != "overwrite" {
			whole = false
			j.set(func(p *Progress) { p.Skipped++; p.Bytes += e.Size })
			continue
		}
		made[k] = true
		var err error
		if same {
			c := context.WithValue(ctx, countKey{}, func(n int) { j.set(func(p *Progress) { p.Bytes += int64(n) }) })
			if err = r.To.CopyWithin(c, r.FromDir, e.Name, r.ToDir, d); err == nil && onPhone {
				j.set(func(p *Progress) { p.Bytes += e.Size })
			}
		} else {
			err = j.across(ctx, r, e, d)
		}
		switch {
		case ctx.Err() != nil:
			return false
		case err == nil:
			j.set(func(p *Progress) { p.Files++ })
		case errors.Is(err, errNotFile):
			whole = false
			j.note(e.Name + " was skipped, because it is a link that does not lead to a file.")
		default:
			whole = false
			j.fail(e.Name, err)
		}
	}
	return whole
}

// siblings lists the names in use in one folder.
func siblings(made, there map[string]bool, dir string) map[string]bool {
	t := map[string]bool{}
	for _, m := range []map[string]bool{made, there} {
		for k := range m {
			if path.Dir(k) == dir {
				t[path.Base(k)] = true
			}
		}
	}
	return t
}

// across streams one file between the computer and the phone.
func (j *Job) across(ctx context.Context, r Request, e Entry, to string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	pr, pw := io.Pipe()
	got := make(chan error, 1)
	go func() {
		err := r.From.Get(ctx, r.FromDir, e.Name, &counter{w: pw, j: j})
		pw.CloseWithError(err) // nil means a normal end
		got <- err
	}()
	size := e.Size
	if r.From.Side() == "phone" {
		size = -1 // sizes of links and of /proc files are not the real ones
	}
	err := r.To.Put(ctx, r.ToDir, to, pr, size, e.Time)
	pr.CloseWithError(io.ErrClosedPipe)
	gerr := <-got
	if gerr != nil && !errors.Is(gerr, io.ErrClosedPipe) {
		return gerr
	}
	if err == nil && gerr != nil { // Get still had bytes to give
		return errors.New("The file grew while it was being copied. Try again when nothing is writing to it.")
	}
	return err
}

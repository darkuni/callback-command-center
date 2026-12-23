// Package apps installs and removes apps on the Commodore Callback. It comes
// from the Callback Sideloader.
package apps

import "fmt"

// File is one file the person dropped, already saved on the PC.
type File struct {
	Name string
	Path string
	Size int64
}

// Alive reports whether the connection still answers.
func (p *Phone) Alive() bool {
	_, err := p.Run("true")
	return err == nil
}

// InstallFiles sorts the dropped files into installs and runs them one by
// one, logging as it goes. workdir is a scratch folder for unpacking bundles.
func (p *Phone) InstallFiles(files []File, workdir string) (ok, fail int) {
	var ds []dropped
	for _, f := range files {
		ds = append(ds, dropped{name: f.Name, path: f.Path, size: f.Size})
	}
	jobs, notes, err := classify(ds, workdir)
	for _, n := range notes {
		p.logf("Note: %s", n)
	}
	if err != nil {
		p.logf("Error: %v", err)
		return 0, 1
	}
	if len(jobs) == 0 {
		p.logf("Nothing installable in that drop.")
		return 0, 0
	}
	for _, j := range jobs {
		p.logf("%s", fmt.Sprintf("--- %s: %s ---", j.Kind, j.Label))
		if err := p.Install(j); err != nil {
			p.logf("FAILED: %v", err)
			fail++
			continue
		}
		ok++
	}
	return ok, fail
}

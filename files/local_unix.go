//go:build !windows

package files

import (
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
)

func hiddenAttr(fs.FileInfo) bool { return false }

func drives() []Place {
	var ps []Place
	pats := []string{"/mnt/*"}
	if u, err := user.Current(); err == nil {
		pats = append(pats, "/run/media/"+u.Username+"/*", "/media/"+u.Username+"/*")
	}
	if runtime.GOOS == "darwin" {
		pats = []string{"/Volumes/*"}
	}
	for _, p := range pats {
		m, _ := filepath.Glob(p)
		for _, d := range m {
			if i, err := os.Stat(d); err == nil && i.IsDir() {
				ps = append(ps, Place{filepath.Base(d), d})
			}
		}
	}
	return append(ps, Place{"Whole computer", "/"})
}

package files

import (
	"io/fs"
	"syscall"
)

func hiddenAttr(i fs.FileInfo) bool {
	a, ok := i.Sys().(*syscall.Win32FileAttributeData)
	return ok && a.FileAttributes&(syscall.FILE_ATTRIBUTE_HIDDEN|syscall.FILE_ATTRIBUTE_SYSTEM) != 0
}

func drives() []Place {
	m, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("GetLogicalDrives").Call()
	var ps []Place
	for i := 0; i < 26; i++ {
		if m&(1<<i) != 0 {
			d := string(rune('A'+i)) + ":"
			ps = append(ps, Place{d, d + `\`})
		}
	}
	return ps
}

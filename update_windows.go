//go:build windows

package main

import (
	"os/exec"
	"syscall"
)

// detach starts the new version on its own, so it keeps running after this
// copy exits.
func detach(cmd *exec.Cmd) {
	const detachedProcess, newGroup = 0x00000008, 0x00000200
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: detachedProcess | newGroup}
}

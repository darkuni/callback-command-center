//go:build !windows

package main

import (
	"os/exec"
	"syscall"
)

// detach starts the new version in its own session, so it keeps running after
// this copy exits.
func detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

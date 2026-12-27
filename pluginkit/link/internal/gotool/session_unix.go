// SPDX-License-Identifier: Apache-2.0

//go:build unix

package gotool

import (
	"os/exec"
	"syscall"
	"time"
)

// stopGrace is how long the processes of a stopped command have to remove their lock files before they are killed.
const stopGrace = time.Second

// UseOwnSession keeps cmd away from the terminal, and has the end of its context stop it with all it started.
func UseOwnSession(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Cancel = func() error { return stopGroup(cmd.Process.Pid) }
}

// stopGroup asks all processes of a group to end, and kills those that still run after stopGrace.
func stopGroup(pgid int) error {
	err := syscall.Kill(-pgid, syscall.SIGTERM)
	for deadline := time.Now().Add(stopGrace); err == nil && time.Now().Before(deadline); {
		time.Sleep(time.Millisecond)
		err = syscall.Kill(-pgid, 0)
	}
	return syscall.Kill(-pgid, syscall.SIGKILL)
}

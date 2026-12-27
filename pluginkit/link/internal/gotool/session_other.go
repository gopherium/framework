// SPDX-License-Identifier: Apache-2.0

//go:build !unix

package gotool

import "os/exec"

// UseOwnSession changes nothing on a system without sessions.
func UseOwnSession(*exec.Cmd) {}

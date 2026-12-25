// SPDX-License-Identifier: Apache-2.0

//go:build linux

package testkit

import (
	"cmp"
	"fmt"
	"syscall"
	"testing"
)

// loopbackAddress returns the loopback address of a socket that never listens and stays bound until t ends.
func loopbackAddress(t testing.TB) (string, error) {
	socket, openErr := syscall.Socket(syscall.AF_INET, syscall.SOCK_STREAM|syscall.SOCK_CLOEXEC, 0)
	t.Cleanup(func() { _ = syscall.Close(socket) })
	reuseErr := syscall.SetsockoptInt(socket, syscall.SOL_SOCKET, syscall.SO_REUSEADDR, 1)
	bindErr := syscall.Bind(socket, &syscall.SockaddrInet4{Addr: [4]byte{127, 0, 0, 1}})
	boundAddress, readErr := syscall.Getsockname(socket)
	if err := cmp.Or(openErr, reuseErr, bindErr, readErr); err != nil {
		return "", err
	}
	return fmt.Sprintf("127.0.0.1:%d", boundAddress.(*syscall.SockaddrInet4).Port), nil
}

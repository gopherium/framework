// SPDX-License-Identifier: Apache-2.0

//go:build linux

package testkit_test

import (
	"errors"
	"net"
	"net/netip"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/gopherium/framework/gonsole/testkit"
)

// exclusiveBindError binds address the way a program that shares no port does and returns why that failed.
func exclusiveBindError(t *testing.T, address string) error {
	t.Helper()
	addrPort := netip.MustParseAddrPort(address)
	socket, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_STREAM|syscall.SOCK_CLOEXEC, 0)
	if err != nil {
		t.Fatalf("opening a socket: %v", err)
	}
	defer func() { _ = syscall.Close(socket) }()
	return syscall.Bind(socket, &syscall.SockaddrInet4{Addr: addrPort.Addr().As4(), Port: int(addrPort.Port())})
}

// openSocketCount returns how many sockets the test program has open.
func openSocketCount(t *testing.T) int {
	t.Helper()
	openFiles, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		t.Fatalf("listing the open files: %v", err)
	}
	socketCount := 0
	for _, openFile := range openFiles {
		target, _ := os.Readlink("/proc/self/fd/" + openFile.Name())
		if strings.HasPrefix(target, "socket:") {
			socketCount++
		}
	}
	return socketCount
}

// startNetworkPoller makes the Go runtime open the files of its network poller.
func startNetworkPoller() {
	time.Sleep(time.Nanosecond)
}

func TestFreeAddrKeepsItsAddressUntilTheTestEnds(t *testing.T) {
	t.Parallel()

	address := testkit.FreeAddr(t)

	if err := exclusiveBindError(t, address); !errors.Is(err, syscall.EADDRINUSE) {
		t.Errorf("another program binding %s got %v, want %v", address, err, syscall.EADDRINUSE)
	}
	conn, err := net.Dial("tcp", address)
	if err == nil {
		_ = conn.Close()
	}
	if !errors.Is(err, syscall.ECONNREFUSED) {
		t.Errorf("dialing %s got %v, want %v while nothing listens", address, err, syscall.ECONNREFUSED)
	}
}

func TestFreeAddrGivesItsAddressBackWhenTheTestEnds(t *testing.T) {
	socketCountBefore := openSocketCount(t)

	t.Run("a test that names its address", func(t *testing.T) { testkit.FreeAddr(t) })

	if socketCountAfter := openSocketCount(t); socketCountAfter > socketCountBefore {
		t.Errorf("%d sockets open after the test, want no more than %d", socketCountAfter, socketCountBefore)
	}
}

func TestFreeAddrFailsTheTestWhenNoSocketOpens(t *testing.T) {
	startNetworkPoller()
	var openFileLimit syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_NOFILE, &openFileLimit); err != nil {
		t.Fatalf("reading the open file limit: %v", err)
	}
	if err := syscall.Setrlimit(syscall.RLIMIT_NOFILE, &syscall.Rlimit{Cur: 0, Max: openFileLimit.Max}); err != nil {
		t.Fatalf("lowering the open file limit: %v", err)
	}
	failureRecorder := &stopper{TB: t}

	isStopped := stopped(func() { testkit.FreeAddr(failureRecorder) })

	if err := syscall.Setrlimit(syscall.RLIMIT_NOFILE, &openFileLimit); err != nil {
		t.Fatalf("restoring the open file limit: %v", err)
	}
	if want := "testkit: reserve a port: too many open files"; !isStopped || failureRecorder.failed != want {
		t.Errorf("FreeAddr stopped the test %t, failed it with %q, want %q", isStopped, failureRecorder.failed, want)
	}
}

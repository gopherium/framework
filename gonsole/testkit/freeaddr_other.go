// SPDX-License-Identifier: Apache-2.0

//go:build !linux

package testkit

import (
	"net"
	"testing"
)

// loopbackAddress returns the loopback address a listener had before it closed.
func loopbackAddress(testing.TB) (string, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	return listener.Addr().String(), listener.Close()
}

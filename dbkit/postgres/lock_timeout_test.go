// SPDX-License-Identifier: Apache-2.0

package postgres_test

import (
	"context"
	"errors"
	"math"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/gopherium/framework/dbkit/postgres"
)

func TestOpenLeavesTheLockTimeoutAloneByDefault(t *testing.T) {
	t.Parallel()

	address := openUnreachable(t)
	h := mustOpen(t, address, openMaxConns)
	if got, ok := h.Pool.Config().ConnConfig.RuntimeParams["lock_timeout"]; ok {
		t.Errorf("lock_timeout = %q, want the server default", got)
	}
	for _, key := range []string{"lock_timeout", "LOCK_TIMEOUT"} {
		h = mustOpen(t, address+"&"+key+"=2s", openMaxConns)
		if got := h.Pool.Config().ConnConfig.RuntimeParams[key]; got != "2s" {
			t.Errorf("%s = %q, want the address setting 2s", key, got)
		}
	}
}

func TestLockTimeoutOverridesTheAddressRegardlessOfCase(t *testing.T) {
	t.Parallel()

	address := openUnreachable(t) + "&LOCK_TIMEOUT=0&application_name=worker"
	h, err := postgres.Open(address, postgres.Options{MaxConns: openMaxConns, LockTimeout: 50 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Close() })
	params := h.Pool.Config().ConnConfig.RuntimeParams
	if _, found := params["LOCK_TIMEOUT"]; found {
		t.Error("the address left a second LOCK_TIMEOUT in the startup parameters")
	}
	if params["lock_timeout"] != "50" || params["application_name"] != "worker" {
		t.Errorf("lock_timeout, application_name = %q, %q, want 50, worker",
			params["lock_timeout"], params["application_name"])
	}
}

func TestOpenChecksLockTimeoutInMilliseconds(t *testing.T) {
	t.Parallel()

	const longest = math.MaxInt32 * time.Millisecond
	for _, wait := range []time.Duration{-1, time.Millisecond - 1, longest + 1} {
		h, err := postgres.Open(openUnreachable(t), postgres.Options{MaxConns: openMaxConns, LockTimeout: wait})
		if err == nil {
			_ = h.Close()
			t.Errorf("Open() accepted LockTimeout %v", wait)
		} else if !strings.Contains(err.Error(), "LockTimeout") {
			t.Errorf("Open() error = %v, want the option name LockTimeout", err)
		}
	}
	for _, wait := range []time.Duration{time.Millisecond, 1500 * time.Microsecond, longest} {
		h, err := postgres.Open(openUnreachable(t)+"&lock_timeout=2s",
			postgres.Options{MaxConns: openMaxConns, LockTimeout: wait})
		if err != nil {
			t.Fatalf("Open() with LockTimeout %v returned %v", wait, err)
		}
		got := h.Pool.Config().ConnConfig.RuntimeParams["lock_timeout"]
		_ = h.Close()
		if want := strconv.FormatInt(wait.Milliseconds(), 10); got != want {
			t.Errorf("lock_timeout = %q, want %q", got, want)
		}
	}
}

func TestLockTimeoutStopsAWaitOnAnotherConnection(t *testing.T) {
	t.Parallel()

	h, err := postgres.Open(openFresh(t), postgres.Options{MaxConns: openSmallestCap, LockTimeout: openShortWait})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Close() })
	classifyMustExec(t, h.DB, classifySchema)
	classifyHoldRow(t, h.DB)

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	_, err = h.Pool.Exec(ctx, "UPDATE classify_locks SET n = n + 1 WHERE id = 1")
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "55P03" {
		t.Errorf("UPDATE error = %v, want PostgreSQL lock timeout (55P03)", err)
	}
}

// SPDX-License-Identifier: Apache-2.0

package postgres_test

import (
	"context"
	"errors"
	"math"
	"net/url"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/gopherium/framework/dbkit"
	"github.com/gopherium/framework/dbkit/postgres"
)

const (
	// longestLockTimeout is the longest lock timeout PostgreSQL accepts.
	longestLockTimeout = math.MaxInt32 * time.Millisecond
	// lockWaitLimit is how long a test waits for the server to end a lock wait.
	lockWaitLimit = 30 * time.Second
)

// mustOpenWithLockTimeout opens address with lockTimeout and closes the handle when the test ends.
func mustOpenWithLockTimeout(t *testing.T, address string, lockTimeout time.Duration) *postgres.Handle {
	t.Helper()
	h, err := postgres.Open(address, postgres.Options{MaxConns: openMaxConns, LockTimeout: lockTimeout})
	if err != nil {
		t.Fatalf("Open() error = %v, want nil", err)
	}
	t.Cleanup(func() {
		if err := h.Close(); err != nil {
			t.Errorf("Close() error = %v, want nil", err)
		}
	})
	return h
}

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

	address := openUnreachable(t) + "&LOCK_TIMEOUT=0&Lock_Timeout=9s&lock_timeout=2s&application_name=worker"

	h := mustOpenWithLockTimeout(t, address, openShortWait)

	params := h.Pool.Config().ConnConfig.RuntimeParams
	for _, key := range []string{"LOCK_TIMEOUT", "Lock_Timeout"} {
		if got, ok := params[key]; ok {
			t.Errorf("%s = %q, want the address setting gone", key, got)
		}
	}
	if params["lock_timeout"] != "50" || params["application_name"] != "worker" {
		t.Errorf("lock_timeout, application_name = %q, %q, want 50, worker",
			params["lock_timeout"], params["application_name"])
	}
}

func TestOpenRejectsALockTimeoutOutOfRange(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		name        string
		lockTimeout time.Duration
		want        string
	}{
		{"below zero", -time.Millisecond, "dbkit: the option LockTimeout must be zero or 1ms or more, got -1ms"},
		{"below a millisecond", time.Millisecond - 1,
			"dbkit: the option LockTimeout must be zero or 1ms or more, got 999.999µs"},
		{"past the longest", longestLockTimeout + 1,
			"dbkit: the option LockTimeout must be 596h31m23.647s or less, got 596h31m23.647000001s"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			h, err := postgres.Open(openUnreachable(t),
				postgres.Options{MaxConns: openMaxConns, LockTimeout: c.lockTimeout})

			if h != nil {
				t.Errorf("Open() returned a handle, want nil")
			}
			if err == nil || err.Error() != c.want {
				t.Errorf("Open() error = %v, want %q", err, c.want)
			}
		})
	}
}

func TestEveryConnectionGetsTheLockTimeoutInWholeMilliseconds(t *testing.T) {
	t.Parallel()

	server, err := url.Parse(openFresh(t))
	if err != nil {
		t.Fatal(err)
	}
	query := server.Query()
	query.Set("LOCK_TIMEOUT", "0")
	query.Set("options", "-c lock_timeout=0")
	server.RawQuery = strings.ReplaceAll(query.Encode(), "+", "%20")
	address := server.String()
	for _, c := range []struct {
		name        string
		lockTimeout time.Duration
		want        string
	}{
		{"the shortest", time.Millisecond, "1"},
		{"a part of a millisecond", 1500 * time.Microsecond, "1"},
		{"the longest", longestLockTimeout, "2147483647"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			h := mustOpenWithLockTimeout(t, address, c.lockTimeout)

			const query = "SELECT setting FROM pg_settings WHERE name = 'lock_timeout'"
			var poolSetting, viewSetting string
			if err := h.Pool.QueryRow(t.Context(), query).Scan(&poolSetting); err != nil {
				t.Fatalf("read lock_timeout from the pool: %v", err)
			}
			if err := h.DB.QueryRowContext(t.Context(), query).Scan(&viewSetting); err != nil {
				t.Fatalf("read lock_timeout from the view: %v", err)
			}
			if poolSetting != c.want || viewSetting != c.want {
				t.Errorf("lock_timeout of the pool, the view = %q, %q, want %q", poolSetting, viewSetting, c.want)
			}
		})
	}
}

func TestLockTimeoutEndsAWaitAsBusy(t *testing.T) {
	t.Parallel()

	h := mustOpenWithLockTimeout(t, openFresh(t), openShortWait)
	classifyMustExec(t, h.DB, classifySchema)
	classifyHoldRow(t, h.DB)
	ctx, cancel := context.WithTimeout(t.Context(), lockWaitLimit)
	defer cancel()

	_, err := h.Pool.Exec(ctx, "UPDATE classify_locks SET n = n + 1 WHERE id = 1")

	if !errors.Is(postgres.Classify(err), dbkit.ErrBusy) {
		t.Errorf("UPDATE error = %v, want one of the class ErrBusy", err)
	}
}

func TestMigrateWaitsForAnotherMigratePastTheLockTimeout(t *testing.T) {
	t.Parallel()

	address := openFresh(t)
	h := mustOpenWithLockTimeout(t, address, openShortWait)
	holder := migrateHoldLock(t, address)
	ran := make(chan error, 1)

	go func() { ran <- postgres.Migrate(t.Context(), h.DB, migrateValid()) }()

	migrateAwaitTry(t, holder, ran)
	if err := holder.Close(t.Context()); err != nil {
		t.Fatalf("release goose's lock: %v", err)
	}
	if err := <-ran; err != nil {
		t.Errorf("Migrate() error = %v, want nil once the lock is free", err)
	}
}

func TestMigrateUndoesAVersionThatReachesTheLockTimeout(t *testing.T) {
	t.Parallel()

	h := mustOpenWithLockTimeout(t, openFresh(t), openShortWait)
	classifyMustExec(t, h.DB, classifySchema)
	classifyHoldRow(t, h.DB)
	migrations := postgres.Migrations{Table: "versions", FS: fstest.MapFS{"1_notes.sql": {Data: []byte(
		"-- +goose Up\nCREATE TABLE notes (id integer);\nALTER TABLE classify_locks ADD COLUMN note integer;\n")}}}
	ctx, cancel := context.WithTimeout(t.Context(), lockWaitLimit)
	defer cancel()

	err := postgres.Migrate(ctx, h.DB, migrations)

	if !errors.Is(postgres.Classify(err), dbkit.ErrBusy) {
		t.Errorf("Migrate() error = %v, want one of the class ErrBusy", err)
	}
	var isUndone bool
	if err := h.DB.QueryRowContext(t.Context(), "SELECT to_regclass('notes') IS NULL").Scan(&isUndone); err != nil {
		t.Fatalf("look for the table notes: %v", err)
	}
	if !isUndone {
		t.Error("the table notes of the stopped version exists, want it undone")
	}
}

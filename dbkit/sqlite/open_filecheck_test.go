// SPDX-License-Identifier: Apache-2.0

package sqlite_test

import (
	"bytes"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/gopherium/framework/dbkit/sqlite"
)

// wantRefusal fails the test unless Open refused with exactly the want error and no handle.
func wantRefusal(t *testing.T, db *sql.DB, err error, want string) {
	t.Helper()

	if err == nil || err.Error() != want {
		t.Errorf("Open() error = %v, want %q", err, want)
	}
	if db != nil {
		t.Errorf("Open() db = %v, want nil", db)
	}
}

// realFolder returns folder with its links resolved, as the folder check names it.
func realFolder(t *testing.T, folder string) string {
	t.Helper()

	resolved, err := filepath.EvalSymlinks(folder)
	if err != nil {
		t.Fatalf("EvalSymlinks() error = %v, want nil", err)
	}
	return resolved
}

// skipUnlessModesApply skips the test when this process writes to a file whose mode forbids it, as root does.
func skipUnlessModesApply(t *testing.T) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "mode")
	if err := os.WriteFile(path, nil, 0o400); err != nil {
		t.Fatalf("WriteFile() error = %v, want nil", err)
	}
	if err := os.WriteFile(path, nil, 0o400); err == nil {
		t.Skip("this process writes to a file and a folder of any mode")
	}
}

// createDatabase makes a database file with one table in folder and returns its path.
func createDatabase(t *testing.T, folder string) string {
	t.Helper()
	path := filepath.Join(folder, "site.db")
	db := mustOpen(t, "sqlite:"+path, testOptions())
	rulesExec(t, db, "CREATE TABLE filecheck_rows (id INTEGER)")
	if err := db.Close(); err != nil {
		t.Fatalf("Close() error = %v, want nil", err)
	}
	return path
}

func TestOpenRefusesAFolder(t *testing.T) {
	t.Parallel()

	folder := t.TempDir()

	db, err := sqlite.Open("sqlite:"+folder, testOptions())

	wantRefusal(t, db, err, "dbkit: the database path "+folder+" is a folder, not a database file")
}

func TestOpenRefusesAReadOnlyFile(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "site.db")
	if err := os.WriteFile(path, nil, 0o444); err != nil {
		t.Fatalf("WriteFile() error = %v, want nil", err)
	}

	db, err := sqlite.Open("sqlite:"+path, testOptions())

	wantRefusal(t, db, err, "dbkit: the database file "+path+" is read only")
}

func TestOpenRefusesAFileInAReadOnlyFolder(t *testing.T) {
	t.Parallel()

	folder := t.TempDir()
	path := filepath.Join(folder, "site.db")
	db := mustOpen(t, "sqlite:"+path, testOptions())
	mustPing(t, db)
	if err := db.Close(); err != nil {
		t.Fatalf("Close() error = %v, want nil", err)
	}
	if err := os.Chmod(folder, 0o555); err != nil {
		t.Fatalf("Chmod() error = %v, want nil", err)
	}
	t.Cleanup(func() { _ = os.Chmod(folder, 0o755) })

	got, err := sqlite.Open("sqlite:"+path, testOptions())

	wantRefusal(t, got, err, "dbkit: the folder "+realFolder(t, folder)+" of the database file "+path+" is read only")
}

func TestOpenRefusesToCreateInAReadOnlyFolder(t *testing.T) {
	t.Parallel()

	folder := t.TempDir()
	path := filepath.Join(folder, "site.db")
	if err := os.Chmod(folder, 0o555); err != nil {
		t.Fatalf("Chmod() error = %v, want nil", err)
	}
	t.Cleanup(func() { _ = os.Chmod(folder, 0o755) })

	db, err := sqlite.Open("sqlite:"+path, testOptions())

	wantRefusal(t, db, err, "dbkit: the folder "+realFolder(t, folder)+" of the database file "+path+" is read only")
	mustNotExist(t, path)
}

func TestOpenAcceptsAnEmptyFile(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "site.db")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v, want nil", err)
	}

	mustPing(t, mustOpen(t, "sqlite:"+path, testOptions()))
}

func TestOpenAcceptsAOneBytePlaceholderFile(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "site.db")
	if err := os.WriteFile(path, []byte{0}, 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v, want nil", err)
	}

	mustPing(t, mustOpen(t, "sqlite:"+path, testOptions()))
}

func TestFirstConnectionNamesAFileThatIsNotADatabase(t *testing.T) {
	t.Parallel()

	headerWithoutPageSize := make([]byte, 4096)
	copy(headerWithoutPageSize, "SQLite format 3\x00")
	cases := []struct {
		// name names the case.
		name string
		// content is what the file at the database path holds.
		content []byte
	}{
		{"a short text", []byte("plain text, not a database")},
		{"a long text", bytes.Repeat([]byte("plain text, not a database\n"), 1000)},
		{"only zero bytes", make([]byte, 4096)},
		{"a header cut after its first text", []byte("SQLite format 3\x00")},
		{"a header with no page size", headerWithoutPageSize},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			address, path := testAddress(t)
			if err := os.WriteFile(path, tc.content, 0o600); err != nil {
				t.Fatalf("WriteFile() error = %v, want nil", err)
			}

			err := mustOpen(t, address, testOptions()).PingContext(t.Context())

			want := "dbkit: open the database file " + path + ": file is not a database (26)"
			if err == nil || err.Error() != want {
				t.Errorf("PingContext() error = %v, want %q", err, want)
			}
			classifyMustCode(t, err, 26)
			if content, readErr := os.ReadFile(path); readErr != nil || !bytes.Equal(content, tc.content) {
				t.Errorf("ReadFile() = %d bytes, %v, want the %d bytes unchanged", len(content), readErr, len(tc.content))
			}
		})
	}
}

func TestSQLiteRepairsADamagedFirstPageFromTheLog(t *testing.T) {
	t.Parallel()

	address, path := testAddress(t)
	db := mustOpen(t, address, testOptions())
	rulesExec(t, db, "CREATE TABLE repaired_rows (id INTEGER)")
	rulesExec(t, db, "INSERT INTO repaired_rows VALUES (1), (2), (3)")
	damagedAddress, damagedPath := testAddress(t)
	for _, suffix := range []string{"", "-wal"} {
		content, err := os.ReadFile(path + suffix)
		if err != nil {
			t.Fatalf("ReadFile() error = %v, want nil", err)
		}
		if suffix == "" {
			clear(content[:100])
		}
		if err := os.WriteFile(damagedPath+suffix, content, 0o600); err != nil {
			t.Fatalf("WriteFile() error = %v, want nil", err)
		}
	}

	damagedDB := mustOpen(t, damagedAddress, testOptions())

	var rowCount int
	err := damagedDB.QueryRowContext(t.Context(), "SELECT count(*) FROM repaired_rows").Scan(&rowCount)
	if err != nil || rowCount != 3 {
		t.Errorf("QueryRowContext() = %d rows, %v, want the 3 rows of the log", rowCount, err)
	}
}

func TestOpenAcceptsAFileItCannotRead(t *testing.T) {
	t.Parallel()

	skipUnlessModesApply(t)
	address, path := testAddress(t)
	if err := os.WriteFile(path, []byte("plain text, not a database"), 0o200); err != nil {
		t.Fatalf("WriteFile() error = %v, want nil", err)
	}

	err := mustOpen(t, address, testOptions()).PingContext(t.Context())

	want := "dbkit: open the database file " + path + ": unable to open database file (14)"
	if err == nil || err.Error() != want {
		t.Errorf("PingContext() error = %v, want %q", err, want)
	}
}

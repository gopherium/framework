// SPDX-License-Identifier: Apache-2.0

package sqlite_test

import (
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

func TestOpenRefusesAFolder(t *testing.T) {
	t.Parallel()

	folder := t.TempDir()

	db, err := sqlite.Open("sqlite:"+folder, testOptions())

	wantRefusal(t, db, err, "dbkit: the database path "+folder+" is a folder, not a database file")
}

func TestOpenRefusesAFileThatIsNotADatabase(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "site.db")
	if err := os.WriteFile(path, []byte("plain text, not a database"), 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v, want nil", err)
	}

	db, err := sqlite.Open("sqlite:"+path, testOptions())

	wantRefusal(t, db, err, "dbkit: the database path "+path+" is not a database file")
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

func TestOpenRefusesATruncatedDatabaseHeader(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "site.db")
	if err := os.WriteFile(path, []byte("SQLite format 3\x00"), 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v, want nil", err)
	}

	db, err := sqlite.Open("sqlite:"+path, testOptions())

	wantRefusal(t, db, err, "dbkit: the database path "+path+" is not a database file")
}

func TestOpenRefusesAHeaderWithNoPageSize(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "site.db")
	content := make([]byte, 4096)
	copy(content, "SQLite format 3\x00")
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v, want nil", err)
	}

	db, err := sqlite.Open("sqlite:"+path, testOptions())

	wantRefusal(t, db, err, "dbkit: the database path "+path+" is not a database file")
}

// SPDX-License-Identifier: Apache-2.0

package sqlite_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/gopherium/framework/dbkit/sqlite"
)

func TestOpenRefusesAFolder(t *testing.T) {
	t.Parallel()

	folder := t.TempDir()

	db, err := sqlite.Open("sqlite:"+folder, testOptions())

	want := "dbkit: the database path " + folder + " is a folder, not a database file"
	if err == nil || err.Error() != want || db != nil {
		t.Errorf("Open() = %v, %v, want nil and %q", db, err, want)
	}
}

func TestOpenRefusesAFileThatIsNotADatabase(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "site.db")
	if err := os.WriteFile(path, []byte("plain text, not a database"), 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v, want nil", err)
	}

	db, err := sqlite.Open("sqlite:"+path, testOptions())

	want := "dbkit: the database path " + path + " is not a database file"
	if err == nil || err.Error() != want || db != nil {
		t.Errorf("Open() = %v, %v, want nil and %q", db, err, want)
	}
}

func TestOpenRefusesAReadOnlyFile(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "site.db")
	if err := os.WriteFile(path, nil, 0o444); err != nil {
		t.Fatalf("WriteFile() error = %v, want nil", err)
	}

	db, err := sqlite.Open("sqlite:"+path, testOptions())

	want := "dbkit: the database file " + path + " is read only"
	if err == nil || err.Error() != want || db != nil {
		t.Errorf("Open() = %v, %v, want nil and %q", db, err, want)
	}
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

	want := "dbkit: the folder " + folder + " of the database file " + path + " is read only"
	if err == nil || err.Error() != want || got != nil {
		t.Errorf("Open() = %v, %v, want nil and %q", got, err, want)
	}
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

	want := "dbkit: the folder " + folder + " of the database file " + path + " is read only"
	if err == nil || err.Error() != want || db != nil {
		t.Errorf("Open() = %v, %v, want nil and %q", db, err, want)
	}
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

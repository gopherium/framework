// SPDX-License-Identifier: Apache-2.0

package sqlite_test

import (
	"bytes"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/gopherium/framework/dbkit/sqlite"
)

// rejectedPath is one database path Open rejects.
type rejectedPath struct {
	// name names the case.
	name string
	// arrange fills folder and returns the database path in it with the error Open returns.
	arrange func(t *testing.T, folder string) (path, want string)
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

// mustRejectOpen fails the test unless db and err, which Open returned, are no handle and the error want.
func mustRejectOpen(t *testing.T, db *sql.DB, err error, want string) {
	t.Helper()
	if err == nil || err.Error() != want {
		t.Errorf("Open() error = %v, want %q", err, want)
	}
	if db != nil {
		t.Errorf("Open() db = %v, want nil", db)
	}
}

// mustChmod sets the mode of path and gives the owner every right back when the test ends.
func mustChmod(t *testing.T, path string, mode fs.FileMode) {
	t.Helper()
	if err := os.Chmod(path, mode); err != nil {
		t.Fatalf("Chmod() error = %v, want nil", err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o700) })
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

// createLink makes a link to target in a new folder and returns its path.
func createLink(t *testing.T, target string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "link.db")
	if err := os.Symlink(target, path); err != nil {
		t.Fatalf("Symlink() error = %v, want nil", err)
	}
	return path
}

// resolvedFolder returns folder with every link in its path resolved.
func resolvedFolder(t *testing.T, folder string) string {
	t.Helper()
	resolvedPath, err := filepath.EvalSymlinks(folder)
	if err != nil {
		t.Fatalf("EvalSymlinks() error = %v, want nil", err)
	}
	return resolvedPath
}

// fileNames returns the names of the files in folder.
func fileNames(t *testing.T, folder string) []string {
	t.Helper()
	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Fatalf("ReadDir() error = %v, want nil", err)
	}
	names := make([]string, len(entries))
	for i, entry := range entries {
		names[i] = entry.Name()
	}
	return names
}

// unwritableFile returns an arrange that makes a database file of mode.
func unwritableFile(mode fs.FileMode) func(*testing.T, string) (string, string) {
	return func(t *testing.T, folder string) (string, string) {
		t.Helper()
		path := createDatabase(t, folder)
		mustChmod(t, path, mode)
		return path, "dbkit: this process cannot write the database file " + path + ": permission denied"
	}
}

// unwritableFolder returns an arrange that makes a database file and a file per suffix in a folder nobody may write.
func unwritableFolder(suffixes ...string) func(*testing.T, string) (string, string) {
	return func(t *testing.T, folder string) (string, string) {
		t.Helper()
		path := createDatabase(t, folder)
		for _, suffix := range suffixes {
			if err := os.WriteFile(path+suffix, nil, 0o600); err != nil {
				t.Fatalf("WriteFile() error = %v, want nil", err)
			}
		}
		mustChmod(t, folder, 0o500)
		return path, unwritableFolderError(resolvedFolder(t, folder), path)
	}
}

// unwritableFolderError returns the error of Open for the database file at path when it cannot write folder.
func unwritableFolderError(folder, path string) string {
	return "dbkit: this process cannot write the folder " + folder + " of the database file " + path +
		": permission denied"
}

func TestOpenRejectsAFolder(t *testing.T) {
	t.Parallel()

	folder := t.TempDir()
	for _, path := range []string{folder, createLink(t, folder)} {
		db, err := sqlite.Open("sqlite:"+path, testOptions())

		mustRejectOpen(t, db, err, "dbkit: the database path "+path+" is a folder, not a database file")
	}
}

func TestOpenRejectsAPathItCannotWrite(t *testing.T) {
	t.Parallel()

	skipUnlessModesApply(t)
	cases := []rejectedPath{
		{"a file nobody may write", unwritableFile(0o444)},
		{"a file only others may write", unwritableFile(0o466)},
		{"a link to a file nobody may write", func(t *testing.T, folder string) (string, string) {
			t.Helper()
			target, _ := unwritableFile(0o444)(t, folder)
			path := createLink(t, target)
			return path, "dbkit: this process cannot write the database file " + path + ": permission denied"
		}},
		{"a folder without the logs", unwritableFolder()},
		{"a folder with only the write-ahead log", unwritableFolder("-wal")},
		{"a folder with only the shared memory file", unwritableFolder("-shm")},
		{"a new file", func(t *testing.T, folder string) (string, string) {
			t.Helper()
			mustChmod(t, folder, 0o500)
			path := filepath.Join(folder, "site.db")
			return path, unwritableFolderError(folder, path)
		}},
		{"a link to a file in another folder", func(t *testing.T, folder string) (string, string) {
			t.Helper()
			target := t.TempDir()
			path := filepath.Join(folder, "link.db")
			if err := os.Symlink(createDatabase(t, target), path); err != nil {
				t.Fatalf("Symlink() error = %v, want nil", err)
			}
			mustChmod(t, target, 0o500)
			return path, unwritableFolderError(resolvedFolder(t, target), path)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			folder := t.TempDir()
			path, want := tc.arrange(t, folder)
			namesBefore := fileNames(t, folder)

			db, err := sqlite.Open("sqlite:"+path, testOptions())

			mustRejectOpen(t, db, err, want)
			if !errors.Is(err, fs.ErrPermission) {
				t.Errorf("Open() error = %v, want a match of fs.ErrPermission", err)
			}
			if namesAfter := fileNames(t, folder); !slices.Equal(namesAfter, namesBefore) {
				t.Errorf("files after Open() = %q, want %q", namesAfter, namesBefore)
			}
		})
	}
}

func TestOpenAcceptsAFolderItCannotWriteWithBothLogs(t *testing.T) {
	t.Parallel()

	folder := t.TempDir()
	path := filepath.Join(folder, "site.db")
	firstDB := mustOpen(t, "sqlite:"+path, testOptions())
	rulesExec(t, firstDB, "CREATE TABLE filecheck_rows (id INTEGER)")
	link := createLink(t, path)
	mustChmod(t, folder, 0o500)

	for _, address := range []string{"sqlite:" + path, "sqlite:" + link} {
		rulesExec(t, mustOpen(t, address, testOptions()), "INSERT INTO filecheck_rows VALUES (1)")
	}
}

func TestOpenAcceptsALinkInAFolderItCannotWrite(t *testing.T) {
	t.Parallel()

	folder := t.TempDir()
	link := filepath.Join(folder, "link.db")
	if err := os.Symlink(createDatabase(t, t.TempDir()), link); err != nil {
		t.Fatalf("Symlink() error = %v, want nil", err)
	}
	mustChmod(t, folder, 0o500)

	rulesExec(t, mustOpen(t, "sqlite:"+link, testOptions()), "INSERT INTO filecheck_rows VALUES (1)")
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

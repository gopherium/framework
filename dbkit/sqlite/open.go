// SPDX-License-Identifier: Apache-2.0

package sqlite

import (
	"bytes"
	"database/sql"
	"database/sql/driver"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	modernc "modernc.org/sqlite"

	"github.com/gopherium/framework/dbkit"
)

const (
	// maxFunctionName is the longest function name SQLite registers, in bytes.
	maxFunctionName = 255
	// maxFunctionArgs is the most arguments a function SQLite registers takes.
	maxFunctionArgs = 1000
)

// errRelativePath refuses a relative path when no base folder is set.
var errRelativePath = errors.New("dbkit: a relative SQLite path needs the option BaseFolder")

// ofdOnce switches SQLite to OFD locks once per process and keeps the error that then fails every Open.
var ofdOnce = sync.OnceValue(func() error {
	_, err := modernc.OFDLocking(true)
	return ofdError(err)
})

var (
	// driversMu guards drivers.
	driversMu sync.Mutex
	// drivers holds the one driver value of each function list, the nil list included.
	drivers = map[*dbkit.FunctionList]*modernc.Driver{}
)

// Open returns a handle on the SQLite file of address with every connection rule on, and connects to nothing.
func Open(address string, opts Options) (*sql.DB, error) {
	if err := opts.check(); err != nil {
		return nil, err
	}
	path, err := dbkit.SQLitePath(address)
	if err != nil {
		return nil, err
	}
	if path, err = resolve(path, opts.BaseFolder); err != nil {
		return nil, err
	}
	if err := checkPlace(path); err != nil {
		return nil, err
	}
	if err := checkFile(path, opts.Create); err != nil {
		return nil, err
	}
	if err := ofdOnce(); err != nil {
		return nil, err
	}
	drv, err := driverFor(opts.Functions)
	if err != nil {
		return nil, err
	}
	db := sql.OpenDB(newConnector(drv, path, opts))
	db.SetMaxOpenConns(opts.MaxConns)
	db.SetMaxIdleConns(opts.MaxConns)
	return db, nil
}

// connectionString returns the driver's name of the file at path with every rule of opts.
func connectionString(path string, opts Options) string {
	name := fmt.Sprintf("%s?_txlock=immediate&_defensive=1&_busy_timeout=%d&_journal_mode=WAL&_foreign_keys=1"+
		"&_synchronous=%s&_time_integer_format=unix_micro&_pragma=temp_store(MEMORY)&_pragma=cache_size(-%d)",
		path, opts.BusyPoll.Milliseconds(), opts.Synchronous.pragma(), opts.CacheSize)
	if opts.JournalSizeLimit != nil {
		name += fmt.Sprintf("&_pragma=journal_size_limit(%d)", *opts.JournalSizeLimit)
	}
	return name
}

// driverFor returns the one driver value of list, built with every function of list registered on first use.
func driverFor(list *dbkit.FunctionList) (*modernc.Driver, error) {
	driversMu.Lock()
	defer driversMu.Unlock()
	if drv, ok := drivers[list]; ok {
		return drv, nil
	}
	fns := list.All()
	if err := checkFunctions(fns); err != nil {
		return nil, err
	}
	drv := &modernc.Driver{}
	for _, fn := range fns {
		drv.MustRegisterFunction(fn.Name, &modernc.FunctionImpl{
			NArgs:         int32(fn.Args),
			Deterministic: fn.Deterministic,
			Scalar: func(_ *modernc.FunctionContext, args []driver.Value) (driver.Value, error) {
				return callFunction(fn, args)
			},
			VolatileArgs: true,
		})
	}
	drivers[list] = drv
	return drv, nil
}

// callFunction returns the result of fn on copied arguments, a time.Time as microseconds and a panic as an error.
func callFunction(fn dbkit.Function, args []driver.Value) (v driver.Value, err error) {
	defer func() {
		if r := recover(); r != nil {
			v, err = nil, fmt.Errorf("dbkit: function %q panicked: %v", fn.Name, r)
		}
	}()
	v, err = fn.Call(cloneArgs(args))
	if err != nil {
		return nil, err
	}
	if t, ok := v.(time.Time); ok {
		return dbkit.Time{Time: t}.Value()
	}
	return v, nil
}

// cloneArgs replaces each string and []byte of args with a copy and returns args.
func cloneArgs(args []driver.Value) []driver.Value {
	for i, arg := range args {
		switch a := arg.(type) {
		case string:
			args[i] = strings.Clone(a)
		case []byte:
			args[i] = bytes.Clone(a)
		}
	}
	return args
}

// checkFunctions returns the error for the first function SQLite cannot register.
func checkFunctions(fns []dbkit.Function) error {
	for i, fn := range fns {
		if strings.ContainsRune(fn.Name, 0) {
			return fmt.Errorf("dbkit: function %d has a name holding a NUL byte", i)
		}
		if len(fn.Name) > maxFunctionName {
			return fmt.Errorf("dbkit: function %d has a name of %d bytes, SQLite takes at most %d",
				i, len(fn.Name), maxFunctionName)
		}
		if fn.Args > maxFunctionArgs {
			return fmt.Errorf("dbkit: function %q takes %d arguments, SQLite takes at most %d",
				fn.Name, fn.Args, maxFunctionArgs)
		}
	}
	return nil
}

// ofdError returns nil for an answer of OFDLocking that leaves SQLite safe, and the error that fails Open otherwise.
func ofdError(err error) error {
	if err == nil || errors.Is(err, modernc.ErrOFDLockingUnavailable) {
		return nil
	}
	return fmt.Errorf("dbkit: SQLite locked a database file before Open could switch on OFD locks: %w", err)
}

// resolve returns path made absolute against base, or an error for a relative path with no base.
func resolve(path, base string) (string, error) {
	if filepath.IsAbs(path) {
		return filepath.Clean(path), nil
	}
	if base == "" {
		return "", errRelativePath
	}
	return filepath.Join(base, path), nil
}

// checkPlace returns the error for a link to a missing file, or for a database file or folder on a network file system.
func checkPlace(path string) error {
	resolved, err := filepath.EvalSymlinks(path)
	if err == nil {
		if err := checkFolder(filepath.Dir(resolved)); err != nil {
			return err
		}
		return checkFolder(resolved)
	}
	if errors.Is(err, fs.ErrNotExist) && isLink(os.Lstat(path)) {
		return fmt.Errorf("dbkit: the database path %s is a link to a missing file", path)
	}
	return checkFolder(filepath.Dir(path))
}

// isLink reports whether info, which os.Lstat answered with lstatErr, describes a symbolic link.
func isLink(info fs.FileInfo, lstatErr error) bool {
	return lstatErr == nil && info.Mode()&fs.ModeSymlink != 0
}

// missingFileError reports a database file that is missing without Create.
type missingFileError struct {
	path string
}

// Error returns the path of the missing file and the advice to pass Create.
func (e *missingFileError) Error() string {
	return fmt.Sprintf("dbkit: the database file %s does not exist, pass Create to make it", e.path)
}

// Unwrap returns fs.ErrNotExist.
func (e *missingFileError) Unwrap() error {
	return fs.ErrNotExist
}

// databaseHeader is the text every SQLite database file starts with.
const databaseHeader = "SQLite format 3\x00"

// databaseHeaderSize is the size in bytes of the header that starts a database file.
const databaseHeaderSize = 100

// checkFile returns the error for a database file SQLite cannot use, or for one missing without create.
func checkFile(path string, create bool) error {
	info, err := os.Stat(path)
	switch {
	case err == nil:
		return checkUsable(path, info)
	case create && errors.Is(err, fs.ErrNotExist):
		return checkFolderReadOnly(path)
	case errors.Is(err, fs.ErrNotExist):
		return &missingFileError{path: path}
	default:
		return fmt.Errorf("dbkit: check the database file: %w", err)
	}
}

// checkUsable returns the error for an existing path SQLite cannot use as its database file.
func checkUsable(path string, info fs.FileInfo) error {
	if info.IsDir() {
		return fmt.Errorf("dbkit: the database path %s is a folder, not a database file", path)
	}
	if err := checkHeader(path, info.Size()); err != nil {
		return err
	}
	if info.Mode().Perm()&0o222 == 0 || !writable(path) {
		return fmt.Errorf("dbkit: the database file %s is read only", path)
	}
	return checkFolderReadOnly(path)
}

// checkHeader returns the error for a file whose first bytes are not the header of a database file.
func checkHeader(path string, size int64) error {
	if size == 0 {
		return nil
	}
	head, err := readHeader(path)
	if err != nil {
		return err
	}
	switch {
	case len(head) == 0:
		return nil // the file emptied after it was sized; an empty file opens as a new database
	case len(head) == 1 && head[0] == 0:
		return nil // the placeholder SQLite leaves on a file system that cannot hold an empty file
	case !headerIsDatabase(head):
		return fmt.Errorf("dbkit: the database path %s is not a database file", path)
	}
	return nil
}

// readHeader returns the first bytes of the file at path, up to a full database header.
func readHeader(path string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("dbkit: check the database file: %w", err)
	}
	defer func() { _ = file.Close() }()
	head := make([]byte, databaseHeaderSize)
	read, err := io.ReadFull(file, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, fmt.Errorf("dbkit: check the database file: %w", err)
	}
	return head[:read], nil
}

// headerIsDatabase reports whether head holds a complete database header.
func headerIsDatabase(head []byte) bool {
	return len(head) >= databaseHeaderSize &&
		string(head[:len(databaseHeader)]) == databaseHeader &&
		validPageSize(head)
}

// validPageSize reports whether the page size the header names is one SQLite writes.
func validPageSize(head []byte) bool {
	size := int(binary.BigEndian.Uint16(head[16:18]))
	if size == 1 {
		size = 65536
	}
	return size >= 512 && size <= 65536 && size&(size-1) == 0
}

// checkFolderReadOnly returns the error for a database file whose folder is read only.
func checkFolderReadOnly(path string) error {
	folder := filepath.Dir(path)
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		folder = filepath.Dir(resolved)
	} else if resolved, err := filepath.EvalSymlinks(folder); err == nil {
		folder = resolved
	}
	info, err := os.Stat(folder)
	if err != nil {
		return fmt.Errorf("dbkit: check the database file: %w", err)
	}
	if info.Mode().Perm()&0o222 == 0 || !writable(folder) {
		return fmt.Errorf("dbkit: the folder %s of the database file %s is read only", folder, path)
	}
	return nil
}

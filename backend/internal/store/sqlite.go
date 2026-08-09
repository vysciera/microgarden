package store

/*
#cgo LDFLAGS: -lsqlite3
#include <stdlib.h>
#include <sqlite3.h>

static int bind_text_transient(sqlite3_stmt *stmt, int index, const char *text, int length) {
	return sqlite3_bind_text(stmt, index, text, length, SQLITE_TRANSIENT);
}
*/
import "C"

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unsafe"
)

type sqliteDB struct {
	db   *C.sqlite3
	path string
}

type sqliteRow struct {
	stmt *C.sqlite3_stmt
}

func openSQLite(path string) (*sqliteDB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create database directory: %w", err)
	}
	cpath := C.CString(path)
	defer C.free(unsafe.Pointer(cpath))
	var db *C.sqlite3
	flags := C.int(C.SQLITE_OPEN_READWRITE | C.SQLITE_OPEN_CREATE | C.SQLITE_OPEN_FULLMUTEX)
	if rc := C.sqlite3_open_v2(cpath, &db, flags, nil); rc != C.SQLITE_OK {
		message := "open sqlite database"
		if db != nil {
			message = C.GoString(C.sqlite3_errmsg(db))
			C.sqlite3_close_v2(db)
		}
		return nil, fmt.Errorf("open sqlite database: %s", message)
	}
	state := &sqliteDB{db: db, path: path}
	if err := os.Chmod(path, 0o600); err != nil {
		_ = state.close()
		return nil, fmt.Errorf("secure sqlite database: %w", err)
	}
	for _, statement := range []string{
		"PRAGMA journal_mode=WAL",
		"PRAGMA foreign_keys=ON",
		"PRAGMA synchronous=FULL",
		"PRAGMA busy_timeout=5000",
	} {
		if _, err := state.exec(statement); err != nil {
			_ = state.close()
			return nil, err
		}
	}
	return state, nil
}

func (s *sqliteDB) prepare(query string) (*C.sqlite3_stmt, error) {
	cquery := C.CString(query)
	defer C.free(unsafe.Pointer(cquery))
	var stmt *C.sqlite3_stmt
	if rc := C.sqlite3_prepare_v2(s.db, cquery, -1, &stmt, nil); rc != C.SQLITE_OK {
		return nil, fmt.Errorf("prepare sqlite statement: %s", C.GoString(C.sqlite3_errmsg(s.db)))
	}
	return stmt, nil
}

func bind(stmt *C.sqlite3_stmt, index int, value any) error {
	var rc C.int
	switch typed := value.(type) {
	case nil:
		rc = C.sqlite3_bind_null(stmt, C.int(index))
	case string:
		text := C.CString(typed)
		defer C.free(unsafe.Pointer(text))
		rc = C.bind_text_transient(stmt, C.int(index), text, C.int(len(typed)))
	case int:
		rc = C.sqlite3_bind_int64(stmt, C.int(index), C.sqlite3_int64(typed))
	case int64:
		rc = C.sqlite3_bind_int64(stmt, C.int(index), C.sqlite3_int64(typed))
	case bool:
		if typed {
			rc = C.sqlite3_bind_int(stmt, C.int(index), 1)
		} else {
			rc = C.sqlite3_bind_int(stmt, C.int(index), 0)
		}
	default:
		return fmt.Errorf("unsupported sqlite bind type %T", value)
	}
	if rc != C.SQLITE_OK {
		return errors.New("bind sqlite value")
	}
	return nil
}

func bindAll(stmt *C.sqlite3_stmt, args []any) error {
	for i, arg := range args {
		if err := bind(stmt, i+1, arg); err != nil {
			return err
		}
	}
	return nil
}

func (s *sqliteDB) exec(query string, args ...any) (int64, error) {
	stmt, err := s.prepare(query)
	if err != nil {
		return 0, err
	}
	defer C.sqlite3_finalize(stmt)
	if err := bindAll(stmt, args); err != nil {
		return 0, err
	}
	for {
		switch rc := C.sqlite3_step(stmt); rc {
		case C.SQLITE_ROW:
			continue
		case C.SQLITE_DONE:
			return int64(C.sqlite3_changes(s.db)), nil
		default:
			return 0, fmt.Errorf("sqlite statement failed: %s", C.GoString(C.sqlite3_errmsg(s.db)))
		}
	}
}

func (s *sqliteDB) query(query string, args []any, each func(sqliteRow) error) error {
	stmt, err := s.prepare(query)
	if err != nil {
		return err
	}
	defer C.sqlite3_finalize(stmt)
	if err := bindAll(stmt, args); err != nil {
		return err
	}
	for {
		switch rc := C.sqlite3_step(stmt); rc {
		case C.SQLITE_ROW:
			if err := each(sqliteRow{stmt: stmt}); err != nil {
				return err
			}
		case C.SQLITE_DONE:
			return nil
		default:
			return fmt.Errorf("sqlite query failed: %s", C.GoString(C.sqlite3_errmsg(s.db)))
		}
	}
}

func (r sqliteRow) text(index int) string {
	value := C.sqlite3_column_text(r.stmt, C.int(index))
	if value == nil {
		return ""
	}
	return C.GoString((*C.char)(unsafe.Pointer(value)))
}

func (r sqliteRow) int64(index int) int64 {
	return int64(C.sqlite3_column_int64(r.stmt, C.int(index)))
}

func (r sqliteRow) bool(index int) bool {
	return C.sqlite3_column_int(r.stmt, C.int(index)) != 0
}

func (r sqliteRow) isNull(index int) bool {
	return C.sqlite3_column_type(r.stmt, C.int(index)) == C.SQLITE_NULL
}

func (s *sqliteDB) quickCheck() error {
	var result string
	if err := s.query("PRAGMA quick_check", nil, func(row sqliteRow) error {
		result = strings.TrimSpace(row.text(0))
		return nil
	}); err != nil {
		return err
	}
	if result != "ok" {
		return fmt.Errorf("sqlite integrity check failed: %s", result)
	}
	return nil
}

func (s *sqliteDB) backup(destination string) error {
	if destination == "" {
		return errors.New("backup destination is required")
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0o700); err != nil {
		return fmt.Errorf("create backup directory: %w", err)
	}
	cdestination := C.CString(destination)
	defer C.free(unsafe.Pointer(cdestination))
	var target *C.sqlite3
	if rc := C.sqlite3_open_v2(cdestination, &target, C.int(C.SQLITE_OPEN_READWRITE|C.SQLITE_OPEN_CREATE), nil); rc != C.SQLITE_OK {
		if target != nil {
			C.sqlite3_close_v2(target)
		}
		return errors.New("open sqlite backup destination")
	}
	defer C.sqlite3_close_v2(target)
	main := C.CString("main")
	defer C.free(unsafe.Pointer(main))
	backup := C.sqlite3_backup_init(target, main, s.db, main)
	if backup == nil {
		return fmt.Errorf("initialize sqlite backup: %s", C.GoString(C.sqlite3_errmsg(target)))
	}
	rc := C.sqlite3_backup_step(backup, -1)
	finish := C.sqlite3_backup_finish(backup)
	if rc != C.SQLITE_DONE || finish != C.SQLITE_OK {
		return fmt.Errorf("write sqlite backup: %s", C.GoString(C.sqlite3_errmsg(target)))
	}
	return os.Chmod(destination, 0o600)
}

func (s *sqliteDB) close() error {
	if s == nil || s.db == nil {
		return nil
	}
	if rc := C.sqlite3_close_v2(s.db); rc != C.SQLITE_OK {
		return fmt.Errorf("close sqlite database: %s", C.GoString(C.sqlite3_errmsg(s.db)))
	}
	s.db = nil
	return nil
}

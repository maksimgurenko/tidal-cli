package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"syscall"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// ErrBusy indicates contention for the profile or SQLite (BUSY, exit 1).
var ErrBusy = errors.New("BUSY: local profile is in use")

// Profile owns one exclusive directory lock. Share it across session and
// state operations, closing before output or prompting. Reopen to decide.
type Profile struct {
	dir *os.File
	db  *sql.DB
}

func stateDir() (string, error) {
	base := os.Getenv("XDG_STATE_HOME")
	if !filepath.IsAbs(base) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		if !filepath.IsAbs(home) {
			return "", errors.New("expected an absolute home directory")
		}
		base = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(base, "tidal-cli"), nil
}

// Open acquires the lock without waiting and migrates the database.
// Call after consuming any piped input. The caller must Close on success.
func Open(ctx context.Context) (*Profile, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	dir, err := stateDir()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	lock, err := os.OpenFile(dir, os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	p := &Profile{dir: lock}
	if err := p.initialize(ctx); err != nil {
		return nil, errors.Join(err, p.Close())
	}
	return p, nil
}

func (p *Profile) initialize(ctx context.Context) error {
	if err := syscall.Flock(int(p.dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return ErrBusy
		}
		return err
	}
	if err := p.dir.Chmod(0700); err != nil {
		return err
	}
	path := filepath.Join(p.dir.Name(), "state.db")
	if err := privateFile(path); err != nil {
		return err
	}

	// BEGIN IMMEDIATE checks for an external writer even on a current schema.
	u := url.URL{Scheme: "file", Path: path, RawQuery: "mode=rw&_txlock=immediate&_pragma=busy_timeout(0)&_pragma=foreign_keys(1)"}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return err
	}
	p.db = db
	db.SetMaxOpenConns(1)
	if err := p.migrate(ctx, migrations); err != nil {
		return err
	}
	return p.recoverReports(ctx)
}

func privateFile(path string) error {
	// Closing another fd for this inode can drop SQLite's POSIX locks in
	// this process. Only open the file ourselves when creating it.
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
		if err != nil {
			return err
		}
		return errors.Join(f.Chmod(0600), f.Close())
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Sys().(*syscall.Stat_t).Nlink != 1 {
		return errors.New("expected a private regular database file")
	}
	if info.Mode().Perm() == 0600 {
		return nil
	}
	return os.Chmod(path, 0600)
}

// Close closes SQLite before releasing the profile lock.
func (p *Profile) Close() error {
	var err error
	if p.db != nil {
		err = p.db.Close()
	}
	return errors.Join(err, p.dir.Close())
}

// atomic is for local SQL only. No HTTP requests or nested transactions.
func (p *Profile) atomic(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return storageError(err)
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return storageError(err)
	}
	return storageError(tx.Commit())
}

func storageError(err error) error {
	var e *sqlite.Error
	if errors.As(err, &e) {
		switch e.Code() & 0xff { // include extended SQLite result codes
		case sqlite3.SQLITE_BUSY, sqlite3.SQLITE_LOCKED:
			return ErrBusy
		}
	}
	return err
}

// Append migrations in order. The schema version advances in the same
// transaction as the schema changes.
var migrations = []string{
	`CREATE TABLE app_settings (
		id INTEGER PRIMARY KEY CHECK (id = 1),
		client_id TEXT NOT NULL,
		country TEXT NOT NULL,
		redirect TEXT
	) STRICT`,
	`CREATE TABLE personal_session (
		id INTEGER PRIMARY KEY CHECK (id = 1) REFERENCES app_settings(id),
		account_id TEXT NOT NULL CHECK(account_id <> ''),
		country TEXT NOT NULL CHECK(length(country) = 2),
		grants TEXT NOT NULL CHECK(grants <> '')
	) STRICT`,
	proposalSchema,
	rulesMigration,
	reportsMigration,
}

func (p *Profile) migrate(ctx context.Context, steps []string) error {
	return p.atomic(ctx, func(tx *sql.Tx) error {
		var version int
		if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
			return err
		}
		if version < 0 || version > len(steps) {
			return fmt.Errorf("unsupported profile version %d", version)
		}
		for _, step := range steps[version:] {
			if _, err := tx.ExecContext(ctx, step); err != nil {
				return err
			}
		}
		if version == len(steps) {
			return nil
		}
		_, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", len(steps)))
		return err
	})
}

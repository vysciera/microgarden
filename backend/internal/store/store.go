package store

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

var (
	ErrNotFound      = errors.New("not found")
	ErrUsernameTaken = errors.New("username taken")
	ErrSlugTaken     = errors.New("slug taken")
	ErrDomainTaken   = errors.New("domain taken")
	ErrVersionTaken  = errors.New("release version taken")
	ErrSetupClosed   = errors.New("initial setup is closed")
	ErrActiveRelease = errors.New("release is active")
	ErrPrimaryDomain = errors.New("primary domain cannot be removed")
	ErrRuntimeLocked = errors.New("runtime type cannot change after releases exist")
)

var slugPattern = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

const schemaVersion = 4

type Store struct {
	mu   sync.RWMutex
	path string
	db   *sqliteDB
}

func Open(path string) (*Store, error) {
	path = filepath.Clean(path)
	db, err := openSQLite(path)
	if err != nil {
		return nil, err
	}
	s := &Store{path: path, db: db}
	if err := s.migrate(); err != nil {
		_ = db.close()
		return nil, err
	}
	return s, nil
}

func (s *Store) migrate() error {
	statements := []string{
		`CREATE TABLE IF NOT EXISTS schema_migrations (
			version INTEGER PRIMARY KEY,
			applied_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS users (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			username TEXT NOT NULL COLLATE NOCASE UNIQUE,
			password_hash TEXT NOT NULL,
			recovery_key_hash TEXT NOT NULL DEFAULT '',
			session_version INTEGER NOT NULL DEFAULT 1,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS applications (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			slug TEXT NOT NULL COLLATE NOCASE UNIQUE,
			description TEXT NOT NULL DEFAULT '',
			runtime_type TEXT NOT NULL CHECK(runtime_type IN ('static','container')),
			persistent_path TEXT NOT NULL DEFAULT '/data',
			health_path TEXT NOT NULL DEFAULT '',
			health_timeout_seconds INTEGER NOT NULL DEFAULT 30,
			desired_state TEXT NOT NULL CHECK(desired_state IN ('stopped','running')),
			visibility TEXT NOT NULL CHECK(visibility IN ('public','unlisted','private')),
			active_release_id TEXT,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS domains (
			id TEXT PRIMARY KEY,
			application_id TEXT NOT NULL REFERENCES applications(id) ON DELETE CASCADE,
			hostname TEXT NOT NULL COLLATE NOCASE UNIQUE,
			primary_flag INTEGER NOT NULL DEFAULT 0,
			enabled INTEGER NOT NULL DEFAULT 1,
			created_at TEXT NOT NULL
		)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS one_primary_domain_per_application
			ON domains(application_id) WHERE primary_flag = 1`,
		`CREATE TABLE IF NOT EXISTS releases (
			id TEXT PRIMARY KEY,
			application_id TEXT NOT NULL REFERENCES applications(id) ON DELETE CASCADE,
			version TEXT NOT NULL,
			kind TEXT NOT NULL CHECK(kind IN ('static','container')),
			image_ref TEXT NOT NULL DEFAULT '',
			artifact_path TEXT NOT NULL DEFAULT '',
			digest TEXT NOT NULL DEFAULT '',
			notes TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL,
			UNIQUE(application_id, version)
		)`,
		`CREATE INDEX IF NOT EXISTS releases_application_created_idx
			ON releases(application_id, created_at DESC)`,
		`CREATE TABLE IF NOT EXISTS application_config (
			id TEXT PRIMARY KEY,
			application_id TEXT NOT NULL REFERENCES applications(id) ON DELETE CASCADE,
			name TEXT NOT NULL COLLATE NOCASE,
			kind TEXT NOT NULL CHECK(kind IN ('variable','secret','secret_file')),
			value TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL,
			UNIQUE(application_id, name)
		)`,
		`CREATE INDEX IF NOT EXISTS application_config_application_idx ON application_config(application_id, lower(name))`,
		`CREATE TABLE IF NOT EXISTS deployment_events (
			id TEXT PRIMARY KEY,
			application_id TEXT NOT NULL REFERENCES applications(id) ON DELETE CASCADE,
			action TEXT NOT NULL,
			status TEXT NOT NULL,
			release_id TEXT NOT NULL DEFAULT '',
			previous_release_id TEXT NOT NULL DEFAULT '',
			snapshot_id TEXT NOT NULL DEFAULT '',
			config_hash TEXT NOT NULL DEFAULT '',
			previous_config_hash TEXT NOT NULL DEFAULT '',
			container_id TEXT NOT NULL DEFAULT '',
			message TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS deployment_events_application_created_idx ON deployment_events(application_id, created_at DESC)`,
		`INSERT OR IGNORE INTO schema_migrations(version, applied_at) VALUES (1, CURRENT_TIMESTAMP)`,
		`INSERT OR IGNORE INTO schema_migrations(version, applied_at) VALUES (2, CURRENT_TIMESTAMP)`,
	}
	for _, statement := range statements {
		if _, err := s.db.exec(statement); err != nil {
			return err
		}
	}
	if _, err := s.db.exec(`ALTER TABLE applications ADD COLUMN persistent_path TEXT NOT NULL DEFAULT '/data'`); err != nil &&
		!strings.Contains(strings.ToLower(err.Error()), "duplicate column name") {
		return err
	}
	if _, err := s.db.exec(`INSERT OR IGNORE INTO schema_migrations(version, applied_at) VALUES (3, CURRENT_TIMESTAMP)`); err != nil {
		return err
	}
	for _, statement := range []string{
		`ALTER TABLE applications ADD COLUMN health_path TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE applications ADD COLUMN health_timeout_seconds INTEGER NOT NULL DEFAULT 30`,
	} {
		if _, err := s.db.exec(statement); err != nil && !strings.Contains(strings.ToLower(err.Error()), "duplicate column name") {
			return err
		}
	}
	if _, err := s.db.exec(`INSERT OR IGNORE INTO schema_migrations(version, applied_at) VALUES (4, CURRENT_TIMESTAMP)`); err != nil {
		return err
	}
	return nil
}

func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.db.close()
}

func (s *Store) DatabasePath() string { return s.path }

func (s *Store) IntegrityCheck() error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.db.quickCheck()
}

func (s *Store) Backup(destination string) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.db.backup(destination)
}

func (s *Store) SchemaVersion() int { return schemaVersion }

func newID(prefix string) string {
	buf := make([]byte, 12)
	if _, err := rand.Read(buf); err != nil {
		panic("crypto/rand unavailable: " + err.Error())
	}
	return prefix + hex.EncodeToString(buf)
}

func nowString() string { return time.Now().UTC().Format(time.RFC3339Nano) }

func parseTime(value string) time.Time {
	parsed, _ := time.Parse(time.RFC3339Nano, value)
	return parsed
}

func ValidateSlug(slug string) error {
	if len(slug) < 2 || len(slug) > 64 || !slugPattern.MatchString(slug) {
		return errors.New("slug must be 2–64 lowercase letters, numbers, or hyphen-separated words")
	}
	return nil
}

func NormalizeHostname(hostname string) (string, error) {
	hostname = strings.ToLower(strings.TrimSpace(strings.TrimSuffix(hostname, ".")))
	if hostname == "" || len(hostname) > 253 || strings.ContainsAny(hostname, "/:?# ") {
		return "", errors.New("hostname must be a valid DNS hostname without a scheme or path")
	}
	if net.ParseIP(hostname) != nil || !strings.Contains(hostname, ".") {
		return "", errors.New("hostname must be a fully-qualified DNS hostname")
	}
	for _, label := range strings.Split(hostname, ".") {
		if len(label) < 1 || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return "", errors.New("hostname contains an invalid DNS label")
		}
		for _, r := range label {
			if !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-') {
				return "", errors.New("hostname contains an invalid DNS label")
			}
		}
	}
	return hostname, nil
}

func NormalizePersistentPath(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "/data", nil
	}
	if strings.IndexByte(value, 0) >= 0 || strings.ContainsAny(value, "\r\n\t") || !strings.HasPrefix(value, "/") {
		return "", errors.New("persistent path must be an absolute Linux container path")
	}
	cleaned := path.Clean(value)
	if cleaned == "." || cleaned == "/" || len(cleaned) > 240 {
		return "", errors.New("persistent path must point to a dedicated application data directory")
	}
	blocked := []string{"/proc", "/sys", "/dev", "/run", "/etc", "/usr", "/bin", "/sbin", "/lib", "/lib64", "/boot", "/tmp"}
	for _, prefix := range blocked {
		if cleaned == prefix || strings.HasPrefix(cleaned, prefix+"/") {
			return "", fmt.Errorf("persistent path %q overlaps a reserved container path", cleaned)
		}
	}
	return cleaned, nil
}

func NormalizeHealthPath(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", nil
	}
	if !strings.HasPrefix(value, "/") || strings.ContainsAny(value, "\r\n\t") || len(value) > 240 {
		return "", errors.New("health path must be empty or an absolute HTTP path beginning with /")
	}
	if strings.Contains(value, "://") {
		return "", errors.New("health path must not contain a scheme or hostname")
	}
	return value, nil
}

func NormalizeHealthTimeout(value int) (int, error) {
	if value == 0 {
		return 30, nil
	}
	if value < 2 || value > 120 {
		return 0, errors.New("health timeout must be between 2 and 120 seconds")
	}
	return value, nil
}

func validateRuntimeType(value string) bool { return value == "static" || value == "container" }
func validateVisibility(value string) bool {
	return value == "public" || value == "unlisted" || value == "private"
}
func validateDesiredState(value string) bool { return value == "stopped" || value == "running" }

func uniqueViolation(err error, needle string) bool {
	return err != nil && strings.Contains(strings.ToLower(err.Error()), "unique") && strings.Contains(strings.ToLower(err.Error()), strings.ToLower(needle))
}

func rollback(db *sqliteDB) { _, _ = db.exec("ROLLBACK") }

func requireApplicationExists(db *sqliteDB, id string) error {
	count := int64(0)
	if err := db.query("SELECT COUNT(*) FROM applications WHERE id = ?", []any{id}, func(row sqliteRow) error {
		count = row.int64(0)
		return nil
	}); err != nil {
		return err
	}
	if count == 0 {
		return ErrNotFound
	}
	return nil
}

func cleanText(value string, max int) string {
	value = strings.TrimSpace(value)
	if len(value) > max {
		return value[:max]
	}
	return value
}

func validateApplicationFields(name, slug, runtimeType, visibility string) error {
	if name = strings.TrimSpace(name); len(name) < 1 || len(name) > 120 {
		return errors.New("name must be 1–120 characters")
	}
	if err := ValidateSlug(slug); err != nil {
		return err
	}
	if !validateRuntimeType(runtimeType) {
		return errors.New("runtime_type must be static or container")
	}
	if !validateVisibility(visibility) {
		return errors.New("visibility must be public, unlisted, or private")
	}
	return nil
}

func validateReleaseVersion(version string) error {
	version = strings.TrimSpace(version)
	if len(version) < 1 || len(version) > 64 || strings.ContainsAny(version, "\r\n\t") {
		return errors.New("version must be 1–64 characters")
	}
	return nil
}

func wrapConstraint(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("database constraint: %w", err)
}

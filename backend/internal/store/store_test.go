package store

import (
	"errors"
	"path/filepath"
	"testing"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "microgarden.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestApplicationDomainReleaseLifecycle(t *testing.T) {
	st := openTestStore(t)
	app, err := st.CreateApplication(ApplicationInput{
		Name: "Garden Laboratory", Slug: "garden-laboratory", RuntimeType: "container", Visibility: "public", PrimaryDomain: "garden.neworigami.com", PersistentPath: "/app/data",
	})
	if err != nil {
		t.Fatal(err)
	}
	if app.PrimaryDomain != "garden.neworigami.com" || app.DesiredState != "stopped" || app.RuntimeStatus != "not_connected" || app.PersistentPath != "/app/data" {
		t.Fatalf("unexpected application: %#v", app)
	}

	alias, err := st.AddDomain(app.ID, "flowers.neworigami.com", false)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetPrimaryDomain(app.ID, alias.ID); err != nil {
		t.Fatal(err)
	}
	app, err = st.ApplicationByID(app.ID)
	if err != nil {
		t.Fatal(err)
	}
	if app.PrimaryDomain != "flowers.neworigami.com" {
		t.Fatalf("primary domain not updated: %#v", app)
	}

	release, err := st.CreateRelease(app.ID, ReleaseInput{Version: "v0.1.0", ImageRef: "ghcr.io/example/garden:v0.1.0"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.ActivateRelease(app.ID, release.ID); err != nil {
		t.Fatal(err)
	}
	_, err = st.UpdateApplication(app.ID, ApplicationInput{Name: app.Name, Slug: app.Slug, RuntimeType: "static", Visibility: app.Visibility, PrimaryDomain: app.PrimaryDomain, PersistentPath: app.PersistentPath})
	if !errors.Is(err, ErrRuntimeLocked) {
		t.Fatalf("expected runtime lock after releases exist, got %v", err)
	}
	if err := st.DeleteRelease(app.ID, release.ID); !errors.Is(err, ErrActiveRelease) {
		t.Fatalf("expected active-release protection, got %v", err)
	}

	app, err = st.SetDesiredState(app.ID, "running")
	if err != nil {
		t.Fatal(err)
	}
	if app.DesiredState != "running" {
		t.Fatalf("state not updated: %#v", app)
	}

	summary, err := st.Summary()
	if err != nil {
		t.Fatal(err)
	}
	if summary.Applications != 1 || summary.Running != 1 || summary.Releases != 1 || summary.Domains != 2 {
		t.Fatalf("unexpected summary: %#v", summary)
	}
}

func TestApplicationUniqueness(t *testing.T) {
	st := openTestStore(t)
	_, err := st.CreateApplication(ApplicationInput{Name: "One", Slug: "one", RuntimeType: "static", Visibility: "public", PrimaryDomain: "one.neworigami.com"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = st.CreateApplication(ApplicationInput{Name: "Two", Slug: "one", RuntimeType: "static", Visibility: "public", PrimaryDomain: "two.neworigami.com"})
	if !errors.Is(err, ErrSlugTaken) {
		t.Fatalf("expected slug conflict, got %v", err)
	}
	_, err = st.CreateApplication(ApplicationInput{Name: "Two", Slug: "two", RuntimeType: "static", Visibility: "public", PrimaryDomain: "one.neworigami.com"})
	if !errors.Is(err, ErrDomainTaken) {
		t.Fatalf("expected domain conflict, got %v", err)
	}
}

func TestPersistentPathValidationAndDefault(t *testing.T) {
	st := openTestStore(t)
	app, err := st.CreateApplication(ApplicationInput{
		Name: "Default Storage", Slug: "default-storage", RuntimeType: "container", Visibility: "private", PrimaryDomain: "default-storage.example.test",
	})
	if err != nil {
		t.Fatal(err)
	}
	if app.PersistentPath != "/data" {
		t.Fatalf("default persistent path = %q, want /data", app.PersistentPath)
	}
	app, err = st.UpdateApplication(app.ID, ApplicationInput{
		Name: app.Name, Slug: app.Slug, RuntimeType: app.RuntimeType, Visibility: app.Visibility, PrimaryDomain: app.PrimaryDomain, PersistentPath: "/app/data",
	})
	if err != nil {
		t.Fatal(err)
	}
	if app.PersistentPath != "/app/data" {
		t.Fatalf("persistent path = %q, want /app/data", app.PersistentPath)
	}
	_, err = st.UpdateApplication(app.ID, ApplicationInput{
		Name: app.Name, Slug: app.Slug, RuntimeType: app.RuntimeType, Visibility: app.Visibility, PrimaryDomain: app.PrimaryDomain, PersistentPath: "/run/secrets",
	})
	if err == nil {
		t.Fatal("expected reserved persistent path to fail")
	}
}

func TestV04DatabaseMigratesPersistentPath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "microgarden.sqlite")
	db, err := openSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, applied_at TEXT NOT NULL)`,
		`CREATE TABLE applications (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			slug TEXT NOT NULL COLLATE NOCASE UNIQUE,
			description TEXT NOT NULL DEFAULT '',
			runtime_type TEXT NOT NULL,
			desired_state TEXT NOT NULL,
			visibility TEXT NOT NULL,
			active_release_id TEXT,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`INSERT INTO schema_migrations(version,applied_at) VALUES(1,CURRENT_TIMESTAMP),(2,CURRENT_TIMESTAMP)`,
	} {
		if _, err := db.exec(statement); err != nil {
			_ = db.close()
			t.Fatal(err)
		}
	}
	if _, err := db.exec(`INSERT INTO applications(id,name,slug,runtime_type,desired_state,visibility,created_at,updated_at) VALUES('app_aaaaaaaaaaaaaaaaaaaaaaaa','Legacy','legacy','container','stopped','private',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)`); err != nil {
		_ = db.close()
		t.Fatal(err)
	}
	if err := db.close(); err != nil {
		t.Fatal(err)
	}

	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var got string
	if err := st.db.query(`SELECT persistent_path FROM applications WHERE id='app_aaaaaaaaaaaaaaaaaaaaaaaa'`, nil, func(row sqliteRow) error {
		got = row.text(0)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if got != "/data" {
		t.Fatalf("migrated persistent path = %q, want /data", got)
	}
	if st.SchemaVersion() != 3 {
		t.Fatalf("schema version = %d, want 3", st.SchemaVersion())
	}
}

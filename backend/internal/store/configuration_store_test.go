package store

import (
	"path/filepath"
	"testing"
)

func TestApplicationConfigurationMasksSecrets(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "microgarden.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	app, err := st.CreateApplication(ApplicationInput{Name: "cfg", Slug: "cfg", RuntimeType: "container", Visibility: "private", PrimaryDomain: "cfg.example.test"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertApplicationConfig(app.ID, ApplicationConfigInput{Name: "VISIBLE", Kind: "variable", Value: "yes"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertApplicationConfig(app.ID, ApplicationConfigInput{Name: "SECRET", Kind: "secret", Value: "ciphertext"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertApplicationConfig(app.ID, ApplicationConfigInput{Name: "TOKEN", Kind: "secret_file", Value: "ciphertext-two"}); err != nil {
		t.Fatal(err)
	}
	items, err := st.ListApplicationConfig(app.ID)
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]string{}
	for _, item := range items {
		values[item.Name] = item.Value
	}
	if values["VISIBLE"] != "yes" {
		t.Fatalf("variable = %q", values["VISIBLE"])
	}
	if values["SECRET"] != "" || values["TOKEN"] != "" {
		t.Fatal("secret values leaked from list")
	}
}

func TestCloneApplicationConfigurationCopiesValuesWithoutSharingRows(t *testing.T) {
	st := openTestStore(t)
	source, err := st.CreateApplication(ApplicationInput{Name: "source", Slug: "source", RuntimeType: "container", Visibility: "private", PrimaryDomain: "source.example.test"})
	if err != nil {
		t.Fatal(err)
	}
	clone, err := st.CreateApplication(ApplicationInput{Name: "clone", Slug: "clone", RuntimeType: "container", Visibility: "private", PrimaryDomain: "clone.example.test"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertApplicationConfig(source.ID, ApplicationConfigInput{Name: "APP_ENV", Kind: "variable", Value: "production"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertApplicationConfig(source.ID, ApplicationConfigInput{Name: "SESSION_SECRET", Kind: "secret", Value: "encrypted-value"}); err != nil {
		t.Fatal(err)
	}
	if err := st.CloneApplicationConfig(source.ID, clone.ID); err != nil {
		t.Fatal(err)
	}
	values, err := st.ApplicationConfigValues(clone.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(values) != 2 {
		t.Fatalf("clone has %d config rows, want 2", len(values))
	}
	seen := map[string]string{}
	ids := map[string]string{}
	for _, item := range values {
		seen[item.Name] = item.Value
		ids[item.Name] = item.ID
	}
	if seen["APP_ENV"] != "production" || seen["SESSION_SECRET"] != "encrypted-value" {
		t.Fatalf("unexpected cloned config: %#v", seen)
	}
	sourceValues, _ := st.ApplicationConfigValues(source.ID)
	for _, item := range sourceValues {
		if ids[item.Name] == item.ID {
			t.Fatalf("cloned row %s reused source id", item.Name)
		}
	}
}

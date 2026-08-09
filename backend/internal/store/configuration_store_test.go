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

package httpapi

import "testing"

func TestParseEnvFileLiteralValues(t *testing.T) {
	items, err := parseEnvFile(`# comment
export APP_ENV=production
EMPTY=
QUOTED="hello world"
SINGLE='literal $VALUE'
INLINE=value # comment
UNCHANGED=${DO_NOT_EXPAND}
`)
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]string{}
	for _, item := range items {
		values[item.Name] = item.Value
	}
	want := map[string]string{
		"APP_ENV": "production", "EMPTY": "", "QUOTED": "hello world",
		"SINGLE": "literal $VALUE", "INLINE": "value", "UNCHANGED": "${DO_NOT_EXPAND}",
	}
	for name, value := range want {
		if values[name] != value {
			t.Fatalf("%s = %q, want %q", name, values[name], value)
		}
	}
}

func TestEnvSecretClassificationAndExportQuoting(t *testing.T) {
	for _, name := range []string{"SESSION_SECRET", "DB_PASSWORD", "GHCR_TOKEN", "LASTFM_API_KEY", "PRIVATE_KEY"} {
		if !likelySecretName(name) {
			t.Fatalf("expected %s to be classified as secret", name)
		}
	}
	if likelySecretName("APP_ENV") {
		t.Fatal("APP_ENV should not be classified as a secret")
	}
	if got := envQuote("hello world"); got != `"hello world"` {
		t.Fatalf("quoted env = %q", got)
	}
}

func TestParseEnvFileRejectsMalformedLine(t *testing.T) {
	if _, err := parseEnvFile("BROKEN_LINE"); err == nil {
		t.Fatal("expected malformed .env line to fail")
	}
}

package httpapi

import (
	"bufio"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"microgarden/internal/store"
)

type envImportPayload struct {
	Content         string `json:"content"`
	ClassifySecrets bool   `json:"classify_secrets"`
}

func parseEnvFile(content string) ([]store.ApplicationConfigInput, error) {
	if len(content) > 256*1024 {
		return nil, errors.New(".env import is too large")
	}
	scanner := bufio.NewScanner(strings.NewReader(content))
	scanner.Buffer(make([]byte, 64*1024), 256*1024)
	items := []store.ApplicationConfigInput{}
	lineNumber := 0
	for scanner.Scan() {
		lineNumber++
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "export ") {
			line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
		}
		name, raw, ok := strings.Cut(line, "=")
		if !ok {
			return nil, fmt.Errorf(".env line %d is missing =", lineNumber)
		}
		name = strings.TrimSpace(name)
		raw = strings.TrimSpace(raw)
		value, err := parseEnvValue(raw)
		if err != nil {
			return nil, fmt.Errorf(".env line %d: %w", lineNumber, err)
		}
		items = append(items, store.ApplicationConfigInput{Name: name, Kind: "variable", Value: value})
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if len(items) > 500 {
		return nil, errors.New(".env import contains more than 500 variables")
	}
	return items, nil
}

func parseEnvValue(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	if raw[0] == '"' {
		value, err := strconv.Unquote(raw)
		if err != nil {
			return "", errors.New("invalid double-quoted value")
		}
		return value, nil
	}
	if raw[0] == '\'' {
		if len(raw) < 2 || raw[len(raw)-1] != '\'' {
			return "", errors.New("unterminated single-quoted value")
		}
		return raw[1 : len(raw)-1], nil
	}
	// Keep literal values literal: no variable expansion or shell evaluation.
	if index := strings.Index(raw, " #"); index >= 0 {
		raw = strings.TrimSpace(raw[:index])
	}
	return raw, nil
}

func likelySecretName(name string) bool {
	upper := strings.ToUpper(name)
	return strings.Contains(upper, "SECRET") || strings.Contains(upper, "PASSWORD") || strings.Contains(upper, "PASSWD") || strings.Contains(upper, "TOKEN") || strings.Contains(upper, "CREDENTIAL") || strings.HasSuffix(upper, "_API_KEY") || strings.HasSuffix(upper, "_PRIVATE_KEY") || upper == "API_KEY" || upper == "PRIVATE_KEY"
}

func (s *Server) importApplicationEnv(w http.ResponseWriter, r *http.Request, _ store.User) {
	app, err := s.store.ApplicationByID(r.PathValue("id"))
	if err != nil {
		handleStoreError(w, err)
		return
	}
	if app.RuntimeType != "container" {
		writeError(w, http.StatusConflict, ".env import is available only for container applications")
		return
	}
	var payload envImportPayload
	if err := decodeJSON(r, &payload); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	items, err := parseEnvFile(payload.Content)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	existing, _ := s.store.ApplicationConfigValues(app.ID)
	existingKinds := map[string]string{}
	for _, item := range existing {
		existingKinds[strings.ToUpper(item.Name)] = item.Kind
	}
	for i := range items {
		kind := existingKinds[strings.ToUpper(items[i].Name)]
		if kind == "" && payload.ClassifySecrets && likelySecretName(items[i].Name) {
			kind = "secret"
		}
		if kind == "" {
			kind = "variable"
		}
		items[i].Kind = kind
		if kind == "secret" || kind == "secret_file" {
			if s.config.SecretBox == nil {
				writeError(w, http.StatusServiceUnavailable, "application secret encryption is not configured")
				return
			}
			encrypted, err := s.config.SecretBox.Encrypt(items[i].Value)
			if err != nil {
				s.internalError(w, err)
				return
			}
			items[i].Value = encrypted
		}
	}
	result, err := s.store.ImportApplicationConfig(app.ID, items)
	if err != nil {
		handleStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"configuration": result, "imported": len(items), "runtime_error": s.reconcileAfterMutation(app.ID)})
}

func envQuote(value string) string {
	if value == "" {
		return ""
	}
	if strings.ContainsAny(value, " #\t\r\n\"'") {
		return strconv.Quote(value)
	}
	return value
}

func (s *Server) exportApplicationEnv(w http.ResponseWriter, r *http.Request, _ store.User) {
	if _, err := s.store.ApplicationByID(r.PathValue("id")); err != nil {
		handleStoreError(w, err)
		return
	}
	items, err := s.store.ListApplicationConfig(r.PathValue("id"))
	if err != nil {
		s.internalError(w, err)
		return
	}
	sort.Slice(items, func(i, j int) bool { return strings.ToLower(items[i].Name) < strings.ToLower(items[j].Name) })
	var output strings.Builder
	output.WriteString("# Microgarden .env export\n# Secret values are intentionally omitted.\n")
	for _, item := range items {
		switch item.Kind {
		case "variable":
			fmt.Fprintf(&output, "%s=%s\n", item.Name, envQuote(item.Value))
		case "secret":
			fmt.Fprintf(&output, "# %s=<secret configured in Microgarden>\n", item.Name)
		case "secret_file":
			fmt.Fprintf(&output, "# %s=<secret file configured in Microgarden>\n", item.Name)
		}
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="microgarden.env"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(output.String()))
}

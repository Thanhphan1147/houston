package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Thanhphan1147/houston/internal/store"
)

func TestRunSyncThenTasks(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/rest/api/3/search/jql" {
			t.Errorf("unexpected path %q", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issues": []any{
				map[string]any{
					"key": "ISD-7",
					"fields": map[string]any{
						"summary":    "Fix the widget",
						"status":     map[string]any{"name": "Triaged", "statusCategory": map[string]any{"key": "new"}},
						"priority":   map[string]any{"name": "High"},
						"issuetype":  map[string]any{"name": "Story"},
						"components": []any{map[string]any{"name": "HAProxy"}},
						"labels":     []string{"houston"},
						"created":    "2026-01-02T03:04:05.000+0000",
					},
				},
			},
			"isLast": true,
		})
	}))
	defer server.Close()
	t.Setenv("JIRA_BASE_URL", server.URL)
	t.Setenv("JIRA_USER_EMAIL", "me@example.com")
	t.Setenv("JIRA_API_TOKEN", "token")

	dir := t.TempDir()
	configPath := filepath.Join(dir, "projects.yaml")
	configYAML := `
projects:
  - id: haproxy-operator
    name: HAProxy Operator
    type: charm
    repo: https://github.com/canonical/haproxy-operator
    localDir: ~/Canonical/haproxy-operator
    jiraComponent: HAProxy
    jiraLabels: [houston]
`
	if err := os.WriteFile(configPath, []byte(configYAML), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	dbPath := filepath.Join(dir, "houston.db")

	var stdout, stderr bytes.Buffer
	err := run([]string{"sync", "-config", configPath, "-db", dbPath, "-env-file", ""}, &stdout, &stderr)
	if err != nil {
		t.Fatalf("run sync: %v\nstderr: %s", err, stderr.String())
	}
	out := stdout.String()
	for _, want := range []string{
		"syncing 1 project(s)",
		"haproxy-operator: 1 fetched, 1 new, 0 updated, 0 removed",
		"ISD-7",
		"Fix the widget",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("sync output missing %q:\n%s", want, out)
		}
	}

	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	tasks, err := st.ListTasks(t.Context(), "")
	st.Close()
	if err != nil {
		t.Fatalf("ListTasks: %v", err)
	}
	if len(tasks) != 1 {
		t.Fatalf("stored %d tasks, want 1", len(tasks))
	}
	if tasks[0].JiraKey != "ISD-7" || tasks[0].ProjectID != "haproxy-operator" || tasks[0].Status != "queued" {
		t.Errorf("unexpected task: %+v", tasks[0])
	}

	stdout.Reset()
	stderr.Reset()
	err = run([]string{"tasks", "-db", dbPath}, &stdout, &stderr)
	if err != nil {
		t.Fatalf("run tasks: %v\nstderr: %s", err, stderr.String())
	}
	for _, want := range []string{"ISD-7", "haproxy-operator", "implement", "queued", "Fix the widget"} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("tasks output missing %q:\n%s", want, stdout.String())
		}
	}
}

func TestRunErrors(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if err := run(nil, &stdout, &stderr); err == nil {
		t.Error("run() with no args succeeded, want error")
	}
	if err := run([]string{"nope"}, &stdout, &stderr); err == nil {
		t.Error("run(unknown command) succeeded, want error")
	}
	if err := run([]string{"version"}, &stdout, &stderr); err != nil {
		t.Errorf("run(version): %v", err)
	}
	if !strings.Contains(stdout.String(), "houston ") {
		t.Errorf("version output = %q", stdout.String())
	}

	// tasks on an empty database
	dbPath := filepath.Join(t.TempDir(), "empty.db")
	stdout.Reset()
	if err := run([]string{"tasks", "-db", dbPath}, &stdout, &stderr); err != nil {
		t.Fatalf("run tasks on empty db: %v", err)
	}
	if strings.TrimSpace(stdout.String()) != "no tasks" {
		t.Errorf("empty tasks output = %q, want no tasks", stdout.String())
	}
}

func TestLoadDotEnv(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	content := "# comment\nJIRA_BASE_URL=https://example.atlassian.net\nexport JIRA_API_TOKEN=\"tok-1\"\nQUOTED='value with spaces'\nexisting=from-file\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write .env: %v", err)
	}
	t.Setenv("JIRA_BASE_URL", "")
	t.Setenv("JIRA_API_TOKEN", "")
	t.Setenv("QUOTED", "")
	t.Setenv("existing", "from-env")
	// Clear the keys so loadDotEnv sees them as unset.
	os.Unsetenv("JIRA_BASE_URL")
	os.Unsetenv("JIRA_API_TOKEN")
	os.Unsetenv("QUOTED")

	if err := loadDotEnv(path); err != nil {
		t.Fatalf("loadDotEnv: %v", err)
	}
	if got := os.Getenv("JIRA_BASE_URL"); got != "https://example.atlassian.net" {
		t.Errorf("JIRA_BASE_URL = %q", got)
	}
	if got := os.Getenv("JIRA_API_TOKEN"); got != "tok-1" {
		t.Errorf("JIRA_API_TOKEN = %q, want quotes stripped", got)
	}
	if got := os.Getenv("QUOTED"); got != "value with spaces" {
		t.Errorf("QUOTED = %q", got)
	}
	if got := os.Getenv("existing"); got != "from-env" {
		t.Errorf("existing = %q, want the environment value kept", got)
	}

	if err := loadDotEnv(filepath.Join(dir, "missing.env")); err != nil {
		t.Errorf("loadDotEnv on missing file: %v", err)
	}
}

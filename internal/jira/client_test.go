package jira

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func issueJSON(key, summary, status, category string, labels ...string) map[string]any {
	labelList := make([]any, 0, len(labels))
	for _, label := range labels {
		labelList = append(labelList, label)
	}
	return map[string]any{
		"key": key,
		"fields": map[string]any{
			"summary": summary,
			"status": map[string]any{
				"name":           status,
				"statusCategory": map[string]any{"key": category, "name": "Category"},
			},
			"priority":  map[string]any{"name": "High"},
			"issuetype": map[string]any{"name": "Story"},
			"components": []any{
				map[string]any{"name": "HAProxy"},
			},
			"labels":  labelList,
			"created": "2026-01-02T03:04:05.000+0000",
		},
	}
}

func TestSearchAllPagination(t *testing.T) {
	var requests []struct {
		Path  string
		Query map[string]string
		User  string
		Pass  string
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok {
			t.Errorf("request has no basic auth")
		}
		requests = append(requests, struct {
			Path  string
			Query map[string]string
			User  string
			Pass  string
		}{
			Path:  r.URL.Path,
			Query: map[string]string{"jql": r.URL.Query().Get("jql"), "fields": r.URL.Query().Get("fields"), "maxResults": r.URL.Query().Get("maxResults"), "nextPageToken": r.URL.Query().Get("nextPageToken")},
			User:  user,
			Pass:  pass,
		})
		if r.Method != http.MethodGet {
			t.Errorf("method = %s, want GET", r.Method)
		}

		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Query().Get("nextPageToken") {
		case "":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"issues":        []any{issueJSON("ISD-1", "First ticket", "In Progress", "indeterminate", "houston", "extra"), issueJSON("ISD-2", "Second ticket", "Triaged", "new", "houston")},
				"nextPageToken": "tok-2",
				"isLast":        false,
			})
		case "tok-2":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"issues": []any{issueJSON("ISD-3", "Third ticket", "Triaged", "new", "houston")},
				"isLast": true,
			})
		default:
			t.Errorf("unexpected nextPageToken %q", r.URL.Query().Get("nextPageToken"))
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer server.Close()

	client, err := New(Config{BaseURL: server.URL + "/", Email: "me@example.com", Token: "secret"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	issues, err := client.SearchAll(context.Background(), `project = ISD AND labels = "houston"`, nil, 100)
	if err != nil {
		t.Fatalf("SearchAll: %v", err)
	}
	if len(issues) != 3 {
		t.Fatalf("got %d issues, want 3", len(issues))
	}
	if len(requests) != 2 {
		t.Fatalf("got %d requests, want 2", len(requests))
	}
	for i, req := range requests {
		if req.Path != "/rest/api/3/search/jql" {
			t.Errorf("request %d path = %q", i, req.Path)
		}
		if req.User != "me@example.com" || req.Pass != "secret" {
			t.Errorf("request %d basic auth = %q/%q", i, req.User, req.Pass)
		}
		if req.Query["jql"] != `project = ISD AND labels = "houston"` {
			t.Errorf("request %d jql = %q", i, req.Query["jql"])
		}
		if !strings.Contains(req.Query["fields"], "summary") || !strings.Contains(req.Query["fields"], "labels") {
			t.Errorf("request %d fields = %q, want default fields", i, req.Query["fields"])
		}
	}
	if requests[0].Query["maxResults"] != "100" {
		t.Errorf("first maxResults = %q, want 100", requests[0].Query["maxResults"])
	}
	if requests[1].Query["nextPageToken"] != "tok-2" {
		t.Errorf("second nextPageToken = %q, want tok-2", requests[1].Query["nextPageToken"])
	}

	first := issues[0]
	if first.Key != "ISD-1" || first.Summary != "First ticket" || first.Status != "In Progress" ||
		first.StatusCategory != "indeterminate" || first.IssueType != "Story" || first.Priority != "High" {
		t.Errorf("unexpected first issue: %+v", first)
	}
	if labels := strings.Join(first.Labels, ","); labels != "houston,extra" {
		t.Errorf("labels = %q, want houston,extra", labels)
	}
	if components := strings.Join(first.Components, ","); components != "HAProxy" {
		t.Errorf("components = %q, want HAProxy", components)
	}
	if first.Created != "2026-01-02T03:04:05.000+0000" {
		t.Errorf("created = %q", first.Created)
	}
	if first.URL != server.URL+"/browse/ISD-1" {
		t.Errorf("url = %q, want %s/browse/ISD-1", first.URL, server.URL)
	}
}

func TestSearchAllMaxTruncates(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("maxResults") != "1" {
			t.Errorf("maxResults = %q, want 1", r.URL.Query().Get("maxResults"))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issues":        []any{issueJSON("ISD-1", "One", "Triaged", "new"), issueJSON("ISD-2", "Two", "Triaged", "new")},
			"nextPageToken": "tok-2",
		})
	}))
	defer server.Close()

	client, err := New(Config{BaseURL: server.URL, Email: "a@b.c", Token: "t"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	issues, err := client.SearchAll(context.Background(), "jql", []string{"summary"}, 1)
	if err != nil {
		t.Fatalf("SearchAll: %v", err)
	}
	if len(issues) != 1 || issues[0].Key != "ISD-1" {
		t.Fatalf("issues = %+v, want only ISD-1", issues)
	}
	if requests != 1 {
		t.Errorf("requests = %d, want 1", requests)
	}
}

func TestSearchErrorIncludesBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = fmt.Fprint(w, `{"errorMessages":["bad jql"]}`)
	}))
	defer server.Close()

	client, err := New(Config{BaseURL: server.URL, Email: "a@b.c", Token: "t"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	_, err = client.SearchAll(context.Background(), "nope", nil, 10)
	if err == nil {
		t.Fatal("SearchAll succeeded, want error")
	}
	if !strings.Contains(err.Error(), "400") || !strings.Contains(err.Error(), "bad jql") {
		t.Errorf("error = %q, want status and body", err.Error())
	}
}

func TestNewRequiresCredentials(t *testing.T) {
	cases := []Config{
		{},
		{BaseURL: "https://example.atlassian.net", Email: "a@b.c"},
		{BaseURL: "https://example.atlassian.net", Token: "t"},
		{Email: "a@b.c", Token: "t"},
	}
	for _, cfg := range cases {
		if _, err := New(cfg); err == nil {
			t.Errorf("New(%+v) succeeded, want error", cfg)
		}
	}
}

func TestConfigFromEnv(t *testing.T) {
	t.Setenv("JIRA_BASE_URL", "")
	t.Setenv("JIRA_USER_EMAIL", "")
	t.Setenv("JIRA_EMAIL", "")
	t.Setenv("JIRA_API_TOKEN", "")
	if _, err := ConfigFromEnv(); err == nil {
		t.Fatal("ConfigFromEnv with empty env succeeded, want error")
	}

	t.Setenv("JIRA_BASE_URL", "https://example.atlassian.net/")
	t.Setenv("JIRA_EMAIL", "me@example.com")
	t.Setenv("JIRA_API_TOKEN", "tok")
	cfg, err := ConfigFromEnv()
	if err != nil {
		t.Fatalf("ConfigFromEnv: %v", err)
	}
	if cfg.BaseURL != "https://example.atlassian.net/" || cfg.Email != "me@example.com" || cfg.Token != "tok" {
		t.Errorf("unexpected config: %+v", cfg)
	}

	// JIRA_USER_EMAIL wins over JIRA_EMAIL.
	t.Setenv("JIRA_USER_EMAIL", "primary@example.com")
	cfg, err = ConfigFromEnv()
	if err != nil {
		t.Fatalf("ConfigFromEnv: %v", err)
	}
	if cfg.Email != "primary@example.com" {
		t.Errorf("Email = %q, want primary@example.com", cfg.Email)
	}
}

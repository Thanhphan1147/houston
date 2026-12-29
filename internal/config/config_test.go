package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseDefaults(t *testing.T) {
	data := []byte(`
projects:
  - id: haproxy-operator
    name: HAProxy Operator
    type: charm
    repo: https://github.com/canonical/haproxy-operator
    localDir: ~/src/haproxy-operator
    jiraComponent: HAProxy
    jiraLabels: [houston]
  - id: my-snap
    name: My Snap
    type: snap
    repo: https://github.com/canonical/my-snap
    jiraComponent: My Snap
    jiraLabels: [houston, automation]
    jiraStatuses: [In Progress]
    baseRef: main
    maintainedBranches: [main, 1.0]
    worktreesDir: /tmp/worktrees
`)
	projects, err := Parse(data)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(projects) != 2 {
		t.Fatalf("got %d projects, want 2", len(projects))
	}

	first := projects[0]
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatalf("UserHomeDir: %v", err)
	}
	if first.BaseRef != "main" {
		t.Errorf("BaseRef = %q, want main", first.BaseRef)
	}
	if strings.Join(first.JiraStatuses, ",") != "Triaged,In Progress" {
		t.Errorf("JiraStatuses = %v, want default [Triaged In Progress]", first.JiraStatuses)
	}
	if strings.Join(first.MaintainedBranches, ",") != "main" {
		t.Errorf("MaintainedBranches = %v, want [main]", first.MaintainedBranches)
	}
	wantDir := filepath.Join(home, "src/haproxy-operator/.worktrees")
	if first.LocalDir != filepath.Join(home, "src/haproxy-operator") {
		t.Errorf("LocalDir = %q, want ~/src/haproxy-operator expanded", first.LocalDir)
	}
	if first.WorktreesDir != wantDir {
		t.Errorf("WorktreesDir = %q, want %q", first.WorktreesDir, wantDir)
	}

	second := projects[1]
	if strings.Join(second.JiraStatuses, ",") != "In Progress" {
		t.Errorf("JiraStatuses = %v, want [In Progress]", second.JiraStatuses)
	}
	if strings.Join(second.MaintainedBranches, ",") != "main,1.0" {
		t.Errorf("MaintainedBranches = %v, want [main 1.0]", second.MaintainedBranches)
	}
	if second.WorktreesDir != "/tmp/worktrees" {
		t.Errorf("WorktreesDir = %q, want /tmp/worktrees", second.WorktreesDir)
	}
}

func TestJQL(t *testing.T) {
	cases := []struct {
		name    string
		project Project
		want    string
	}{
		{
			name: "component and one label with default statuses",
			project: Project{
				JiraComponent: "HAProxy",
				JiraLabels:    []string{"houston"},
				JiraStatuses:  []string{"Triaged", "In Progress"},
			},
			want: `assignee = currentUser() AND component = "HAProxy" AND labels = "houston" AND status in ("Triaged", "In Progress") ORDER BY priority DESC, created ASC`,
		},
		{
			name: "every label must match",
			project: Project{
				JiraComponent: "GitHub runner",
				JiraLabels:    []string{"houston", "automation"},
				JiraStatuses:  []string{"Triaged"},
			},
			want: `assignee = currentUser() AND component = "GitHub runner" AND labels = "houston" AND labels = "automation" AND status in ("Triaged") ORDER BY priority DESC, created ASC`,
		},
		{
			name: "quotes are escaped",
			project: Project{
				JiraComponent: `A "quoted" \ component`,
				JiraLabels:    []string{`say "hi"`},
				JiraStatuses:  []string{"In Progress"},
			},
			want: `assignee = currentUser() AND component = "A \"quoted\" \\ component" AND labels = "say \"hi\"" AND status in ("In Progress") ORDER BY priority DESC, created ASC`,
		},
		{
			name: "no labels configured",
			project: Project{
				JiraComponent: "Content cache",
				JiraStatuses:  []string{"Triaged", "In Progress"},
			},
			want: `assignee = currentUser() AND component = "Content cache" AND status in ("Triaged", "In Progress") ORDER BY priority DESC, created ASC`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.project.JQL(); got != tc.want {
				t.Errorf("JQL()\n got: %s\nwant: %s", got, tc.want)
			}
		})
	}
}

func TestParseErrors(t *testing.T) {
	base := func(overrides string) string {
		return `
projects:
  - id: p1
    name: Project One
    type: charm
    repo: https://example.com/p1
    jiraComponent: Comp
    jiraLabels: [houston]
` + overrides
	}
	cases := []struct {
		name string
		data string
		want string
	}{
		{name: "no projects", data: "projects: []\n", want: "at least one project"},
		{name: "empty file", data: "", want: "at least one project"},
		{name: "unknown field", data: base("    jiraLabel: houston\n"), want: "jiraLabel"},
		{name: "bad id", data: `
projects:
  - id: Bad_ID
    name: Project One
    type: charm
    repo: https://example.com/p1
    jiraComponent: Comp
`, want: "lowercase letters"},
		{name: "bad type", data: `
projects:
  - id: p1
    name: Project One
    type: rock
    repo: https://example.com/p1
    jiraComponent: Comp
`, want: "charm or snap"},
		{name: "missing name", data: `
projects:
  - id: p1
    type: charm
    repo: https://example.com/p1
    jiraComponent: Comp
`, want: "name is required"},
		{name: "missing repo", data: `
projects:
  - id: p1
    name: P1
    type: charm
    jiraComponent: Comp
`, want: "repo is required"},
		{name: "missing component", data: `
projects:
  - id: p1
    name: P1
    type: charm
    repo: https://example.com/p1
`, want: "jiraComponent is required"},
		{name: "empty jira statuses", data: base("    jiraStatuses: [\"\"]\n"), want: "empty value"},
		{name: "empty maintained branch", data: base("    maintainedBranches: [\"\"]\n"), want: "empty value"},
		{name: "duplicate id", data: base("") + `
  - id: p1
    name: Project One Again
    type: snap
    repo: https://example.com/p2
    jiraComponent: Comp
`, want: "duplicate project id"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse([]byte(tc.data))
			if err == nil {
				t.Fatalf("Parse succeeded, want error containing %q", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %q, want it to contain %q", err.Error(), tc.want)
			}
		})
	}
}

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "projects.yaml")
	data := `
projects:
  - id: p1
    name: Project One
    type: charm
    repo: https://example.com/p1
    jiraComponent: Comp
`
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	projects, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(projects) != 1 || projects[0].ID != "p1" {
		t.Fatalf("unexpected projects: %+v", projects)
	}

	if _, err := Load(filepath.Join(dir, "missing.yaml")); err == nil {
		t.Fatal("Load on a missing file succeeded, want error")
	}
}

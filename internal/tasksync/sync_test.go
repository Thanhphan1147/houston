package tasksync

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Thanhphan1147/houston/internal/config"
	"github.com/Thanhphan1147/houston/internal/jira"
	"github.com/Thanhphan1147/houston/internal/store"
)

type fakeSearcher struct {
	jqls   []string
	issues []jira.Issue
	err    error
}

func (f *fakeSearcher) SearchAll(_ context.Context, jql string, fields []string, max int) ([]jira.Issue, error) {
	f.jqls = append(f.jqls, jql)
	if f.err != nil {
		return nil, f.err
	}
	return f.issues, nil
}

func testProjects(t *testing.T, n int) []config.Project {
	t.Helper()
	yaml := "projects:\n"
	for i := 0; i < n; i++ {
		yaml += `
  - id: p` + string(rune('1'+i)) + `
    name: Project ` + string(rune('1'+i)) + `
    type: charm
    repo: https://example.com/p` + string(rune('1'+i)) + `
    jiraComponent: Comp` + string(rune('1'+i)) + `
    jiraLabels: [houston]
`
	}
	projects, err := config.Parse([]byte(yaml))
	if err != nil {
		t.Fatalf("config.Parse: %v", err)
	}
	return projects
}

func sampleIssues() []jira.Issue {
	return []jira.Issue{
		{
			Key:            "ISD-1",
			Summary:        "First ticket",
			Status:         "In Progress",
			StatusCategory: "indeterminate",
			IssueType:      "Story",
			Priority:       "High",
			Labels:         []string{"houston", "extra"},
			Components:     []string{"Comp1"},
			Created:        "2026-01-02T03:04:05.000+0000",
			URL:            "https://example.atlassian.net/browse/ISD-1",
		},
		{
			Key:            "ISD-2",
			Summary:        "Second ticket",
			Status:         "Triaged",
			StatusCategory: "new",
			IssueType:      "Bug",
			Priority:       "Medium",
			Labels:         []string{"houston"},
			Components:     []string{"Comp1"},
			Created:        "2026-01-03T03:04:05.000+0000",
			URL:            "https://example.atlassian.net/browse/ISD-2",
		},
	}
}

func fixedClock() time.Time {
	return time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)
}

func TestRunStoresTasksAndIsIdempotent(t *testing.T) {
	ctx := context.Background()
	projects := testProjects(t, 1)
	st, err := store.Open(filepath.Join(t.TempDir(), "houston.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	searcher := &fakeSearcher{issues: sampleIssues()}
	report, err := Run(ctx, projects, searcher, st, Options{Now: fixedClock})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if report.Failed() {
		t.Fatalf("report failed: %+v", report.Projects)
	}
	if len(searcher.jqls) != 1 || searcher.jqls[0] != projects[0].JQL() {
		t.Errorf("JQL sent = %v, want %q", searcher.jqls, projects[0].JQL())
	}
	if len(report.Projects) != 1 {
		t.Fatalf("got %d project reports, want 1", len(report.Projects))
	}
	pr := report.Projects[0]
	if pr.Stats.Inserted != 2 || pr.Stats.Total != 2 || len(pr.Tasks) != 2 {
		t.Fatalf("stats = %+v len(tasks) = %d", pr.Stats, len(pr.Tasks))
	}

	tasks, err := st.ListTasks(ctx, "p1")
	if err != nil {
		t.Fatalf("ListTasks: %v", err)
	}
	if len(tasks) != 2 {
		t.Fatalf("got %d stored tasks, want 2", len(tasks))
	}
	task := tasks[0]
	if task.ID != TaskID("p1", "ISD-1", store.TaskTypeImplement, []string{"main"}, "") {
		t.Errorf("ID = %q, want stable TaskID", task.ID)
	}
	if task.Type != store.TaskTypeImplement || task.Status != store.TaskStatusQueued {
		t.Errorf("type/status = %q/%q, want implement/queued", task.Type, task.Status)
	}
	if task.ProjectID != "p1" || task.JiraKey != "ISD-1" || task.Summary != "First ticket" {
		t.Errorf("unexpected task: %+v", task)
	}
	if task.JiraStatus != "In Progress" || task.JiraStatusCategory != "indeterminate" || task.IssueType != "Story" || task.Priority != "High" {
		t.Errorf("unexpected Jira fields: %+v", task)
	}
	if strings.Join(task.Labels, ",") != "houston,extra" || strings.Join(task.Components, ",") != "Comp1" {
		t.Errorf("unexpected labels/components: %v %v", task.Labels, task.Components)
	}
	if strings.Join(task.TargetBranches, ",") != "main" {
		t.Errorf("TargetBranches = %v, want [main]", task.TargetBranches)
	}
	if task.URL != "https://example.atlassian.net/browse/ISD-1" {
		t.Errorf("URL = %q", task.URL)
	}
	if !task.CreatedAt.Equal(fixedClock()) || !task.UpdatedAt.Equal(fixedClock()) {
		t.Errorf("timestamps = %v / %v, want %v", task.CreatedAt, task.UpdatedAt, fixedClock())
	}

	// A second run with the same tickets updates instead of duplicating, and
	// keeps the same task ids.
	report, err = Run(ctx, projects, searcher, st, Options{Now: func() time.Time { return fixedClock().Add(time.Hour) }})
	if err != nil {
		t.Fatalf("second Run: %v", err)
	}
	pr = report.Projects[0]
	if pr.Stats.Inserted != 0 || pr.Stats.Updated != 2 || pr.Stats.Total != 2 {
		t.Fatalf("second stats = %+v, want 0 inserted / 2 updated / 2 total", pr.Stats)
	}
	tasks, err = st.ListTasks(ctx, "p1")
	if err != nil {
		t.Fatalf("ListTasks: %v", err)
	}
	if len(tasks) != 2 || tasks[0].ID != task.ID {
		t.Errorf("task ids changed across runs: %+v", tasks)
	}
	if !tasks[0].CreatedAt.Equal(fixedClock()) || !tasks[0].UpdatedAt.Equal(fixedClock().Add(time.Hour)) {
		t.Errorf("timestamps after resync = %v / %v", tasks[0].CreatedAt, tasks[0].UpdatedAt)
	}
}

func TestRunOnlyFiltersProject(t *testing.T) {
	ctx := context.Background()
	projects := testProjects(t, 2)
	st, err := store.Open(filepath.Join(t.TempDir(), "houston.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	searcher := &fakeSearcher{issues: sampleIssues()}
	report, err := Run(ctx, projects, searcher, st, Options{Only: "p2", Now: fixedClock})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(report.Projects) != 1 || report.Projects[0].Project.ID != "p2" {
		t.Fatalf("unexpected report: %+v", report.Projects)
	}
	tasks, err := st.ListTasks(ctx, "")
	if err != nil {
		t.Fatalf("ListTasks: %v", err)
	}
	if len(tasks) != 2 || tasks[0].ProjectID != "p2" {
		t.Errorf("unexpected stored tasks: %+v", tasks)
	}

	if _, err := Run(ctx, projects, searcher, st, Options{Only: "nope"}); err == nil {
		t.Fatal("Run with unknown project succeeded, want error")
	}
}

func TestRunIsolatesProjectFailures(t *testing.T) {
	ctx := context.Background()
	projects := testProjects(t, 2)
	st, err := store.Open(filepath.Join(t.TempDir(), "houston.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	searcher := &fakeSearcher{issues: sampleIssues(), err: errors.New("boom")}
	report, err := Run(ctx, projects, searcher, st, Options{Now: fixedClock})
	if err != nil {
		t.Fatalf("Run returned error %v, want nil (project failures are in the report)", err)
	}
	if !report.Failed() {
		t.Fatal("report.Failed() = false, want true")
	}
	for _, pr := range report.Projects {
		if pr.Err == nil || !strings.Contains(pr.Err.Error(), "boom") {
			t.Errorf("project %s err = %v, want boom", pr.Project.ID, pr.Err)
		}
	}
	if tasks, _ := st.ListTasks(ctx, ""); len(tasks) != 0 {
		t.Errorf("stored %d tasks on failed search", len(tasks))
	}
}

func TestTaskID(t *testing.T) {
	a := TaskID("p1", "ISD-1", "implement", []string{"main"}, "")
	b := TaskID("p1", "ISD-1", "implement", []string{"main"}, "")
	if a != b {
		t.Errorf("TaskID not deterministic: %q != %q", a, b)
	}
	if len(a) != 16 {
		t.Errorf("TaskID length = %d, want 16", len(a))
	}
	different := []string{
		TaskID("p2", "ISD-1", "implement", []string{"main"}, ""),
		TaskID("p1", "ISD-2", "implement", []string{"main"}, ""),
		TaskID("p1", "ISD-1", "address-review", []string{"main"}, ""),
		TaskID("p1", "ISD-1", "implement", []string{"main", "1.0"}, ""),
		TaskID("p1", "ISD-1", "implement", []string{"main"}, "sig-1"),
	}
	for i, other := range different {
		if other == a {
			t.Errorf("TaskID(%d) collides with the baseline id", i)
		}
	}
}

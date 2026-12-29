package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func testTask(id, projectID, key, summary string) Task {
	ts := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	return Task{
		ID:                 id,
		ProjectID:          projectID,
		Type:               TaskTypeImplement,
		JiraKey:            key,
		Status:             TaskStatusQueued,
		Summary:            summary,
		JiraStatus:         "Triaged",
		JiraStatusCategory: "new",
		IssueType:          "Story",
		Priority:           "High",
		Labels:             []string{"houston"},
		Components:         []string{"HAProxy"},
		TargetBranches:     []string{"main"},
		URL:                "https://example.atlassian.net/browse/" + key,
		JiraCreated:        "2026-01-01T00:00:00.000+0000",
		CreatedAt:          ts,
		UpdatedAt:          ts,
	}
}

func TestSaveListPreservesStatusAndPrunes(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "houston.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	stats, err := st.SaveFetchedTasks(ctx, "p1", []Task{
		testTask("t1", "p1", "ISD-1", "First"),
		testTask("t2", "p1", "ISD-2", "Second"),
	})
	if err != nil {
		t.Fatalf("SaveFetchedTasks: %v", err)
	}
	if stats.Inserted != 2 || stats.Updated != 0 || stats.Removed != 0 || stats.Total != 2 {
		t.Fatalf("stats = %+v, want 2 inserted / 2 total", stats)
	}

	tasks, err := st.ListTasks(ctx, "")
	if err != nil {
		t.Fatalf("ListTasks: %v", err)
	}
	if len(tasks) != 2 {
		t.Fatalf("got %d tasks, want 2", len(tasks))
	}
	if tasks[0].JiraKey != "ISD-1" || tasks[1].JiraKey != "ISD-2" {
		t.Errorf("unexpected order: %s, %s", tasks[0].JiraKey, tasks[1].JiraKey)
	}
	first := tasks[0]
	if first.ProjectID != "p1" || first.Type != TaskTypeImplement || first.Status != TaskStatusQueued {
		t.Errorf("unexpected first task: %+v", first)
	}
	if len(first.Labels) != 1 || first.Labels[0] != "houston" || len(first.Components) != 1 || first.Components[0] != "HAProxy" {
		t.Errorf("unexpected lists: labels=%v components=%v", first.Labels, first.Components)
	}
	if len(first.TargetBranches) != 1 || first.TargetBranches[0] != "main" {
		t.Errorf("TargetBranches = %v, want [main]", first.TargetBranches)
	}
	if !first.CreatedAt.Equal(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)) {
		t.Errorf("CreatedAt = %v", first.CreatedAt)
	}

	// A worker has claimed ISD-1 in the meantime: the task is running.
	if _, err := st.db.ExecContext(ctx, `UPDATE tasks SET status = ? WHERE id = ?`, "running", "t1"); err != nil {
		t.Fatalf("update status: %v", err)
	}

	// Re-sync: ISD-1 changed summary, ISD-2 is gone, ISD-3 is new.
	updated := testTask("t1", "p1", "ISD-1", "First (updated)")
	updated.CreatedAt = time.Time{}
	updated.UpdatedAt = time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC)
	stats, err = st.SaveFetchedTasks(ctx, "p1", []Task{
		updated,
		testTask("t3", "p1", "ISD-3", "Third"),
	})
	if err != nil {
		t.Fatalf("second SaveFetchedTasks: %v", err)
	}
	if stats.Inserted != 1 || stats.Updated != 1 || stats.Removed != 1 || stats.Total != 2 {
		t.Fatalf("stats = %+v, want 1 inserted / 1 updated / 1 removed / 2 total", stats)
	}

	tasks, err = st.ListTasks(ctx, "p1")
	if err != nil {
		t.Fatalf("ListTasks: %v", err)
	}
	if len(tasks) != 2 {
		t.Fatalf("got %d tasks, want 2", len(tasks))
	}
	t1 := tasks[0]
	if t1.JiraKey != "ISD-1" || t1.Summary != "First (updated)" {
		t.Errorf("ISD-1 not refreshed: %+v", t1)
	}
	if t1.Status != "running" {
		t.Errorf("Status = %q, want running preserved across sync", t1.Status)
	}
	if !t1.CreatedAt.Equal(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)) {
		t.Errorf("CreatedAt = %v, want original created_at preserved", t1.CreatedAt)
	}
	if !t1.UpdatedAt.Equal(time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("UpdatedAt = %v, want refreshed", t1.UpdatedAt)
	}
	if tasks[1].JiraKey != "ISD-3" || tasks[1].Status != TaskStatusQueued {
		t.Errorf("unexpected new task: %+v", tasks[1])
	}

	// Projects are isolated: another project's tasks are untouched.
	other := testTask("o1", "p2", "ISD-9", "Other project")
	if _, err := st.SaveFetchedTasks(ctx, "p2", []Task{other}); err != nil {
		t.Fatalf("SaveFetchedTasks p2: %v", err)
	}
	stats, err = st.SaveFetchedTasks(ctx, "p1", nil)
	if err != nil {
		t.Fatalf("clear p1: %v", err)
	}
	if stats.Removed != 2 || stats.Total != 0 {
		t.Fatalf("clear stats = %+v, want 2 removed / 0 total", stats)
	}
	all, err := st.ListTasks(ctx, "")
	if err != nil {
		t.Fatalf("ListTasks: %v", err)
	}
	if len(all) != 1 || all[0].ProjectID != "p2" {
		t.Errorf("unexpected tasks after clearing p1: %+v", all)
	}
}

func TestGetTask(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "nested", "dir", "houston.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	if _, found, err := st.GetTask(ctx, "missing"); err != nil || found {
		t.Fatalf("GetTask(missing) = found %v, err %v", found, err)
	}
	if _, err := st.SaveFetchedTasks(ctx, "p1", []Task{testTask("t1", "p1", "ISD-1", "First")}); err != nil {
		t.Fatalf("SaveFetchedTasks: %v", err)
	}
	task, found, err := st.GetTask(ctx, "t1")
	if err != nil || !found {
		t.Fatalf("GetTask(t1) = found %v, err %v", found, err)
	}
	if task.JiraKey != "ISD-1" || task.Summary != "First" {
		t.Errorf("unexpected task: %+v", task)
	}
}

func TestSaveRejectsDuplicateIDs(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "houston.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()
	_, err = st.SaveFetchedTasks(ctx, "p1", []Task{
		testTask("t1", "p1", "ISD-1", "First"),
		testTask("t1", "p1", "ISD-2", "Second"),
	})
	if err == nil {
		t.Fatal("SaveFetchedTasks accepted duplicate ids, want error")
	}
	if tasks, _ := st.ListTasks(ctx, ""); len(tasks) != 0 {
		t.Errorf("transaction left %d tasks behind", len(tasks))
	}
}

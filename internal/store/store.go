// Package store persists Houston tasks in a SQLite database.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

// Task types and statuses from the Houston Project & Task model.
const (
	TaskTypeImplement = "implement"
	TaskStatusQueued  = "queued"
)

const schema = `
CREATE TABLE IF NOT EXISTS tasks (
  id                   TEXT PRIMARY KEY,
  project_id           TEXT NOT NULL,
  type                 TEXT NOT NULL,
  jira_key             TEXT NOT NULL,
  status               TEXT NOT NULL,
  summary              TEXT NOT NULL,
  jira_status          TEXT NOT NULL,
  jira_status_category TEXT NOT NULL,
  issue_type           TEXT NOT NULL,
  priority             TEXT NOT NULL,
  labels               TEXT NOT NULL,
  components           TEXT NOT NULL,
  target_branches      TEXT NOT NULL,
  url                  TEXT NOT NULL,
  jira_created         TEXT NOT NULL,
  created_at           TEXT NOT NULL,
  updated_at           TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS tasks_project_idx ON tasks(project_id);
`

// Task is one stored Houston task. It mirrors the Task box of the model for
// the fields that exist at discovery time; branches, attempts, dependsOn and
// questions are filled in by later steps.
type Task struct {
	ID                 string
	ProjectID          string
	Type               string
	JiraKey            string
	Status             string
	Summary            string
	JiraStatus         string
	JiraStatusCategory string
	IssueType          string
	Priority           string
	Labels             []string
	Components         []string
	TargetBranches     []string
	URL                string
	JiraCreated        string
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// Stats summarizes one SaveFetchedTasks call.
type Stats struct {
	Inserted int
	Updated  int
	Removed  int
	Total    int
}

// Store is a SQLite-backed task store. It has a single connection so all
// writes are serialized in one process.
type Store struct {
	db *sql.DB
}

// Open opens (creating if needed) the SQLite database at path and applies the
// schema.
func Open(path string) (*Store, error) {
	if path == "" {
		return nil, fmt.Errorf("store: database path is required")
	}
	if dir := filepath.Dir(path); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("store: create database directory: %w", err)
		}
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("store: open %s: %w", path, err)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`PRAGMA busy_timeout = 5000`); err != nil {
		db.Close()
		return nil, fmt.Errorf("store: set busy_timeout: %w", err)
	}
	if _, err := db.Exec(`PRAGMA journal_mode = WAL`); err != nil {
		db.Close()
		return nil, fmt.Errorf("store: set journal_mode: %w", err)
	}
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("store: apply schema: %w", err)
	}
	return &Store{db: db}, nil
}

// Close closes the database.
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// SaveFetchedTasks stores the implementation tasks fetched for a project.
//
// Tasks are upserted by id: a new ticket is inserted as queued, an existing
// one keeps its status and created_at while its Jira fields are refreshed.
// Implementation tasks of the project whose id is not in tasks are removed,
// because the fetch is the full set of eligible tickets for the project.
func (s *Store) SaveFetchedTasks(ctx context.Context, projectID string, tasks []Task) (Stats, error) {
	if projectID == "" {
		return Stats{}, fmt.Errorf("store: project id is required")
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Stats{}, fmt.Errorf("store: begin: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // no-op after commit

	rows, err := tx.QueryContext(ctx, `SELECT id FROM tasks WHERE project_id = ? AND type = ?`, projectID, TaskTypeImplement)
	if err != nil {
		return Stats{}, fmt.Errorf("store: list existing tasks: %w", err)
	}
	existing := make(map[string]bool)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return Stats{}, fmt.Errorf("store: scan existing task: %w", err)
		}
		existing[id] = true
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return Stats{}, fmt.Errorf("store: list existing tasks: %w", err)
	}
	rows.Close()

	var stats Stats
	seen := make(map[string]bool, len(tasks))
	for _, task := range tasks {
		if task.ID == "" {
			return Stats{}, fmt.Errorf("store: task %s has no id", task.JiraKey)
		}
		if seen[task.ID] {
			return Stats{}, fmt.Errorf("store: duplicate task id %s", task.ID)
		}
		seen[task.ID] = true

		updatedAt := task.UpdatedAt
		if updatedAt.IsZero() {
			updatedAt = time.Now().UTC().Truncate(time.Second)
		}
		createdAt := task.CreatedAt
		if createdAt.IsZero() {
			createdAt = updatedAt
		}
		labels, err := encodeList(task.Labels)
		if err != nil {
			return Stats{}, fmt.Errorf("store: encode labels for %s: %w", task.JiraKey, err)
		}
		components, err := encodeList(task.Components)
		if err != nil {
			return Stats{}, fmt.Errorf("store: encode components for %s: %w", task.JiraKey, err)
		}
		targetBranches, err := encodeList(task.TargetBranches)
		if err != nil {
			return Stats{}, fmt.Errorf("store: encode target branches for %s: %w", task.JiraKey, err)
		}
		taskType := task.Type
		if taskType == "" {
			taskType = TaskTypeImplement
		}
		status := task.Status
		if status == "" {
			status = TaskStatusQueued
		}

		if existing[task.ID] {
			_, err = tx.ExecContext(ctx, `
UPDATE tasks SET
  jira_key = ?, summary = ?, jira_status = ?, jira_status_category = ?,
  issue_type = ?, priority = ?, labels = ?, components = ?, target_branches = ?,
  url = ?, jira_created = ?, updated_at = ?
WHERE id = ?`,
				task.JiraKey, task.Summary, task.JiraStatus, task.JiraStatusCategory,
				task.IssueType, task.Priority, labels, components, targetBranches,
				task.URL, task.JiraCreated, formatTime(updatedAt), task.ID)
			if err != nil {
				return Stats{}, fmt.Errorf("store: update task %s: %w", task.ID, err)
			}
			stats.Updated++
			continue
		}

		_, err = tx.ExecContext(ctx, `
INSERT INTO tasks (
  id, project_id, type, jira_key, status, summary, jira_status,
  jira_status_category, issue_type, priority, labels, components,
  target_branches, url, jira_created, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			task.ID, projectID, taskType, task.JiraKey, status, task.Summary, task.JiraStatus,
			task.JiraStatusCategory, task.IssueType, task.Priority, labels, components,
			targetBranches, task.URL, task.JiraCreated, formatTime(createdAt), formatTime(updatedAt))
		if err != nil {
			return Stats{}, fmt.Errorf("store: insert task %s: %w", task.ID, err)
		}
		stats.Inserted++
	}

	for id := range existing {
		if seen[id] {
			continue
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM tasks WHERE id = ?`, id); err != nil {
			return Stats{}, fmt.Errorf("store: remove task %s: %w", id, err)
		}
		stats.Removed++
	}

	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM tasks WHERE project_id = ?`, projectID).Scan(&stats.Total); err != nil {
		return Stats{}, fmt.Errorf("store: count tasks: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Stats{}, fmt.Errorf("store: commit: %w", err)
	}
	return stats, nil
}

// ListTasks returns the stored tasks, ordered by project and Jira key. An
// empty projectID lists every project.
func (s *Store) ListTasks(ctx context.Context, projectID string) ([]Task, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT id, project_id, type, jira_key, status, summary, jira_status,
       jira_status_category, issue_type, priority, labels, components,
       target_branches, url, jira_created, created_at, updated_at
FROM tasks
WHERE (? = '' OR project_id = ?)
ORDER BY project_id, jira_key`, projectID, projectID)
	if err != nil {
		return nil, fmt.Errorf("store: list tasks: %w", err)
	}
	defer rows.Close()

	tasks := make([]Task, 0)
	for rows.Next() {
		var (
			task                               Task
			labels, components, targetBranches string
			createdAt, updatedAt               string
		)
		if err := rows.Scan(
			&task.ID, &task.ProjectID, &task.Type, &task.JiraKey, &task.Status, &task.Summary,
			&task.JiraStatus, &task.JiraStatusCategory, &task.IssueType, &task.Priority,
			&labels, &components, &targetBranches, &task.URL, &task.JiraCreated,
			&createdAt, &updatedAt,
		); err != nil {
			return nil, fmt.Errorf("store: scan task: %w", err)
		}
		if err := json.Unmarshal([]byte(labels), &task.Labels); err != nil {
			return nil, fmt.Errorf("store: decode labels for %s: %w", task.JiraKey, err)
		}
		if err := json.Unmarshal([]byte(components), &task.Components); err != nil {
			return nil, fmt.Errorf("store: decode components for %s: %w", task.JiraKey, err)
		}
		if err := json.Unmarshal([]byte(targetBranches), &task.TargetBranches); err != nil {
			return nil, fmt.Errorf("store: decode target branches for %s: %w", task.JiraKey, err)
		}
		task.CreatedAt, err = parseTime(createdAt)
		if err != nil {
			return nil, fmt.Errorf("store: parse created_at for %s: %w", task.JiraKey, err)
		}
		task.UpdatedAt, err = parseTime(updatedAt)
		if err != nil {
			return nil, fmt.Errorf("store: parse updated_at for %s: %w", task.JiraKey, err)
		}
		tasks = append(tasks, task)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list tasks: %w", err)
	}
	return tasks, nil
}

// GetTask returns one task by id.
func (s *Store) GetTask(ctx context.Context, id string) (Task, bool, error) {
	var task Task
	var labels, components, targetBranches, createdAt, updatedAt string
	err := s.db.QueryRowContext(ctx, `
SELECT id, project_id, type, jira_key, status, summary, jira_status,
       jira_status_category, issue_type, priority, labels, components,
       target_branches, url, jira_created, created_at, updated_at
FROM tasks WHERE id = ?`, id).Scan(
		&task.ID, &task.ProjectID, &task.Type, &task.JiraKey, &task.Status, &task.Summary,
		&task.JiraStatus, &task.JiraStatusCategory, &task.IssueType, &task.Priority,
		&labels, &components, &targetBranches, &task.URL, &task.JiraCreated,
		&createdAt, &updatedAt)
	if err == sql.ErrNoRows {
		return Task{}, false, nil
	}
	if err != nil {
		return Task{}, false, fmt.Errorf("store: get task: %w", err)
	}
	if err := json.Unmarshal([]byte(labels), &task.Labels); err != nil {
		return Task{}, false, fmt.Errorf("store: decode labels: %w", err)
	}
	if err := json.Unmarshal([]byte(components), &task.Components); err != nil {
		return Task{}, false, fmt.Errorf("store: decode components: %w", err)
	}
	if err := json.Unmarshal([]byte(targetBranches), &task.TargetBranches); err != nil {
		return Task{}, false, fmt.Errorf("store: decode target branches: %w", err)
	}
	task.CreatedAt, err = parseTime(createdAt)
	if err != nil {
		return Task{}, false, fmt.Errorf("store: parse created_at: %w", err)
	}
	task.UpdatedAt, err = parseTime(updatedAt)
	if err != nil {
		return Task{}, false, fmt.Errorf("store: parse updated_at: %w", err)
	}
	return task, true, nil
}

func encodeList(values []string) (string, error) {
	if values == nil {
		values = []string{}
	}
	data, err := json.Marshal(values)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}

func parseTime(value string) (time.Time, error) {
	return time.Parse(time.RFC3339, value)
}

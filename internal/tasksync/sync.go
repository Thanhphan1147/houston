// Package tasksync fetches the eligible Jira tickets of each configured
// project and stores them as queued implementation tasks.
package tasksync

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/Thanhphan1147/houston/internal/config"
	"github.com/Thanhphan1147/houston/internal/jira"
	"github.com/Thanhphan1147/houston/internal/store"
)

// Searcher is the part of the Jira client tasksync needs.
type Searcher interface {
	SearchAll(ctx context.Context, jql string, fields []string, max int) ([]jira.Issue, error)
}

// Options tunes a sync run.
type Options struct {
	// Only restricts the run to one project id.
	Only string
	// Max is the maximum number of issues fetched per project (0 = client default).
	Max int
	// Now is the clock; nil means time.Now.
	Now func() time.Time
}

// ProjectReport is the outcome of syncing one project.
type ProjectReport struct {
	Project config.Project
	Tasks   []store.Task
	Stats   store.Stats
	Err     error
}

// Report is the outcome of a sync run.
type Report struct {
	Projects []ProjectReport
}

// Failed reports whether any project failed.
func (r Report) Failed() bool {
	for _, project := range r.Projects {
		if project.Err != nil {
			return true
		}
	}
	return false
}

// TaskID returns the stable id of a task: a SHA-256 over project, Jira key,
// task type, target branches and signature, truncated to 16 hex characters.
// At discovery time the signature is empty (there is no review state yet).
func TaskID(projectID, jiraKey, taskType string, targetBranches []string, signature string) string {
	key := strings.Join([]string{
		projectID,
		jiraKey,
		taskType,
		strings.Join(targetBranches, ","),
		signature,
	}, "\x00")
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:8])
}

// Run fetches the eligible tickets of every selected project and saves them as
// implementation tasks in st. A failure in one project does not stop the
// others; it is recorded on that project's report.
func Run(ctx context.Context, projects []config.Project, searcher Searcher, st *store.Store, opts Options) (Report, error) {
	if searcher == nil {
		return Report{}, fmt.Errorf("tasksync: searcher is required")
	}
	if st == nil {
		return Report{}, fmt.Errorf("tasksync: store is required")
	}

	selected := projects
	if opts.Only != "" {
		selected = nil
		for _, project := range projects {
			if project.ID == opts.Only {
				selected = append(selected, project)
			}
		}
		if len(selected) == 0 {
			return Report{}, fmt.Errorf("tasksync: project %q is not configured", opts.Only)
		}
	}

	now := time.Now
	if opts.Now != nil {
		now = opts.Now
	}
	timestamp := now().UTC().Truncate(time.Second)

	report := Report{Projects: make([]ProjectReport, 0, len(selected))}
	for _, project := range selected {
		pr := ProjectReport{Project: project}
		issues, err := searcher.SearchAll(ctx, project.JQL(), jira.DefaultFields, opts.Max)
		if err != nil {
			pr.Err = fmt.Errorf("search %s: %w", project.ID, err)
			report.Projects = append(report.Projects, pr)
			continue
		}

		targetBranches := []string{project.BaseRef}
		tasks := make([]store.Task, 0, len(issues))
		for _, issue := range issues {
			tasks = append(tasks, store.Task{
				ID:                 TaskID(project.ID, issue.Key, store.TaskTypeImplement, targetBranches, ""),
				ProjectID:          project.ID,
				Type:               store.TaskTypeImplement,
				JiraKey:            issue.Key,
				Status:             store.TaskStatusQueued,
				Summary:            issue.Summary,
				JiraStatus:         issue.Status,
				JiraStatusCategory: issue.StatusCategory,
				IssueType:          issue.IssueType,
				Priority:           issue.Priority,
				Labels:             nonNil(issue.Labels),
				Components:         nonNil(issue.Components),
				TargetBranches:     targetBranches,
				URL:                issue.URL,
				JiraCreated:        issue.Created,
				CreatedAt:          timestamp,
				UpdatedAt:          timestamp,
			})
		}

		stats, err := st.SaveFetchedTasks(ctx, project.ID, tasks)
		if err != nil {
			pr.Err = fmt.Errorf("save %s: %w", project.ID, err)
			report.Projects = append(report.Projects, pr)
			continue
		}
		pr.Tasks = tasks
		pr.Stats = stats
		report.Projects = append(report.Projects, pr)
	}
	return report, nil
}

func nonNil(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

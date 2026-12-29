// Package config loads and validates the Houston project configuration from
// projects.yaml and builds the Jira search query for each project.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// DefaultJiraStatuses are the Jira statuses whose tickets Houston picks up
// when a project does not set jiraStatuses.
var DefaultJiraStatuses = []string{"Triaged", "In Progress"}

// Project is one entry of projects.yaml. The fields mirror the Project box of
// the Houston Project & Task model.
type Project struct {
	// ID is the project slug (lowercase letters, digits and dashes).
	ID string `yaml:"id"`
	// Name is the display name.
	Name string `yaml:"name"`
	// Type is the artifact kind: charm or snap.
	Type string `yaml:"type"`
	// Repo is the GitHub repository URL.
	Repo string `yaml:"repo"`
	// LocalDir is the local checkout path (supports ~).
	LocalDir string `yaml:"localDir"`
	// JiraComponent filters tickets by Jira component.
	JiraComponent string `yaml:"jiraComponent"`
	// JiraLabels filters tickets: every label must match.
	JiraLabels []string `yaml:"jiraLabels"`
	// JiraStatuses are the Jira statuses that make a ticket eligible.
	// Defaults to Triaged, In Progress.
	JiraStatuses []string `yaml:"jiraStatuses"`
	// BaseRef is the base branch (default main).
	BaseRef string `yaml:"baseRef"`
	// MaintainedBranches are the branches kept in sync (default [baseRef]).
	MaintainedBranches []string `yaml:"maintainedBranches"`
	// WorktreesDir is the worktree root path (default <localDir>/.worktrees).
	WorktreesDir string `yaml:"worktreesDir"`
	// DeploymentRepo and DeploymentPath point at the staging deployment.
	DeploymentRepo string `yaml:"deploymentRepo"`
	DeploymentPath string `yaml:"deploymentPath"`
}

type file struct {
	Projects []Project `yaml:"projects"`
}

var slugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// Load reads and validates a projects.yaml file.
func Load(path string) ([]Project, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	projects, err := Parse(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return projects, nil
}

// Parse parses and validates the content of a projects.yaml file. Unknown
// fields are rejected so typos in the configuration do not go unnoticed.
func Parse(data []byte) ([]Project, error) {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	var f file
	if err := dec.Decode(&f); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("parse projects: at least one project is required")
		}
		return nil, fmt.Errorf("parse projects: %w", err)
	}
	if len(f.Projects) == 0 {
		return nil, fmt.Errorf("parse projects: at least one project is required")
	}

	seen := make(map[string]bool, len(f.Projects))
	projects := make([]Project, 0, len(f.Projects))
	for i := range f.Projects {
		p := f.Projects[i]
		if err := p.applyDefaults(); err != nil {
			return nil, fmt.Errorf("projects[%d]: %w", i, err)
		}
		if err := p.validate(); err != nil {
			return nil, fmt.Errorf("projects[%d] (%s): %w", i, p.ID, err)
		}
		if seen[p.ID] {
			return nil, fmt.Errorf("projects[%d]: duplicate project id %q", i, p.ID)
		}
		seen[p.ID] = true
		projects = append(projects, p)
	}
	return projects, nil
}

func (p *Project) applyDefaults() error {
	p.ID = strings.TrimSpace(p.ID)
	p.Name = strings.TrimSpace(p.Name)
	p.Type = strings.TrimSpace(p.Type)
	p.Repo = strings.TrimSpace(p.Repo)
	p.JiraComponent = strings.TrimSpace(p.JiraComponent)
	p.BaseRef = strings.TrimSpace(p.BaseRef)
	p.DeploymentRepo = strings.TrimSpace(p.DeploymentRepo)
	p.DeploymentPath = strings.TrimSpace(p.DeploymentPath)

	expandedDir, err := expandPath(p.LocalDir)
	if err != nil {
		return fmt.Errorf("localDir: %w", err)
	}
	p.LocalDir = expandedDir

	expandedWorktrees, err := expandPath(p.WorktreesDir)
	if err != nil {
		return fmt.Errorf("worktreesDir: %w", err)
	}
	p.WorktreesDir = expandedWorktrees

	if p.BaseRef == "" {
		p.BaseRef = "main"
	}
	if len(p.JiraStatuses) == 0 {
		p.JiraStatuses = append([]string(nil), DefaultJiraStatuses...)
	}
	for i := range p.JiraStatuses {
		p.JiraStatuses[i] = strings.TrimSpace(p.JiraStatuses[i])
	}
	if len(p.MaintainedBranches) == 0 {
		p.MaintainedBranches = []string{p.BaseRef}
	}
	for i := range p.MaintainedBranches {
		p.MaintainedBranches[i] = strings.TrimSpace(p.MaintainedBranches[i])
	}
	if len(p.JiraLabels) > 0 {
		labels := make([]string, 0, len(p.JiraLabels))
		for _, label := range p.JiraLabels {
			label = strings.TrimSpace(label)
			if label != "" {
				labels = append(labels, label)
			}
		}
		p.JiraLabels = labels
	}
	if p.LocalDir != "" && p.WorktreesDir == "" {
		p.WorktreesDir = filepath.Join(p.LocalDir, ".worktrees")
	}
	return nil
}

func (p Project) validate() error {
	if p.ID == "" {
		return fmt.Errorf("id is required")
	}
	if !slugPattern.MatchString(p.ID) {
		return fmt.Errorf("id %q must be lowercase letters, digits and dashes", p.ID)
	}
	if p.Name == "" {
		return fmt.Errorf("name is required")
	}
	if p.Type != "charm" && p.Type != "snap" {
		return fmt.Errorf("type %q must be charm or snap", p.Type)
	}
	if p.Repo == "" {
		return fmt.Errorf("repo is required")
	}
	if p.JiraComponent == "" {
		return fmt.Errorf("jiraComponent is required")
	}
	if len(p.JiraStatuses) == 0 {
		return fmt.Errorf("jiraStatuses must not be empty")
	}
	for _, status := range p.JiraStatuses {
		if status == "" {
			return fmt.Errorf("jiraStatuses must not contain an empty value")
		}
	}
	if len(p.MaintainedBranches) == 0 {
		return fmt.Errorf("maintainedBranches must not be empty")
	}
	for _, branch := range p.MaintainedBranches {
		if branch == "" {
			return fmt.Errorf("maintainedBranches must not contain an empty value")
		}
	}
	return nil
}

// JQL returns the Jira search query that selects the tickets eligible for
// this project: assigned to the current user, in the project's Jira
// component, carrying every configured label and in one of the configured
// statuses.
func (p Project) JQL() string {
	clauses := []string{"assignee = currentUser()"}
	if p.JiraComponent != "" {
		clauses = append(clauses, "component = "+quote(p.JiraComponent))
	}
	for _, label := range p.JiraLabels {
		if label != "" {
			clauses = append(clauses, "labels = "+quote(label))
		}
	}
	if len(p.JiraStatuses) > 0 {
		quoted := make([]string, 0, len(p.JiraStatuses))
		for _, status := range p.JiraStatuses {
			quoted = append(quoted, quote(status))
		}
		clauses = append(clauses, "status in ("+strings.Join(quoted, ", ")+")")
	}
	return strings.Join(clauses, " AND ") + " ORDER BY priority DESC, created ASC"
}

func quote(value string) string {
	escaped := strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(value)
	return `"` + escaped + `"`
}

func expandPath(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", nil
	}
	if path == "~" || strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("resolve home directory: %w", err)
		}
		if path == "~" {
			return home, nil
		}
		return filepath.Join(home, path[2:]), nil
	}
	return path, nil
}

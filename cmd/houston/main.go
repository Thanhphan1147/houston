// Command houston discovers the eligible Jira tickets of each configured
// project and stores them as tasks in a SQLite database.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/Thanhphan1147/houston/internal/config"
	"github.com/Thanhphan1147/houston/internal/jira"
	"github.com/Thanhphan1147/houston/internal/store"
	"github.com/Thanhphan1147/houston/internal/tasksync"
)

const version = "0.1.0"

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "houston:", err)
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		printUsage(stderr)
		return fmt.Errorf("a command is required")
	}
	switch args[0] {
	case "version", "--version", "-v":
		fmt.Fprintf(stdout, "houston %s\n", version)
		return nil
	case "help", "--help", "-h":
		printUsage(stdout)
		return nil
	case "sync":
		return runSync(args[1:], stdout, stderr)
	case "tasks":
		return runTasks(args[1:], stdout, stderr)
	default:
		printUsage(stderr)
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func printUsage(w io.Writer) {
	fmt.Fprint(w, `usage: houston <command> [flags]

commands:
  sync     fetch eligible Jira tickets for every project and save them as tasks
  tasks    list the tasks stored in the database
  version  print the version

run "houston <command> -h" for the flags of a command.
`)
}

func runSync(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("sync", flag.ContinueOnError)
	fs.SetOutput(stderr)
	configPath := fs.String("config", "projects.yaml", "path to the projects.yaml configuration")
	dbPath := fs.String("db", defaultDBPath(), "SQLite database path (default $HOUSTON_DB or ~/.local/share/houston/houston.db)")
	only := fs.String("project", "", "only sync this project id")
	maxIssues := fs.Int("max", 500, "maximum number of tickets fetched per project")
	envFile := fs.String("env-file", ".env", "optional .env file holding the Jira credentials")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("sync: unexpected argument %q", fs.Arg(0))
	}
	if err := loadDotEnv(*envFile); err != nil {
		return err
	}

	projects, err := config.Load(*configPath)
	if err != nil {
		return err
	}
	client, err := jiraFromEnv()
	if err != nil {
		return err
	}
	st, err := store.Open(*dbPath)
	if err != nil {
		return err
	}
	defer st.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	selected := len(projects)
	if *only != "" {
		selected = 1
	}
	fmt.Fprintf(stdout, "syncing %d project(s) from %s\n", selected, *configPath)

	report, err := tasksync.Run(ctx, projects, client, st, tasksync.Options{Only: *only, Max: *maxIssues})
	if err != nil {
		return err
	}

	total := 0
	failures := 0
	for _, project := range report.Projects {
		if project.Err != nil {
			failures++
			fmt.Fprintf(stderr, "%s: ERROR %v\n", project.Project.ID, project.Err)
			continue
		}
		total += project.Stats.Total
		fmt.Fprintf(stdout, "%s: %d fetched, %d new, %d updated, %d removed\n",
			project.Project.ID, len(project.Tasks), project.Stats.Inserted, project.Stats.Updated, project.Stats.Removed)
		for _, task := range project.Tasks {
			fmt.Fprintf(stdout, "  %-10s %-13s %-9s %-7s %s\n",
				task.JiraKey, task.JiraStatus, task.Type, task.Status, truncate(task.Summary, 70))
		}
	}
	fmt.Fprintf(stdout, "db now holds %d task(s) for the synced project(s) in %s\n", total, *dbPath)
	if failures > 0 {
		return fmt.Errorf("%d project(s) failed", failures)
	}
	return nil
}

func runTasks(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("tasks", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dbPath := fs.String("db", defaultDBPath(), "SQLite database path (default $HOUSTON_DB or ~/.local/share/houston/houston.db)")
	project := fs.String("project", "", "only list this project id")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("tasks: unexpected argument %q", fs.Arg(0))
	}

	st, err := store.Open(*dbPath)
	if err != nil {
		return err
	}
	defer st.Close()

	tasks, err := st.ListTasks(context.Background(), *project)
	if err != nil {
		return err
	}
	if len(tasks) == 0 {
		fmt.Fprintln(stdout, "no tasks")
		return nil
	}

	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tPROJECT\tJIRA\tTYPE\tSTATUS\tJIRA STATUS\tTARGET\tSUMMARY")
	for _, task := range tasks {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
			task.ID, task.ProjectID, task.JiraKey, task.Type, task.Status,
			task.JiraStatus, strings.Join(task.TargetBranches, ","), truncate(task.Summary, 60))
	}
	if err := w.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "%d task(s) in %s\n", len(tasks), *dbPath)
	return nil
}

func jiraFromEnv() (*jira.Client, error) {
	cfg, err := jira.ConfigFromEnv()
	if err != nil {
		return nil, err
	}
	return jira.New(cfg)
}

func defaultDBPath() string {
	if path := strings.TrimSpace(os.Getenv("HOUSTON_DB")); path != "" {
		return expandHome(path)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "houston.db"
	}
	return filepath.Join(home, ".local", "share", "houston", "houston.db")
}

func expandHome(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return path
		}
		if path == "~" {
			return home
		}
		return filepath.Join(home, path[2:])
	}
	return path
}

// loadDotEnv loads KEY=VALUE pairs from path into the environment for keys
// that are not already set. A missing file is not an error.
func loadDotEnv(path string) error {
	if strings.TrimSpace(path) == "" {
		return nil
	}
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		if len(value) >= 2 {
			if (value[0] == '"' && value[len(value)-1] == '"') || (value[0] == '\'' && value[len(value)-1] == '\'') {
				value = value[1 : len(value)-1]
			}
		}
		if key == "" {
			continue
		}
		if _, exists := os.LookupEnv(key); exists {
			continue
		}
		if err := os.Setenv(key, value); err != nil {
			return fmt.Errorf("set %s: %w", key, err)
		}
	}
	return scanner.Err()
}

func truncate(value string, max int) string {
	runes := []rune(value)
	if len(runes) <= max {
		return value
	}
	if max <= 1 {
		return string(runes[:max])
	}
	return string(runes[:max-1]) + "…"
}

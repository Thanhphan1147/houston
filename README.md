# Houston

Houston turns Jira tickets into tasks and hands them to agents. The Go service
watches the tracked tickets of each project, derives the list of runnable tasks
from their state and exposes them to Hermes agents, which execute a task and
report back.

This repository is built in steps. **Step 1 (this branch):** project
configuration, Jira ticket discovery and storage of the fetched tickets as
tasks in SQLite.

## What step 1 does

1. Reads `projects.yaml`: one entry per project (repo, local checkout, Jira
   component and labels, branches, deployment location).
2. Builds the Jira query for each project:

   ```
   assignee = currentUser()
   AND component = "<jiraComponent>"
   AND labels = "<label>"          # repeated: every configured label must match
   AND status in ("Triaged", "In Progress")
   ORDER BY priority DESC, created ASC
   ```

   Statuses are the default and can be overridden per project with
   `jiraStatuses`.
3. Searches Jira Cloud (`/rest/api/3/search/jql`, paging through
   `nextPageToken`) and saves every ticket as a queued `implement` task in
   SQLite.
4. Re-running is idempotent: known tasks are refreshed (status and
   `created_at` are preserved), new tickets are inserted, and implementation
   tasks whose Jira key no longer matches the query are removed.

## Configuration

```sh
cp projects.example.yaml projects.yaml
$EDITOR projects.yaml
```

`projects.yaml` is gitignored. Each project mirrors the Project box of the
Houston Project & Task model:

- `id` (project slug), `name`, `type` (`charm` or `snap`)
- `repo` (GitHub URL), `localDir` (local checkout, `~` allowed)
- `jiraComponent`, `jiraLabels` (all must match — optional), `jiraStatuses`
  (optional, default `[Triaged, In Progress]`)
- `baseRef` (default `main`), `maintainedBranches` (default `[baseRef]`)
- `worktreesDir` (default `<localDir>/.worktrees`)
- `deploymentRepo`, `deploymentPath` (optional)

Unknown fields are rejected so typos do not go unnoticed.

### Jira credentials

`JIRA_BASE_URL`, `JIRA_USER_EMAIL` (or `JIRA_EMAIL`) and `JIRA_API_TOKEN` are
read from the environment, or from a `.env` file in the working directory (or
the path given with `-env-file`). Existing environment variables win.

## Usage

```sh
go build -o bin/houston ./cmd/houston

bin/houston sync                          # all projects from ./projects.yaml
bin/houston sync -config projects.yaml -project haproxy-operator
bin/houston tasks                         # list the stored tasks
bin/houston tasks -project haproxy-operator
```

Flags: `-db` (default `$HOUSTON_DB` or `~/.local/share/houston/houston.db`),
`-max` (max tickets fetched per project, default 500), `-env-file` (default
`.env`).

`sync` prints, per project, how many tickets were fetched and how many tasks
were inserted/updated/removed, followed by one line per ticket. A failure in
one project is reported and does not stop the others; the command exits
non-zero if any project failed.

## SQLite schema

One `tasks` table. The columns cover the Task fields that exist at discovery
time; branches, attempts, `dependsOn`, questions and PRs are added by later
steps.

| column | meaning |
| --- | --- |
| `id` | stable task id: SHA-256 of project, Jira key, type, target branches, signature (16 hex chars) |
| `project_id`, `type`, `jira_key`, `status` | `implement`, `queued` at discovery; task identity is the id |
| `summary`, `jira_status`, `jira_status_category`, `issue_type`, `priority`, `url`, `jira_created` | Jira ticket fields |
| `labels`, `components`, `target_branches` | JSON arrays of strings |
| `created_at`, `updated_at` | RFC 3339 timestamps |

`target_branches` is `[baseRef]` at discovery; later steps narrow/extend it.

## Layout

```
cmd/houston/         CLI (sync, tasks, version)
internal/config/     projects.yaml loading, defaults, validation, JQL builder
internal/jira/       Jira Cloud REST client: /rest/api/3/search/jql + pagination
internal/store/      SQLite task store (modernc.org/sqlite, pure Go)
internal/tasksync/   fetch + map + save orchestration
```

## Jira client choice

There are Go Jira libraries — `github.com/ctreminiom/go-atlassian/v2` (v2.12.0,
supports the new `POST /rest/api/3/search/jql` via `SearchJQL`) and
`github.com/andygrunwald/go-jira/v2` — but step 1 needs exactly one endpoint
(an authenticated, paginated JQL search), so `internal/jira` is a small typed
client on `/rest/api/3/search/jql` with no Jira dependency. Swapping it for
go-atlassian later stays contained in `internal/jira`.

## Tests

```sh
go vet ./...
go test ./...
```

Tests cover config parsing/validation/JQL building, the Jira client
(pagination, auth, field mapping, errors) against `httptest`, the SQLite store
(insert/update/prune, status preservation, project isolation), the sync
orchestration, and the CLI end to end.

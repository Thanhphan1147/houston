# Houston

Houston turns Jira tickets into tasks and hands them to agents. The service is
built in Rust, one step at a time.

**Step 1 (this branch):** load the `projects.yaml` configuration and print the
configured projects.

## Usage

```sh
cargo run -- --config projects.yaml     # or: cargo run (defaults to projects.yaml)
cargo run -- --help
```

Start from the example configuration (the real `projects.yaml` is gitignored
because it holds host-specific paths):

```sh
cp projects.example.yaml projects.yaml
```

Output:

```
4 project(s) from projects.yaml

haproxy-operator — HAProxy Operator (charm)
  repo: https://github.com/canonical/haproxy-operator
  localDir: ~/Canonical/haproxy-operator
  jira: component "HAProxy", labels [houston]
  baseRef: main
  maintainedBranches: main
  worktreesDir: ~/Canonical/haproxy-operator/.worktrees
  deployment: https://github.com/canonical/platform-engineering-deployments → deployments/haproxy/ps7/staging
...
```

## Configuration

`projects.yaml` has one entry per project, mirroring the Project box of the
Houston Project & Task model:

| field | required | meaning |
| --- | --- | --- |
| `id` | yes | project slug |
| `name` | yes | display name |
| `type` | yes | artifact kind: `charm` or `snap` |
| `repo` | yes | GitHub repository URL |
| `localDir` | yes | local checkout path |
| `jiraComponent` | yes | Jira component filter |
| `jiraLabels` | no | Jira labels — all must match |
| `baseRef` | no | base branch (default `main`) |
| `maintainedBranches` | no | branches kept in sync |
| `worktreesDir` | no | worktree root path |
| `deploymentRepo` | no | deployment repository URL |
| `deploymentPath` | no | staging path inside the deployment repository |

Unknown fields are rejected so typos do not go unnoticed.

## Layout

```
src/main.rs      CLI (--config, --help, --version)
src/lib.rs       library crate root (config + report modules)
src/config.rs    projects.yaml types, loading and parsing + unit tests (inline #[cfg(test)] mod tests)
src/report.rs    project report rendering + unit tests (inline #[cfg(test)] mod tests)
tests/cli.rs     end-to-end CLI tests
projects.example.yaml
.github/workflows/ci.yml  CI: cargo fmt --check, cargo clippy, cargo test
```

## Tests

```sh
cargo fmt --check
cargo clippy --all-targets -- -D warnings
cargo test
```

CI (`.github/workflows/ci.yml`) runs the three commands above on every push to
`main` and every pull request.

Unit tests live inline in the modules they test (`#[cfg(test)] mod tests` in
`src/config.rs` and `src/report.rs`); `tests/cli.rs` is the end-to-end test of
the binary.

Covers config parsing (defaults, all fields, unknown/missing fields, read
errors), report rendering, and the CLI end to end (`--config`, default
`projects.yaml`, `--help`, `--version`, bad arguments and bad YAML).

## Next steps

- Jira ticket discovery per project
- Storing fetched tickets as tasks in SQLite
- Agent task API

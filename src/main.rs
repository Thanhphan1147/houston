mod config;

use config::{Config, Project};
use std::path::{Path, PathBuf};
use std::process::ExitCode;

const USAGE: &str = "\
usage: houston [--config <PATH>]

Load the Houston project configuration and print the configured projects.

options:
  -c, --config <PATH>  path to projects.yaml (default: projects.yaml)
  -h, --help           show this help
  -V, --version        show the version
";

fn main() -> ExitCode {
    match run(std::env::args().skip(1)) {
        Ok(()) => ExitCode::SUCCESS,
        Err(message) => {
            eprintln!("houston: {message}");
            ExitCode::FAILURE
        }
    }
}

fn run<I: Iterator<Item = String>>(args: I) -> Result<(), String> {
    let mut config_path: Option<PathBuf> = None;
    let mut args = args.peekable();

    while let Some(arg) = args.next() {
        match arg.as_str() {
            "-h" | "--help" => {
                print!("{USAGE}");
                return Ok(());
            }
            "-V" | "--version" => {
                println!("houston {}", env!("CARGO_PKG_VERSION"));
                return Ok(());
            }
            "-c" | "--config" => {
                let value = args
                    .next()
                    .ok_or_else(|| format!("option {arg} requires a path"))?;
                config_path = Some(PathBuf::from(value));
            }
            other => match other.strip_prefix("--config=") {
                Some(value) if !value.is_empty() => config_path = Some(PathBuf::from(value)),
                Some(_) => return Err("option --config requires a path".to_string()),
                None => return Err(format!("unexpected argument {other:?}\n\n{USAGE}")),
            },
        }
    }

    let path = config_path.unwrap_or_else(|| PathBuf::from("projects.yaml"));
    let config = Config::load(&path).map_err(|err| err.to_string())?;
    print!("{}", render(&config.projects, &path));
    Ok(())
}

/// Renders the configured projects as a short report, one block per project.
fn render(projects: &[Project], path: &Path) -> String {
    if projects.is_empty() {
        return format!("no projects configured in {}\n", path.display());
    }

    let mut out = format!("{} project(s) from {}\n", projects.len(), path.display());
    for project in projects {
        out.push('\n');
        out.push_str(&format!(
            "{} — {} ({})\n",
            project.id, project.name, project.kind
        ));
        out.push_str(&format!("  repo: {}\n", project.repo));
        out.push_str(&format!("  localDir: {}\n", project.local_dir));
        out.push_str(&format!(
            "  jira: component \"{}\", labels [{}]\n",
            project.jira_component,
            project.jira_labels.join(", ")
        ));
        out.push_str(&format!("  baseRef: {}\n", project.base_ref));
        if !project.maintained_branches.is_empty() {
            out.push_str(&format!(
                "  maintainedBranches: {}\n",
                project.maintained_branches.join(", ")
            ));
        }
        if let Some(worktrees_dir) = &project.worktrees_dir {
            out.push_str(&format!("  worktreesDir: {worktrees_dir}\n"));
        }
        match (&project.deployment_repo, &project.deployment_path) {
            (Some(repo), Some(deploy_path)) => {
                out.push_str(&format!("  deployment: {repo} → {deploy_path}\n"));
            }
            (Some(repo), None) => out.push_str(&format!("  deployment: {repo}\n")),
            (None, Some(deploy_path)) => {
                out.push_str(&format!("  deployment path: {deploy_path}\n"))
            }
            (None, None) => {}
        }
    }
    out
}

#[cfg(test)]
mod tests {
    use super::*;

    fn project(id: &str) -> Project {
        Project {
            id: id.to_string(),
            name: format!("Project {id}"),
            kind: "charm".to_string(),
            repo: format!("https://example.com/{id}"),
            local_dir: format!("~/src/{id}"),
            jira_component: "Comp".to_string(),
            jira_labels: vec!["houston".to_string()],
            base_ref: "main".to_string(),
            maintained_branches: vec!["main".to_string()],
            worktrees_dir: Some(format!("~/src/{id}/.worktrees")),
            deployment_repo: None,
            deployment_path: None,
        }
    }

    #[test]
    fn renders_projects() {
        let projects = vec![project("p1"), project("p2")];
        let text = render(&projects, Path::new("projects.yaml"));
        let expected = "\
2 project(s) from projects.yaml

p1 — Project p1 (charm)
  repo: https://example.com/p1
  localDir: ~/src/p1
  jira: component \"Comp\", labels [houston]
  baseRef: main
  maintainedBranches: main
  worktreesDir: ~/src/p1/.worktrees

p2 — Project p2 (charm)
  repo: https://example.com/p2
  localDir: ~/src/p2
  jira: component \"Comp\", labels [houston]
  baseRef: main
  maintainedBranches: main
  worktreesDir: ~/src/p2/.worktrees
";
        assert_eq!(text, expected);
    }

    #[test]
    fn renders_empty_project_list() {
        let text = render(&[], Path::new("projects.yaml"));
        assert_eq!(text, "no projects configured in projects.yaml\n");
    }
}

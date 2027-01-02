use serde::Deserialize;
use std::fmt;
use std::fs;
use std::path::{Path, PathBuf};

/// The contents of projects.yaml.
#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct Config {
    pub projects: Vec<Project>,
}

/// One project entry. The fields mirror the Project box of the Houston
/// Project & Task model.
#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
#[serde(deny_unknown_fields, rename_all = "camelCase")]
pub struct Project {
    /// Project slug, e.g. haproxy-operator.
    pub id: String,
    /// Display name.
    pub name: String,
    /// Artifact kind: charm or snap.
    #[serde(rename = "type")]
    pub kind: String,
    /// GitHub repository URL.
    pub repo: String,
    /// Local checkout path.
    pub local_dir: String,
    /// Jira component filter.
    pub jira_component: String,
    /// Jira labels filter: all must match.
    #[serde(default)]
    pub jira_labels: Vec<String>,
    /// Base branch (default: main).
    #[serde(default = "default_base_ref")]
    pub base_ref: String,
    /// Branches kept in sync.
    #[serde(default)]
    pub maintained_branches: Vec<String>,
    /// Worktree root path.
    #[serde(default)]
    pub worktrees_dir: Option<String>,
    /// Deployment repository URL.
    #[serde(default)]
    pub deployment_repo: Option<String>,
    /// Staging path inside the deployment repository.
    #[serde(default)]
    pub deployment_path: Option<String>,
}

fn default_base_ref() -> String {
    "main".to_string()
}

#[derive(Debug)]
pub enum Error {
    Read {
        path: PathBuf,
        source: std::io::Error,
    },
    Parse {
        path: PathBuf,
        source: serde_yaml_ng::Error,
    },
}

impl fmt::Display for Error {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Error::Read { path, source } => write!(f, "read {}: {source}", path.display()),
            Error::Parse { path, source } => write!(f, "parse {}: {source}", path.display()),
        }
    }
}

impl std::error::Error for Error {
    fn source(&self) -> Option<&(dyn std::error::Error + 'static)> {
        match self {
            Error::Read { source, .. } => Some(source),
            Error::Parse { source, .. } => Some(source),
        }
    }
}

impl Config {
    /// Reads and parses a projects.yaml file.
    pub fn load(path: &Path) -> Result<Self, Error> {
        let text = fs::read_to_string(path).map_err(|source| Error::Read {
            path: path.to_path_buf(),
            source,
        })?;
        Self::parse(&text).map_err(|source| Error::Parse {
            path: path.to_path_buf(),
            source,
        })
    }

    /// Parses the YAML text of a projects.yaml file.
    pub fn parse(text: &str) -> Result<Self, serde_yaml_ng::Error> {
        serde_yaml_ng::from_str(text)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn project_yaml(id: &str) -> String {
        format!(
            "- id: {id}\n  name: Project {id}\n  type: charm\n  repo: https://example.com/{id}\n  localDir: ~/src/{id}\n  jiraComponent: Comp\n  jiraLabels: [houston]\n"
        )
    }

    #[test]
    fn parses_projects_and_defaults() {
        let yaml = format!(
            "projects:\n{}",
            project_yaml("p1")
                .lines()
                .map(|l| format!("  {l}\n"))
                .collect::<String>()
        );
        let config = Config::parse(&yaml).expect("parse");
        assert_eq!(config.projects.len(), 1);
        let p = &config.projects[0];
        assert_eq!(p.id, "p1");
        assert_eq!(p.name, "Project p1");
        assert_eq!(p.kind, "charm");
        assert_eq!(p.repo, "https://example.com/p1");
        assert_eq!(p.local_dir, "~/src/p1");
        assert_eq!(p.jira_component, "Comp");
        assert_eq!(p.jira_labels, vec!["houston"]);
        assert_eq!(p.base_ref, "main");
        assert!(p.maintained_branches.is_empty());
        assert_eq!(p.worktrees_dir, None);
        assert_eq!(p.deployment_repo, None);
        assert_eq!(p.deployment_path, None);
    }

    #[test]
    fn parses_all_fields() {
        let yaml = r#"
projects:
  - id: haproxy-operator
    name: HAProxy Operator
    type: snap
    repo: https://github.com/canonical/haproxy-operator
    localDir: /src/haproxy-operator
    jiraComponent: HAProxy
    jiraLabels: [houston, automation]
    baseRef: 2.8
    maintainedBranches: [2.8, 2.9]
    worktreesDir: /src/haproxy-operator/.worktrees
    deploymentRepo: https://github.com/canonical/deployments
    deploymentPath: deployments/haproxy/staging
"#;
        let config = Config::parse(yaml).expect("parse");
        let p = &config.projects[0];
        assert_eq!(p.kind, "snap");
        assert_eq!(p.jira_labels, vec!["houston", "automation"]);
        assert_eq!(p.base_ref, "2.8");
        assert_eq!(p.maintained_branches, vec!["2.8", "2.9"]);
        assert_eq!(
            p.worktrees_dir.as_deref(),
            Some("/src/haproxy-operator/.worktrees")
        );
        assert_eq!(
            p.deployment_repo.as_deref(),
            Some("https://github.com/canonical/deployments")
        );
        assert_eq!(
            p.deployment_path.as_deref(),
            Some("deployments/haproxy/staging")
        );
    }

    #[test]
    fn rejects_unknown_fields() {
        let yaml = format!(
            "projects:\n{}",
            project_yaml("p1")
                .lines()
                .map(|l| format!("  {l}\n"))
                .collect::<String>()
        )
        .replace("jiraLabels:", "jiraLabel:");
        let err = Config::parse(&yaml).expect_err("unknown field should fail");
        assert!(
            err.to_string().contains("jiraLabel"),
            "unexpected error: {err}"
        );
    }

    #[test]
    fn rejects_missing_required_field() {
        let yaml = "projects:\n  - id: p1\n    name: P1\n    type: charm\n";
        assert!(Config::parse(yaml).is_err());
    }

    #[test]
    fn load_missing_file() {
        let err = Config::load(Path::new("/nonexistent/projects.yaml")).expect_err("missing file");
        assert!(err.to_string().contains("read /nonexistent/projects.yaml"));
    }
}

use serde::Deserialize;
use std::fs;
use std::path::{Path, PathBuf};
use thiserror::Error;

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

/// Errors returned when loading projects.yaml.
#[derive(Debug, Error)]
pub enum Error {
    #[error("read {path}: {source}")]
    Read {
        path: PathBuf,
        #[source]
        source: std::io::Error,
    },
    #[error("parse {path}: {source}")]
    Parse {
        path: PathBuf,
        #[source]
        source: serde_yaml_ng::Error,
    },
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

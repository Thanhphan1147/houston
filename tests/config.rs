use houston::config::Config;
use std::path::Path;

fn project_yaml(id: &str) -> String {
    format!(
        "- id: {id}\n  name: Project {id}\n  type: charm\n  repo: https://example.com/{id}\n  localDir: ~/src/{id}\n  jiraComponent: Comp\n  jiraLabels: [houston]\n"
    )
}

fn projects_yaml(id: &str) -> String {
    format!(
        "projects:\n{}",
        project_yaml(id)
            .lines()
            .map(|line| format!("  {line}\n"))
            .collect::<String>()
    )
}

#[test]
fn parses_projects_and_defaults() {
    let config = Config::parse(&projects_yaml("p1")).expect("parse");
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
    let yaml = projects_yaml("p1").replace("jiraLabels:", "jiraLabel:");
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

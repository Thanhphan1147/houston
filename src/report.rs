use crate::config::Project;
use std::path::Path;

/// Renders the configured projects as a short report, one block per project.
pub fn render(projects: &[Project], path: &Path) -> String {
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
                out.push_str(&format!("  deployment path: {deploy_path}\n"));
            }
            (None, None) => {}
        }
    }
    out
}

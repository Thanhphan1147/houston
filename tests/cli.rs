use std::fs;
use std::path::PathBuf;
use std::process::Command;

const SAMPLE: &str = r#"
projects:
  - id: haproxy-operator
    name: HAProxy Operator
    type: charm
    repo: https://github.com/canonical/haproxy-operator
    localDir: ~/Canonical/haproxy-operator
    jiraComponent: HAProxy
    jiraLabels: [houston]
  - id: ingress-configurator-operator
    name: Ingress Configurator Operator
    type: snap
    repo: https://github.com/canonical/ingress-configurator-operator
    localDir: ~/Canonical/ingress-configurator-operator
    jiraComponent: Ingress Configurator
    jiraLabels: [houston]
    baseRef: 2.0
"#;

fn temp_dir(name: &str) -> PathBuf {
    let dir = std::env::temp_dir().join(format!("houston-cli-{}-{name}", std::process::id()));
    let _ = fs::remove_dir_all(&dir);
    fs::create_dir_all(&dir).unwrap();
    dir
}

#[test]
fn prints_projects_from_config_flag() {
    let dir = temp_dir("config-flag");
    let config_path = dir.join("projects.yaml");
    fs::write(&config_path, SAMPLE).unwrap();

    let output = Command::new(env!("CARGO_BIN_EXE_houston"))
        .arg("--config")
        .arg(&config_path)
        .output()
        .expect("run houston");

    assert!(
        output.status.success(),
        "stderr: {}",
        String::from_utf8_lossy(&output.stderr)
    );
    let stdout = String::from_utf8(output.stdout).unwrap();
    for expected in [
        "2 project(s) from",
        "haproxy-operator — HAProxy Operator (charm)",
        "  repo: https://github.com/canonical/haproxy-operator",
        "  localDir: ~/Canonical/haproxy-operator",
        "  jira: component \"HAProxy\", labels [houston]",
        "  baseRef: main",
        "ingress-configurator-operator — Ingress Configurator Operator (snap)",
        "  baseRef: 2.0",
    ] {
        assert!(
            stdout.contains(expected),
            "missing {expected:?} in:\n{stdout}"
        );
    }
    // Optional fields that are not configured are not printed.
    assert!(!stdout.contains("deployment:"));
    assert!(!stdout.contains("worktreesDir:"));

    fs::remove_dir_all(&dir).unwrap();
}

#[test]
fn default_config_path_is_projects_yaml() {
    let dir = temp_dir("default-path");
    let output = Command::new(env!("CARGO_BIN_EXE_houston"))
        .current_dir(&dir)
        .output()
        .expect("run houston");

    assert!(!output.status.success());
    let stderr = String::from_utf8(output.stderr).unwrap();
    assert!(stderr.contains("read projects.yaml"), "stderr: {stderr}");

    fs::write(dir.join("projects.yaml"), SAMPLE).unwrap();
    let output = Command::new(env!("CARGO_BIN_EXE_houston"))
        .current_dir(&dir)
        .output()
        .expect("run houston");
    assert!(
        output.status.success(),
        "stderr: {}",
        String::from_utf8_lossy(&output.stderr)
    );
    assert!(
        String::from_utf8(output.stdout)
            .unwrap()
            .contains("2 project(s) from projects.yaml")
    );

    fs::remove_dir_all(&dir).unwrap();
}

#[test]
fn help_and_version() {
    let output = Command::new(env!("CARGO_BIN_EXE_houston"))
        .arg("--help")
        .output()
        .expect("run houston");
    assert!(output.status.success());
    let stdout = String::from_utf8(output.stdout).unwrap();
    assert!(stdout.contains("usage: houston [--config <PATH>]"));
    assert!(stdout.contains("--config <PATH>"));

    let output = Command::new(env!("CARGO_BIN_EXE_houston"))
        .arg("--version")
        .output()
        .expect("run houston");
    assert!(output.status.success());
    assert_eq!(
        String::from_utf8(output.stdout).unwrap().trim(),
        format!("houston {}", env!("CARGO_PKG_VERSION"))
    );
}

#[test]
fn bad_arguments_and_bad_yaml_fail() {
    let output = Command::new(env!("CARGO_BIN_EXE_houston"))
        .arg("bogus")
        .output()
        .expect("run houston");
    assert!(!output.status.success());
    assert!(
        String::from_utf8(output.stderr)
            .unwrap()
            .contains("unexpected argument")
    );

    let output = Command::new(env!("CARGO_BIN_EXE_houston"))
        .arg("--config")
        .output()
        .expect("run houston");
    assert!(!output.status.success());
    assert!(
        String::from_utf8(output.stderr)
            .unwrap()
            .contains("requires a path")
    );

    let dir = temp_dir("bad-yaml");
    let path = dir.join("projects.yaml");
    fs::write(
        &path,
        "projects:\n  - id: p1\n    name: P1\n    type: charm\n    jiraLabel: houston\n",
    )
    .unwrap();
    let output = Command::new(env!("CARGO_BIN_EXE_houston"))
        .arg("--config")
        .arg(&path)
        .output()
        .expect("run houston");
    assert!(!output.status.success());
    let stderr = String::from_utf8(output.stderr).unwrap();
    assert!(stderr.contains("parse"), "stderr: {stderr}");
    assert!(stderr.contains("jiraLabel"), "stderr: {stderr}");

    fs::remove_dir_all(&dir).unwrap();
}

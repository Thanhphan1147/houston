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
        "  - haproxy-operator — HAProxy Operator (charm) https://github.com/canonical/haproxy-operator",
        "  - ingress-configurator-operator — Ingress Configurator Operator (snap) https://github.com/canonical/ingress-configurator-operator",
    ] {
        assert!(
            stdout.contains(expected),
            "missing {expected:?} in:\n{stdout}"
        );
    }
    // The minimal CLI print does not expand optional or per-field details.
    assert!(!stdout.contains("  repo:"));
    assert!(!stdout.contains("  baseRef:"));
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
    assert!(
        stderr.contains(path.to_str().unwrap()),
        "parse error must name the file: {stderr}"
    );
    assert!(stderr.contains("jiraLabel"), "stderr: {stderr}");

    fs::remove_dir_all(&dir).unwrap();
}

#[test]
fn config_equals_forms_and_option_like_value() {
    let dir = temp_dir("config-equals");
    let config_path = dir.join("projects.yaml");
    fs::write(&config_path, SAMPLE).unwrap();

    for arg in [
        format!("--config={}", config_path.display()),
        format!("-c={}", config_path.display()),
    ] {
        let output = Command::new(env!("CARGO_BIN_EXE_houston"))
            .arg(&arg)
            .output()
            .expect("run houston");
        assert!(
            output.status.success(),
            "{arg} stderr: {}",
            String::from_utf8_lossy(&output.stderr)
        );
        assert!(
            String::from_utf8(output.stdout)
                .unwrap()
                .contains("2 project(s) from")
        );
    }

    let output = Command::new(env!("CARGO_BIN_EXE_houston"))
        .args(["--config", "--help"])
        .output()
        .expect("run houston");
    assert!(!output.status.success());
    assert!(output.stdout.is_empty(), "--help must not be swallowed");
    let stderr = String::from_utf8(output.stderr).unwrap();
    assert!(
        stderr.contains("option --config requires a path"),
        "stderr: {stderr}"
    );

    let output = Command::new(env!("CARGO_BIN_EXE_houston"))
        .args(["-c="])
        .output()
        .expect("run houston");
    assert!(!output.status.success());
    assert!(
        String::from_utf8(output.stderr)
            .unwrap()
            .contains("option -c= requires a path")
    );

    fs::remove_dir_all(&dir).unwrap();
}

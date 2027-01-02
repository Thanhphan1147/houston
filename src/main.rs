use houston::config::Config;
use std::path::{Path, PathBuf};
use std::process::ExitCode;

const USAGE: &str = "\
usage: houston [--config <PATH>]

Load the Houston project configuration and print the configured projects.

options:
  -c, --config <PATH>  path to projects.yaml (also --config=<PATH>; default: projects.yaml)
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
                let value = match args.peek() {
                    Some(value) if !value.starts_with('-') => value.clone(),
                    _ => return Err(format!("option {arg} requires a path")),
                };
                args.next();
                config_path = Some(PathBuf::from(value));
            }
            other => match other
                .strip_prefix("--config=")
                .or_else(|| other.strip_prefix("-c="))
            {
                Some(value) if !value.is_empty() => config_path = Some(PathBuf::from(value)),
                Some(_) => return Err(format!("option {other} requires a path")),
                None => return Err(format!("unexpected argument {other:?}\n\n{USAGE}")),
            },
        }
    }

    let path = config_path.unwrap_or_else(|| PathBuf::from("projects.yaml"));
    let config = Config::load(&path).map_err(|err| err.to_string())?;
    print_projects(&config, &path);
    Ok(())
}

fn print_projects(config: &Config, path: &Path) {
    if config.projects.is_empty() {
        println!("no projects configured in {}", path.display());
        return;
    }
    println!(
        "{} project(s) from {}",
        config.projects.len(),
        path.display()
    );
    for p in &config.projects {
        println!("  - {} — {} ({}) {}", p.id, p.name, p.kind, p.repo);
    }
}

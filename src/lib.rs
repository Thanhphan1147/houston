//! Houston's library crate: configuration loading and the project report.
//!
//! The binary (`src/main.rs`) is a thin CLI over these modules; tests live in
//! `tests/` so they exercise the public API of the library.

pub mod config;
pub mod report;

//! Builds and starts the Go side of the tests, `tools/pqc-compat-go`.

use std::fs;
use std::io::{BufRead, BufReader, Read};
use std::net::SocketAddr;
use std::path::{Path, PathBuf};
use std::process::{Child, ChildStdout, Command, Stdio};
use std::sync::OnceLock;

use crate::settings::Failure;

/// The compiled program, built once per test binary. The error is text, because every test that
/// needs the program reports it.
static PROGRAM: OnceLock<Result<PathBuf, String>> = OnceLock::new();

/// Creates an empty directory for the files of one test.
///
/// # Errors
///
/// Returns an error when the directory cannot be made.
pub fn directory(base: &str, test: &str) -> Result<PathBuf, Failure> {
    let path = Path::new(base).join(test);
    if path.exists() {
        fs::remove_dir_all(&path)?;
    }
    fs::create_dir_all(&path)?;
    Ok(path)
}

/// Runs a task to its end and returns what it printed.
///
/// # Errors
///
/// Returns an error with the program's own words when the task fails.
pub fn run(base: &str, arguments: &[&str]) -> Result<String, Failure> {
    let output = Command::new(program(base)?).args(arguments).output()?;
    if output.status.success() {
        return Ok(String::from_utf8(output.stdout)?);
    }
    Err(String::from_utf8_lossy(&output.stderr).into_owned().into())
}

/// A Go server that accepts one connection.
pub struct Server {
    child: Child,
    output: BufReader<ChildStdout>,
    /// Where it listens.
    pub address: SocketAddr,
}

impl Server {
    /// Starts the server and waits until it listens.
    ///
    /// # Errors
    ///
    /// Returns an error when the program does not start or print its address.
    pub fn start(base: &str, directory: &Path) -> Result<Self, Failure> {
        let mut child = Command::new(program(base)?)
            .arg("serve")
            .arg(directory)
            .stdout(Stdio::piped())
            .stderr(Stdio::inherit())
            .spawn()?;
        let mut output = BufReader::new(child.stdout.take().ok_or("no output")?);
        let mut line = String::new();
        output.read_line(&mut line)?;
        Ok(Self {
            child,
            output,
            address: line.trim().parse()?,
        })
    }

    /// Waits for the end of the one connection and returns the server's report.
    ///
    /// # Errors
    ///
    /// Returns an error when the server refused the connection.
    pub fn report(mut self) -> Result<String, Failure> {
        let mut text = String::new();
        self.output.read_to_string(&mut text)?;
        if self.child.wait()?.success() {
            Ok(text)
        } else {
            Err("go server failed".into())
        }
    }
}

/// Returns the path of the program and builds it on first use. A machine without Go fails the test:
/// a skipped test would look like a passed one.
fn program(base: &str) -> Result<PathBuf, Failure> {
    let built = PROGRAM.get_or_init(|| build(base).map_err(|error| error.to_string()));
    built
        .clone()
        .map_err(|error| format!("build the Go side: {error}").into())
}

/// Compiles the Go module next to this crate.
fn build(base: &str) -> Result<PathBuf, Failure> {
    let target = Path::new(base).join(format!("pqc-compat-go-{}", std::process::id()));
    let output = Command::new("go")
        .args(["build", "-o"])
        .arg(&target)
        .arg(".")
        .current_dir(Path::new(env!("CARGO_MANIFEST_DIR")).join("../pqc-compat-go"))
        .output()?;
    if output.status.success() {
        return Ok(target);
    }
    Err(String::from_utf8_lossy(&output.stderr).into_owned().into())
}

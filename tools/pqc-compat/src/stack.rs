//! Starts the stacks that do not run in this process: `tools/pqc-compat-go` and
//! `tools/pqc-compat-node`.

use std::fs;
use std::io::{BufRead, BufReader, Read};
use std::net::SocketAddr;
use std::path::{Path, PathBuf};
use std::process::{Child, ChildStdout, Command, Stdio};
use std::sync::OnceLock;

use crate::settings::Failure;

/// The compiled Go program, built once per test binary. The error is text, because every test that
/// needs the program reports it.
static GO: OnceLock<Result<PathBuf, String>> = OnceLock::new();

/// The TLS stack of another language. A machine without its toolchain fails the tests: a skipped
/// test would look like a passed one.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Stack {
    /// Go's `crypto/tls`.
    Go,
    /// The OpenSSL in Node.js.
    Node,
}

impl Stack {
    /// Runs a task to its end and returns what it printed. `base` is where the Go program lies.
    ///
    /// # Errors
    ///
    /// Returns an error with the program's own words when the task fails.
    pub fn run(self, base: &str, arguments: &[&str]) -> Result<String, Failure> {
        let output = self.program(base)?.args(arguments).output()?;
        if output.status.success() {
            return Ok(String::from_utf8(output.stdout)?);
        }
        Err(String::from_utf8_lossy(&output.stderr).into_owned().into())
    }

    /// Starts a server that accepts one connection, and waits until it listens.
    ///
    /// # Errors
    ///
    /// Returns an error when the program does not start or print its address.
    pub fn serve(self, base: &str, directory: &Path) -> Result<Server, Failure> {
        let mut child = self
            .program(base)?
            .arg("serve")
            .arg(directory)
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            .spawn()?;
        let mut output = BufReader::new(child.stdout.take().ok_or("no output")?);
        let mut line = String::new();
        output.read_line(&mut line)?;
        Ok(Server {
            child,
            output,
            address: line.trim().parse()?,
        })
    }

    /// Returns the command that starts the program of this stack.
    fn program(self, base: &str) -> Result<Command, Failure> {
        if self == Self::Node {
            let mut command = Command::new("node");
            command.arg(beside("pqc-compat-node/src/main.ts"));
            return Ok(command);
        }
        let built = GO.get_or_init(|| build(base).map_err(|error| error.to_string()));
        match built {
            Ok(path) => Ok(Command::new(path)),
            Err(error) => Err(format!("build the Go side: {error}").into()),
        }
    }
}

/// A server of another stack that accepts one connection.
pub struct Server {
    child: Child,
    output: BufReader<ChildStdout>,
    /// Where it listens.
    pub address: SocketAddr,
}

impl Server {
    /// Waits for the end of the one connection and returns the server's report.
    ///
    /// # Errors
    ///
    /// Returns an error with the server's own words when it refused the connection.
    pub fn report(mut self) -> Result<String, Failure> {
        let mut text = String::new();
        self.output.read_to_string(&mut text)?;
        let ended = self.child.wait_with_output()?;
        if ended.status.success() {
            return Ok(text);
        }
        Err(String::from_utf8_lossy(&ended.stderr).into_owned().into())
    }
}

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

/// Returns the path of something in the directory of this crate's neighbours.
fn beside(path: &str) -> PathBuf {
    Path::new(env!("CARGO_MANIFEST_DIR")).join("..").join(path)
}

/// Compiles the Go program.
fn build(base: &str) -> Result<PathBuf, Failure> {
    let target = Path::new(base).join(format!("pqc-compat-go-{}", std::process::id()));
    let output = Command::new("go")
        .args(["build", "-o"])
        .arg(&target)
        .arg(".")
        .current_dir(beside("pqc-compat-go"))
        .output()?;
    if output.status.success() {
        return Ok(target);
    }
    Err(String::from_utf8_lossy(&output.stderr).into_owned().into())
}

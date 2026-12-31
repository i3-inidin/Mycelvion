//! Programs that are not ours, such as a database, for tests: each in a container for as long as
//! the process of the tests runs. Docker must be on the machine; without it the tests fail. The
//! module exists only behind the feature `local-installation`.

use std::process::{Child, Command, Stdio};
use std::thread::sleep;
use std::time::Duration;

use mycelvion_contract::Cause;
use mycelvion_wire::Id;

/// The time between two looks for the port of a container.
const PAUSE: Duration = Duration::from_millis(200);

/// What a container is made of.
pub struct Plan<'a> {
    /// The image with its digest.
    pub image: &'a str,
    /// The port of the program.
    pub port: u16,
    /// What the script finds in its environment.
    pub values: &'a [(&'a str, &'a str)],
    /// Starts the program in the background.
    pub script: &'a str,
}

/// A program in a container.
pub struct Container {
    /// Where the program is, as host:port.
    pub address: String,
    /// The first process of the container reads its input. The input ends with this process, and
    /// the container with its first process, however a test ends.
    _process: Child,
}

impl Container {
    /// Starts a container and returns as soon as its port has an address on this machine. The
    /// program may need longer.
    ///
    /// # Errors
    ///
    /// Returns why Docker does not run the container.
    pub fn start(plan: &Plan<'_>) -> Result<Self, Cause> {
        let name = format!("mycelvion-test-{}", Id::generate());
        let mut command = Command::new("docker");
        command.args(["run", "--rm", "--interactive", "--name", &name]);
        command.args(["--publish", &format!("127.0.0.1::{}", plan.port)]);
        for (value, content) in plan.values {
            command.env(value, content).args(["--env", value]);
        }
        let script = format!("set -e\n{}\nexec cat", plan.script);
        command.args(["--entrypoint", "sh", plan.image, "-c", &script]);
        command.stdin(Stdio::piped()).stdout(Stdio::null());
        let mut process = command.spawn()?;
        loop {
            let port = Command::new("docker").args(["port", &name]).output()?;
            let port = String::from_utf8(port.stdout)?;
            // The answer has the form `5432/tcp -> 127.0.0.1:49153`.
            if let Some((_, address)) = port.trim().split_once(" -> ") {
                return Ok(Self {
                    address: address.to_owned(),
                    _process: process,
                });
            }
            if let Some(ended) = process.try_wait()? {
                return Err(format!("the container of {} ended: {ended}", plan.image).into());
            }
            sleep(PAUSE);
        }
    }
}

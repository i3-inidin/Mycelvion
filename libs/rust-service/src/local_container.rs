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
    name: String,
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
                    name,
                    _process: process,
                });
            }
            if let Some(ended) = process.try_wait()? {
                return Err(format!("the container of {} ended: {ended}", plan.image).into());
            }
            sleep(PAUSE);
        }
    }

    /// Gives the program a second way to one of its ports.
    ///
    /// # Errors
    ///
    /// Returns why Docker does not make it.
    pub fn join(&self, port: u16) -> Result<Network, Cause> {
        let name = format!("mycelvion-test-{}", Id::generate());
        docker(&["network", "create", &name])?;
        let mut made = Network {
            address: String::new(),
            container: self.name.clone(),
            name,
        };
        docker(&["network", "connect", &made.name, &self.name])?;
        let wanted = format!(
            "{{{{(index .NetworkSettings.Networks \"{}\").IPAddress}}}}",
            made.name
        );
        let host = docker(&["inspect", "--format", &wanted, &self.name])?;
        made.address = format!("{}:{port}", host.trim());
        Ok(made)
    }
}

/// A second way to a program. It can end without a word: then nothing answers at its address any
/// more, not even the machine. The first way stays.
pub struct Network {
    /// Where the program is on this way, as host:port.
    pub address: String,
    container: String,
    name: String,
}

impl Network {
    /// Ends the way without a word to those who use it.
    ///
    /// # Errors
    ///
    /// Returns why Docker does not do it.
    pub fn cut(&self) -> Result<(), Cause> {
        let ended = [
            "network",
            "disconnect",
            "--force",
            &self.name,
            &self.container,
        ];
        docker(&ended).map(drop)
    }
}

impl Drop for Network {
    fn drop(&mut self) {
        // The way may have ended already, and the machine of the tests lives only for them.
        let _ = self.cut();
        let _ = docker(&["network", "rm", &self.name]);
    }
}

/// Lets Docker do something and returns what it says.
fn docker(arguments: &[&str]) -> Result<String, Cause> {
    let answer = Command::new("docker").args(arguments).output()?;
    if !answer.status.success() {
        let reason = String::from_utf8_lossy(&answer.stderr).trim().to_owned();
        return Err(format!("docker {}: {reason}", arguments.join(" ")).into());
    }
    Ok(String::from_utf8(answer.stdout)?)
}

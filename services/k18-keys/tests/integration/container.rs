//! Programs that are not ours, each in a container for as long as this process runs.

use std::process::{Child, Command, Stdio};
use std::thread::sleep;
use std::time::Duration;

use mycelvion_wire::Id;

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
    pub fn start(plan: &Plan<'_>) -> Self {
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
        let mut process = command.spawn().unwrap();
        loop {
            let port = Command::new("docker").args(["port", &name]).output();
            let port = String::from_utf8(port.unwrap().stdout).unwrap();
            // The answer has the form `5432/tcp -> 127.0.0.1:49153`.
            if let Some((_, address)) = port.trim().split_once(" -> ") {
                return Self {
                    address: address.to_owned(),
                    _process: process,
                };
            }
            let ended = process.try_wait().unwrap();
            assert!(ended.is_none(), "{} ended: {ended:?}", plan.image);
            sleep(Duration::from_millis(200));
        }
    }
}

//! A unit on free ports that a test looks at while it runs.

use std::ffi::OsString;
use std::io::{self, Write};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use mycelvion_contract::{Cause, with_causes};
use serde_json::Value;
use tokio::join;
use tokio::time::{sleep, timeout};
use tokio_util::sync::CancellationToken;
use tracing::subscriber;

use crate::unit::log::lines;
use crate::unit::{health, run};
use crate::{Base, Component, Server, Settings};

/// Keeps what a unit logs. A unit under test listens on free ports and names them there.
#[derive(Clone, Default)]
pub(super) struct Log(Arc<Mutex<Vec<u8>>>);

impl Write for Log {
    fn write(&mut self, text: &[u8]) -> io::Result<usize> {
        self.0.lock().unwrap().write(text)
    }

    fn flush(&mut self) -> io::Result<()> {
        Ok(())
    }
}

impl Log {
    pub(super) fn lines(&self) -> Vec<Value> {
        let text = self.0.lock().unwrap().clone();
        let lines = text.split_inclusive(|octet| *octet == b'\n');
        lines
            .map(|line| serde_json::from_slice(line).unwrap())
            .collect()
    }

    /// Waits for a message and returns the address in it.
    pub(super) async fn address(&self, message: &str) -> String {
        for _ in 0..1000 {
            if let Some(line) = self.lines().iter().find(|line| line["msg"] == message) {
                return line["address"].as_str().unwrap().to_owned();
            }
            sleep(Duration::from_millis(10)).await;
        }
        panic!("the unit never logged {message:?}");
    }

    /// Asks for the readiness until the answer holds a text.
    pub(super) async fn report(&self, wanted: &str) -> Value {
        let address = self.address("answering health checks").await;
        for _ in 0..1000 {
            let (_, report) = health::ask(&address).await.unwrap();
            if String::from_utf8_lossy(&report).contains(wanted) {
                return serde_json::from_slice(&report).unwrap();
            }
            sleep(Duration::from_millis(10)).await;
        }
        panic!("the unit never reported {wanted}");
    }

    /// Waits until the unit no longer answers health checks.
    pub(super) async fn end(&self) {
        for _ in 0..1000 {
            if self.probe().await.is_err() {
                return;
            }
            sleep(Duration::from_millis(10)).await;
        }
        panic!("the unit never ended");
    }

    /// Asks for the health in the way a container image does.
    pub(super) async fn probe(&self) -> Result<(), Cause> {
        let address = self.address("answering health checks").await;
        health::probe(settings(&[("HEALTH_LISTEN", &address)])).await
    }
}

/// Returns settings of k09 with the given values.
fn settings(values: &[(&str, &str)]) -> Settings {
    let named = |(name, value): &(&str, &str)| (format!("MYCELVION_K09_{name}"), value.into());
    let values: Vec<(String, OsString)> = values.iter().map(named).collect();
    Settings::new("k09", move |name| {
        let found = values.iter().find(|(other, _)| other == name);
        found.map(|(_, value)| value.clone())
    })
}

/// Runs a unit while the test looks at it, and ends it afterwards.
pub(super) async fn watch<B>(
    component: Component<B>,
    look: impl AsyncFnOnce(&Log),
) -> Result<(), Cause>
where
    B: AsyncFnOnce(&mut Base) -> Result<Server, Cause>,
{
    watch_with(component, &[], look).await
}

/// Runs a unit with further settings while the test looks at it, and ends it afterwards.
pub(super) async fn watch_with<B>(
    component: Component<B>,
    further: &[(&str, &str)],
    look: impl AsyncFnOnce(&Log),
) -> Result<(), Cause>
where
    B: AsyncFnOnce(&mut Base) -> Result<Server, Cause>,
{
    let log = Log::default();
    let writer = log.clone();
    let lines = lines("k09", "1.2.3", move || writer.clone())?;
    let _kept = subscriber::set_default(lines);
    let mut values = vec![
        ("INSTALLATION", "test"),
        ("PROFILE", "development"),
        ("START_WAIT", "20s"),
        ("LISTEN", "127.0.0.1:0"),
        ("HEALTH_LISTEN", "127.0.0.1:0"),
    ];
    values.extend(further);
    let settings = settings(&values);
    let stop = CancellationToken::new();
    let looking = async {
        look(&log).await;
        stop.cancel();
    };
    let (ended, ()) = join!(run(component, settings, stop.clone()), looking);
    ended
}

/// Returns why a unit ended that must not run.
pub(super) async fn refusal<B>(component: Component<B>) -> String
where
    B: AsyncFnOnce(&mut Base) -> Result<Server, Cause>,
{
    let look = async |_: &Log| sleep(Duration::from_secs(1)).await;
    let ended = timeout(Duration::from_secs(10), watch(component, look)).await;
    with_causes(ended.unwrap().unwrap_err().as_ref())
}

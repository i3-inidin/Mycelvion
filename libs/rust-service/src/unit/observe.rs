//! What every unit tells K15 about itself, and how its reports get there (K15 LLD 1 and 2).

use std::fs;
use std::sync::Arc;
use std::time::Duration;

use mycelvion_contract::Cause;
use mycelvion_identity::{Identity, Name, Refusal};
use tokio::runtime::Handle;
use tokio_util::sync::CancellationToken;
use tokio_util::task::TaskTracker;

use super::{Health, log};
use crate::Settings;
use crate::telemetry::{Collector, Source, Telemetry};

/// The name in the certificate of the collector.
const COLLECTOR: &str = "k15-collector";

/// The time between two reports when nothing else is set, and its limits.
const PAUSE: Duration = Duration::from_secs(10);
const SHORTEST: Duration = Duration::from_secs(1);
const LONGEST: Duration = Duration::from_mins(5);

/// Where a unit reports, and how often.
pub(super) struct Reporting {
    /// The address of the collector, unless the installation has none.
    address: Option<String>,
    pause: Duration,
}

impl Reporting {
    /// Reads the settings of the collector.
    pub(super) fn read(settings: &mut Settings) -> Self {
        let pause = settings.duration("TELEMETRY_INTERVAL", PAUSE, SHORTEST, LONGEST);
        let is_set = settings.optional("K15_COLLECTOR_ADDRESS").is_some();
        Self {
            address: is_set.then(|| settings.address("K15_COLLECTOR_ADDRESS")),
            pause,
        }
    }

    /// Returns what the unit reports with. When there is a collector, the lines of the log go there
    /// from now on, too.
    pub(super) fn telemetry(&self, name: &Name, version: &str) -> Result<Telemetry, Cause> {
        if self.address.is_none() {
            return Ok(Telemetry::default());
        }
        let telemetry = Telemetry::new(&Source {
            installation: name.installation(),
            workload: name.component(),
            version,
        })?;
        log::report_to(&telemetry);
        Ok(telemetry)
    }
}

/// Sends the reports of a unit until everything else of it has ended, so that the reason of its end
/// arrives as well.
#[derive(Default)]
pub(super) struct Reports {
    end: CancellationToken,
    sending: TaskTracker,
}

impl Reports {
    /// Starts to send, as soon as the unit can prove who it is.
    pub(super) fn start(
        &self,
        to: Reporting,
        telemetry: &Telemetry,
        identity: &Arc<Identity>,
        health: &Arc<Health>,
    ) -> Result<(), Refusal> {
        let Some(address) = to.address else {
            return Ok(());
        };
        let collector = Collector {
            address,
            transport: identity.transport(COLLECTOR)?,
        };
        measure(telemetry, Arc::clone(identity), Arc::clone(health));
        let sending = telemetry.clone();
        let sending = sending.run(collector, to.pause, self.end.clone());
        self.sending.spawn(sending);
        Ok(())
    }

    /// Sends the last report.
    pub(super) async fn end(&self) {
        self.end.cancel();
        self.sending.close();
        self.sending.wait().await;
    }
}

/// Sets the levels that every unit has before each report.
fn measure(telemetry: &Telemetry, identity: Arc<Identity>, health: Arc<Health>) {
    let ready = telemetry.gauge("ready", "{unit}", &[]);
    let notices = telemetry.gauge("notices", "{notice}", &[]);
    let certificate = telemetry.gauge("certificate.remaining", "s", &[]);
    let memory = telemetry.gauge("process.memory", "By", &[]);
    let tasks = telemetry.gauge("process.tasks", "{task}", &[]);
    telemetry.before(move || {
        let (is_ready, count) = health.summary();
        ready.set(if is_ready { 1.0 } else { 0.0 }, &[]);
        notices.set(number(count), &[]);
        certificate.set(identity.time_left().as_secs_f64(), &[]);
        if let Some(bytes) = memory_in_use() {
            memory.set(bytes, &[]);
        }
        tasks.set(number(Handle::current().metrics().num_alive_tasks()), &[]);
    });
}

fn number(count: usize) -> f64 {
    u32::try_from(count).unwrap_or(u32::MAX).into()
}

/// Returns the memory of the process in bytes, where the system tells it.
fn memory_in_use() -> Option<f64> {
    let status = fs::read_to_string("/proc/self/status").ok()?;
    let mut lines = status.lines();
    let resident = lines.find_map(|line| line.strip_prefix("VmRSS:"))?;
    let kilobytes = resident.trim().strip_suffix("kB")?.trim();
    Some(kilobytes.parse::<f64>().ok()? * 1024.0)
}

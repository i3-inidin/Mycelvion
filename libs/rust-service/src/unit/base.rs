//! What every unit has when its build function runs, and how a start waits for other components.

use std::error::Error;
use std::iter::successors;
use std::sync::Arc;
use std::time::Duration;

use mycelvion_contract::{Catalogue, Cause, Problem, with_causes};
use mycelvion_identity::{Identity, Name, Refusal};
use tokio::time::{Instant, sleep};
use tracing::info;

use super::entrance::Entrance;
use super::parts::Parts;
use super::{Failed, Health};
use crate::telemetry::Telemetry;
use crate::{Accounts, Client, Host, Provider, Recorder, Settings};

/// The time between two attempts while a unit waits for another one at its start.
const PAUSE: Duration = Duration::from_secs(1);

/// How often a unit that waits for the same reason all the time says so in its log.
const REPORT: Duration = Duration::from_mins(1);

/// What every unit has when its build function runs.
pub struct Base {
    /// The name in the unit's certificate.
    pub name: Name,
    /// The profile of the installation, e.g. `development`.
    pub profile: String,
    /// The settings. Faults are reported when the build function has ended, before its own error.
    pub settings: Settings,
    /// The certificate of the unit and its trust in peers.
    pub identity: Arc<Identity>,
    /// The error catalogue of the component.
    pub catalogue: Arc<Catalogue>,
    /// The health of the unit.
    pub health: Arc<Health>,
    /// Takes the unit's own measurements. Requests and calls are measured without it.
    pub telemetry: Telemetry,
    pub(super) parts: Parts,
    pub(super) patience: Patience,
    pub(super) entrances: Vec<Entrance>,
}

impl Base {
    /// Returns a client for calls to another component.
    ///
    /// # Errors
    ///
    /// Returns [`Refusal::Own`] when the TLS stack does not take the settings.
    pub fn client(&self, provider: Provider) -> Result<Client, Refusal> {
        let transport = self.identity.transport(provider.workload())?;
        let client = Client::new(provider, transport, Arc::clone(&self.catalogue));
        Ok(client.reporting_to(self.telemetry.clone()))
    }

    /// Runs a part of the unit beside the server until the unit ends. A part that ends earlier
    /// returns why and ends the unit: without one of its parts a component must not look healthy.
    pub fn run(&self, name: &'static str, part: impl Future<Output = Cause> + Send + 'static) {
        self.parts.start(name, part);
    }

    /// Returns the accounts for the requests of a [`Host`] that is no server of contracts, so that
    /// evidence, measurements and log lines are the same everywhere.
    #[must_use]
    pub fn accounts(&self, recorder: Option<Arc<dyn Recorder>>) -> Accounts {
        let catalogue = Arc::clone(&self.catalogue);
        Accounts::new(catalogue, recorder, self.telemetry.clone())
    }

    /// Listens on an address of its own for requests that belong to no contract of the unit, such
    /// as those a proxy passes on. Only components of the installation can connect, unless the host
    /// lets others in. Requests are taken as soon as the whole unit has started, and until it ends.
    ///
    /// # Errors
    ///
    /// Returns why the address cannot be used.
    pub async fn listen(&mut self, address: &str, host: Arc<dyn Host>) -> Result<(), Cause> {
        let entrance = Entrance::open("listening", address, &self.identity, host);
        self.entrances.push(entrance.await?);
        Ok(())
    }

    /// Waits at the start until another component can be reached, however long that takes. Only a
    /// missing connection or a provider that says it is not available yet is waited for; a refusal
    /// ends the start at once. The health check shows what the unit is waiting for.
    ///
    /// # Errors
    ///
    /// Returns the last error when waiting does not help.
    pub async fn wait_for<T>(
        &self,
        name: &str,
        attempt: impl AsyncFnMut() -> Result<T, Cause>,
    ) -> Result<T, Cause> {
        self.patience.wait_for(name, attempt).await
    }
}

/// How a start waits for other components: however long it takes, so that nobody has to start a unit
/// again because something else came later.
pub(super) struct Patience {
    health: Arc<Health>,
}

impl Patience {
    pub(super) fn new(health: Arc<Health>) -> Self {
        Self { health }
    }

    /// Repeats an attempt while waiting can help.
    pub(super) async fn wait_for<T>(
        &self,
        name: &str,
        mut attempt: impl AsyncFnMut() -> Result<T, Cause>,
    ) -> Result<T, Cause> {
        let (mut said, mut last) = (String::new(), Instant::now());
        loop {
            let error = match attempt().await {
                Ok(value) => {
                    self.health.goes_on();
                    return Ok(value);
                }
                Err(error) => error,
            };
            if !can_pass(error.as_ref()) {
                return Err(Failed::new(format!("{name} is needed to start"), error).into());
            }
            self.health.waits_for(name, error.as_ref());
            let error = with_causes(error.as_ref());
            if error != said || last.elapsed() >= REPORT {
                info!(waits_for = name, error, "waiting for another component");
                (said, last) = (error, Instant::now());
            }
            sleep(PAUSE).await;
        }
    }
}

/// Reports whether an error can be over soon without anybody changing something.
fn can_pass(error: &(dyn Error + 'static)) -> bool {
    let causes = || successors(Some(error), |cause| (**cause).source());
    if let Some(refusal) = causes().find_map(|cause| cause.downcast_ref::<Refusal>()) {
        return matches!(refusal, Refusal::Unreachable(_) | Refusal::NoFreshList(_));
    }
    let problem = causes().find_map(|cause| cause.downcast_ref::<Problem>());
    problem.is_some_and(Problem::is_retryable)
}

//! Runs a component in the same way everywhere: it reads the settings every unit has, gets the
//! identity from K22, serves the contracts, answers health checks and ends in order. What is
//! special about a component is in its build function.

mod base;
mod enrol;
mod health;
mod log;
mod parts;

use std::env;
use std::process::ExitCode;
use std::sync::Arc;
use std::time::Duration;

use mycelvion_callctx::Pending;
use mycelvion_contract::{Catalogue, Cause, with_causes};
use mycelvion_identity::{Identity, Name, Refusal};
use tokio::net::TcpListener;
use tokio::runtime::Runtime;
use tokio::signal::unix::{SignalKind, signal};
use tokio_util::sync::CancellationToken;
use tracing::{error, info, warn};

use crate::{Server, Settings, listen};

pub use base::Base;
pub use health::Health;

use base::Patience;
use parts::Parts;

/// Where a unit listens when nothing else is set: on every address of the machine.
const LISTEN: &str = ":8443";

/// How long the start waits for other components.
const START: Duration = Duration::from_mins(2);
const LONGEST_START: Duration = Duration::from_hours(1);

/// Gives a component its certificate in a test.
type Enrol = Box<dyn Fn(Name) -> Pending<'static, Result<Identity, Refusal>>>;

/// Describes a unit. The build function reads the unit's own settings, connects what the unit needs
/// and returns its server.
pub struct Component<B> {
    workload: &'static str,
    version: &'static str,
    catalogue: &'static [u8],
    build: B,
    enrol: Option<Enrol>,
}

impl<B> Component<B>
where
    B: AsyncFnOnce(&mut Base) -> Result<Server, Cause>,
{
    /// Describes a unit by its name in certificates, e.g. `k18` or `k09-connector-graph`, the
    /// version of the program, its generated error catalogue and its build function.
    #[must_use]
    pub fn new(
        workload: &'static str,
        version: &'static str,
        catalogue: &'static [u8],
        build: B,
    ) -> Self {
        Self {
            workload,
            version,
            catalogue,
            build,
            enrol: None,
        }
    }

    /// Replaces the enrolment at K22. Only tests need it.
    #[must_use]
    pub fn enrolled_by<E>(mut self, enrol: E) -> Self
    where
        E: Fn(Name) -> Pending<'static, Result<Identity, Refusal>> + 'static,
    {
        self.enrol = Some(Box::new(enrol));
        self
    }

    /// Returns the number of the component, e.g. `k09` for the workload `k09-connector-graph`.
    fn number(&self) -> &'static str {
        self.workload.split('-').next().unwrap_or(self.workload)
    }
}

/// What a unit could not do, and why.
#[derive(Debug, thiserror::Error)]
#[error("{what}")]
struct Failed {
    what: String,
    #[source]
    reason: Cause,
}

impl Failed {
    fn new(what: impl Into<String>, reason: impl Into<Cause>) -> Self {
        Self {
            what: what.into(),
            reason: reason.into(),
        }
    }
}

/// Runs a component as a process until it is told to end. With the argument `-health` it asks the
/// running process for its health instead; container images use that as their health check.
pub fn main<B>(component: Component<B>) -> ExitCode
where
    B: AsyncFnOnce(&mut Base) -> Result<Server, Cause>,
{
    log::start(component.workload, component.version);
    let asks_for_health = env::args_os().nth(1).is_some_and(|text| text == "-health");
    let settings = Settings::from_environment(component.number());
    let outcome = Runtime::new().map_err(Cause::from).and_then(|runtime| {
        if asks_for_health {
            runtime.block_on(health::probe(settings))
        } else {
            runtime.block_on(run_until_told(component, settings))
        }
    });
    match outcome {
        Ok(()) => ExitCode::SUCCESS,
        Err(error) => {
            error!(error = with_causes(error.as_ref()), "ended with an error");
            ExitCode::FAILURE
        }
    }
}

async fn run_until_told<B>(component: Component<B>, settings: Settings) -> Result<(), Cause>
where
    B: AsyncFnOnce(&mut Base) -> Result<Server, Cause>,
{
    let mut interrupt = signal(SignalKind::interrupt())?;
    let mut terminate = signal(SignalKind::terminate())?;
    let stop = CancellationToken::new();
    let told = stop.clone();
    tokio::spawn(async move {
        tokio::select! {
            _ = interrupt.recv() => {}
            _ = terminate.recv() => {}
        }
        told.cancel();
    });
    run(component, settings, stop).await
}

/// Starts a component and serves until the token is cancelled or a part of the unit fails. The
/// parts end after the server, so that running requests still find them.
///
/// # Errors
///
/// Returns why the unit could not start, or which part of it ended before the unit.
pub async fn run<B>(
    component: Component<B>,
    settings: Settings,
    stop: CancellationToken,
) -> Result<(), Cause>
where
    B: AsyncFnOnce(&mut Base) -> Result<Server, Cause>,
{
    let stop = stop.child_token();
    let parts = Parts::new(&stop);
    let started = stop.run_until_cancelled(start(component, settings, &parts));
    let outcome = match started.await {
        Some(Ok((listener, identity, server))) => {
            serve(listener, &identity, server, stop.clone()).await
        }
        Some(Err(error)) => Err(error),
        None => Ok(()),
    };
    parts.end().await;
    match parts.failure() {
        Some(failure) => Err(failure.into()),
        None => outcome,
    }
}

/// Serves the contracts of a started unit.
async fn serve(
    listener: TcpListener,
    identity: &Identity,
    server: Arc<Server>,
    stop: CancellationToken,
) -> Result<(), Cause> {
    let acceptor = identity.acceptor(!server.allows_anonymous())?;
    listen(listener, acceptor, server, stop).await?;
    Ok(())
}

/// Goes through the start of a unit.
async fn start<B>(
    component: Component<B>,
    mut settings: Settings,
    parts: &Parts,
) -> Result<(TcpListener, Arc<Identity>, Arc<Server>), Cause>
where
    B: AsyncFnOnce(&mut Base) -> Result<Server, Cause>,
{
    let installation = settings.text("INSTALLATION");
    let profile = settings.text("PROFILE");
    let address = settings.optional("LISTEN");
    let health_address = settings.optional("HEALTH_LISTEN");
    let wait = settings.duration("START_WAIT", START, Duration::ZERO, LONGEST_START);
    let checked = settings.check();
    checked.map_err(|faults| Failed::new("settings", faults))?;
    let name = Name::new(&installation, component.workload)?;
    let catalogue = Catalogue::load(component.number(), component.catalogue)?;

    let health = Arc::new(Health::new(component.workload, component.version));
    let listener = health::open(health_address.as_deref()).await?;
    let own_address = listener.local_addr()?.to_string();
    info!(address = own_address, "answering health checks");
    parts.start(
        "health listener",
        health::serve(listener, Arc::clone(&health)),
    );

    let patience = Patience::new(Arc::clone(&health), wait);
    let enrolled = patience.wait_for("k22", async || match &component.enrol {
        Some(enrol) => Ok(enrol(name.clone()).await?),
        None => enrol::at_authority(name.clone(), &mut settings).await,
    });
    let identity = Arc::new(enrolled.await?);
    let kept = Arc::clone(&identity);
    health.add("identity", move || kept.degraded());
    parts.start("identity", keep_current(Arc::clone(&identity)));

    let mut base = Base {
        name,
        profile,
        settings,
        identity: Arc::clone(&identity),
        catalogue: Arc::new(catalogue),
        health: Arc::clone(&health),
        parts: parts.clone(),
        patience,
    };
    let built = (component.build)(&mut base).await;
    let failed = |reason: Cause| Failed::new(format!("start {}", component.workload), reason);
    base.settings
        .check()
        .map_err(|faults| failed(faults.into()))?;
    let server = Arc::new(built.map_err(failed)?);
    let listener = open(address.as_deref().unwrap_or(LISTEN)).await?;
    health.started(server.contracts());
    let own_address = listener.local_addr()?.to_string();
    info!(address = own_address, profile = base.profile, "ready");
    Ok((listener, identity, server))
}

/// Opens the listener. An address without a host means every address of the machine.
async fn open(address: &str) -> Result<TcpListener, Failed> {
    let opened = match address.strip_prefix(':') {
        Some(port) => TcpListener::bind(format!("[::]:{port}")).await,
        None => TcpListener::bind(address).await,
    };
    opened.map_err(|error| Failed::new(format!("open listener on {address}"), error))
}

/// Renews certificate, bundle and lists until the unit ends.
async fn keep_current(identity: Arc<Identity>) -> Cause {
    let report = |refusal: Refusal| {
        warn!(error = with_causes(&refusal), "identity not refreshed");
    };
    identity.run(report).await;
    "the identity is no longer renewed".into()
}

#[cfg(test)]
mod tests;

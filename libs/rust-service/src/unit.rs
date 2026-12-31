//! Runs a component in the same way everywhere: it reads the settings every unit has, gets the
//! identity from K22, serves the contracts, answers health checks and ends in order. What is
//! special about a component is in its build function.

mod base;
mod enrol;
mod entrance;
mod health;
mod log;
mod observe;
mod parts;
mod reception;
mod start;

use std::env;
use std::process::ExitCode;

use mycelvion_callctx::Pending;
use mycelvion_contract::{Cause, with_causes};
use mycelvion_identity::{Identity, Name, Refusal};
use tokio::runtime::Runtime;
use tokio::signal::unix::{SignalKind, signal};
use tokio_util::sync::CancellationToken;
use tracing::error;

use crate::{Server, Settings};

pub use base::Base;
pub use health::Health;

use entrance::Entrances;
use observe::Reports;
use parts::Parts;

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

/// What of a unit runs until it ends.
struct Running {
    parts: Parts,
    reports: Reports,
    entrances: Entrances,
}

/// Runs a component as a process until it is told to end. With the argument `-health` it asks the
/// running process for its health instead; container images use that as their health check.
pub fn main<B>(component: Component<B>) -> ExitCode
where
    B: AsyncFnOnce(&mut Base) -> Result<Server, Cause>,
{
    if let Err(error) = log::start(component.workload, component.version) {
        eprintln!("no log lines can be written: {error}");
        return ExitCode::FAILURE;
    }
    let asks_for_health = env::args_os().nth(1).is_some_and(|text| text == "-health");
    let settings = Settings::from_environment(component.number());
    let outcome = Runtime::new().map_err(Cause::from).and_then(|runtime| {
        if asks_for_health {
            let probed = runtime.block_on(health::probe(settings));
            probed.map(|()| ExitCode::SUCCESS)
        } else {
            runtime.block_on(run_until_told(component, settings))
        }
    });
    outcome.unwrap_or_else(|error| {
        error!(error = with_causes(error.as_ref()), "ended with an error");
        ExitCode::FAILURE
    })
}

/// Runs a component until a signal ends it. Its own log says why it failed.
async fn run_until_told<B>(component: Component<B>, settings: Settings) -> Result<ExitCode, Cause>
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
    let ended = run(component, settings, stop).await;
    Ok(if ended.is_ok() {
        ExitCode::SUCCESS
    } else {
        ExitCode::FAILURE
    })
}

/// Starts a component and serves until the token is cancelled or a part of the unit fails. The
/// parts end after the server, so that running requests still find them. When it ends with an
/// error, the last line of its log says why.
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
    let mut running = Running {
        parts: Parts::new(&stop),
        reports: Reports::default(),
        entrances: Entrances::new(&stop),
    };
    let started = start::start(component, settings, &mut running);
    let started = stop.run_until_cancelled(started).await.unwrap_or(Ok(()));
    if started.is_err() {
        stop.cancel();
    }
    let served = running.entrances.end().await;
    running.parts.end().await;
    let outcome = match running.parts.failure() {
        Some(failure) => Err(failure.into()),
        None => started.and(served),
    };
    if let Err(error) = &outcome {
        error!(error = with_causes(error.as_ref()), "ended with an error");
    }
    running.reports.end().await;
    outcome
}

#[cfg(test)]
mod tests;

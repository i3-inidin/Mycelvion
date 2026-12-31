//! Follows the halt state of K14 and decides from memory whether a call may start (K14 LLD 3.1;
//! contract k14.halt.v1). The state comes from K14's stream; while there is no stream, K14 is asked
//! every two seconds. Without a current state for 30 seconds every call halts.

mod state;

use std::sync::{Arc, PoisonError, RwLock, RwLockReadGuard, RwLockWriteGuard};
use std::time::Duration;

use mycelvion_callctx::Call;
use mycelvion_contract::{Catalogue, Cause, Problem, Unusable, with_causes};
use mycelvion_service::{Client, Event, Gate, Input, Provider};
use mycelvion_wire::read;
use serde::Deserialize;
use tokio::time::{Instant, sleep};
use tracing::{debug, info, warn};

pub use state::{Effect, Halt, Phase, Scope, State, Use};

/// The interface of K14.
pub(crate) const CONTRACT: &[u8] = include_bytes!("generated/k14.halt.v1.json");

const PURPOSE: &str = "system.halt-state";
const TIMEOUT: Duration = Duration::from_secs(2);
/// Three missed keep-alives of the stream.
const SILENCE: Duration = Duration::from_secs(15);
const PAUSE: Duration = Duration::from_secs(2);
/// The time without a current state after which everything halts.
const MAX_AGE: Duration = Duration::from_secs(30);

/// Describes K14 for a client.
///
/// # Errors
///
/// Returns [`Unusable`] when the contract cannot be read.
pub fn provider(address: &str) -> Result<Provider, Unusable> {
    let provider = Provider::new("k14", address, CONTRACT)?;
    Ok(provider.failing_as("halted.halt_state").within(TIMEOUT))
}

/// Knows the current halt state.
pub struct Follower {
    calls: Client,
    catalogue: Arc<Catalogue>,
    takes_actions: bool,
    known: RwLock<Option<Known>>,
}

/// The newest state and when K14 last said that it is current.
struct Known {
    state: State,
    confirmed: Instant,
}

/// The event that says that nothing has changed.
#[derive(Deserialize)]
struct KeepAlive {
    version: i64,
}

impl Follower {
    /// Creates a follower without a state: until [`run`](Self::run) has got the first one, every
    /// call halts. Halts that leave reading open stop a component that takes part in actions (K11,
    /// K19, K20), too.
    #[must_use]
    pub fn new(calls: Client, catalogue: Arc<Catalogue>, takes_actions: bool) -> Self {
        Self {
            calls,
            catalogue,
            takes_actions,
            known: RwLock::new(None),
        }
    }

    /// Follows the state. It never ends by itself.
    pub async fn run(self: Arc<Self>) -> Cause {
        let mut is_reported = false;
        loop {
            let started = Instant::now();
            let call = Call::start(PURPOSE);
            let end = self.stream(&call).await;
            // A stream that cannot be opened again is reported once, not every two seconds.
            let has_lived = started.elapsed() > SILENCE;
            if has_lived || !is_reported {
                warn!(error = with_causes(end.as_ref()), "halt state stream ended");
            }
            is_reported = !has_lived;
            if let Err(error) = self.ask(&call).await {
                debug!(
                    error = with_causes(error.as_ref()),
                    "halt state not received"
                );
            }
            sleep(PAUSE).await;
        }
    }

    /// Halts a call when a halt covers it or anything it uses. A handler asks again with the tools,
    /// action types and keys as soon as it knows them.
    ///
    /// # Errors
    ///
    /// Returns `halted.halt`, or `halted.halt_state` when there is no current state.
    pub fn check_use(&self, call: &Call, uses: &[Use<'_>]) -> Result<(), Problem> {
        if let Some(problem) = self.missing() {
            return Err(problem);
        }
        let known = self.read();
        let halts = known.iter().flat_map(|known| &known.state.halts);
        let mut halts = halts.filter(|halt| halt.applies(self.takes_actions));
        match halts.find(|halt| halt.covers(call, uses)) {
            Some(halt) => Err(self
                .catalogue
                .problem("halted.halt")
                .because(halt.to_string())),
            None => Ok(()),
        }
    }

    /// Lists what the halts in force name in a scope, by the last known state however old it is.
    /// K18 needs it for its keys: one that is halted stays halted while K14 is away.
    #[must_use]
    pub fn halted(&self, scope: Scope) -> Vec<String> {
        let known = self.read();
        let halts = known.iter().flat_map(|known| &known.state.halts);
        let halts = halts.filter(|halt| halt.scope == scope && halt.applies(self.takes_actions));
        halts.filter_map(|halt| halt.target.clone()).collect()
    }

    /// Returns the problem of a component without a current state, or nothing when there is one.
    #[must_use]
    pub fn missing(&self) -> Option<Problem> {
        let age = self.read().as_ref().map(|known| known.confirmed.elapsed());
        let reason = match age {
            Some(age) if age < MAX_AGE => return None,
            Some(age) => {
                let seconds = age.as_secs();
                format!("no current halt state from k14 for {seconds} s")
            }
            None => "no halt state from k14 yet".to_owned(),
        };
        Some(self.calls.missing(reason))
    }

    /// Takes the events of a stream until it ends, and returns why it ended.
    async fn stream(&self, call: &Call) -> Cause {
        let opened = self.calls.watch(call, "streamState", Input::new(), SILENCE);
        let mut events = match opened.await {
            Ok(events) => events,
            Err(problem) => return problem.into(),
        };
        loop {
            let taken = match events.next().await {
                Ok(event) => self.receive(&event),
                Err(problem) => Err(problem.into()),
            };
            if let Err(reason) = taken {
                return reason;
            }
        }
    }

    /// Asks for the state once.
    async fn ask(&self, call: &Call) -> Result<(), Cause> {
        let state = self.calls.call(call, "getState", Input::new()).await?;
        self.accept(state)
    }

    /// Takes one event. An error ends the stream, and the state is asked for.
    fn receive(&self, event: &Event) -> Result<(), Cause> {
        match event.name.as_str() {
            "state" => self.accept(read(&event.data)?),
            "keepalive" => {
                let alive: KeepAlive = read(&event.data)?;
                self.confirm(alive.version)
            }
            _ => Ok(()),
        }
    }

    /// Takes over a state. One with a version older than the known one comes from a node that lags
    /// behind and could lack a halt, so it is no confirmation.
    fn accept(&self, state: State) -> Result<(), Cause> {
        let mut known = self.write();
        let before = known.as_ref().map(|known| known.state.version);
        let version = state.version;
        if let Some(newest) = before.filter(|newest| version < *newest) {
            return Err(format!("k14 sent version {version} after {newest}").into());
        }
        if before != Some(version) {
            info!(version, halts = state.halts.len(), "halt state");
        }
        let confirmed = Instant::now();
        *known = Some(Known { state, confirmed });
        Ok(())
    }

    /// Records that a version is still current.
    fn confirm(&self, version: i64) -> Result<(), Cause> {
        match self.write().as_mut() {
            Some(known) if known.state.version == version => {
                known.confirmed = Instant::now();
                Ok(())
            }
            _ => Err(format!("k14 is at version {version}, which is not known").into()),
        }
    }

    fn read(&self) -> RwLockReadGuard<'_, Option<Known>> {
        self.known.read().unwrap_or_else(PoisonError::into_inner)
    }

    fn write(&self) -> RwLockWriteGuard<'_, Option<Known>> {
        self.known.write().unwrap_or_else(PoisonError::into_inner)
    }
}

impl Gate for Follower {
    fn check(&self, call: &Call) -> Result<(), Problem> {
        self.check_use(call, &[])
    }
}

#[cfg(test)]
#[cfg(feature = "local-kernel")]
mod tests;

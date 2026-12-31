//! Verification keys as K18 publishes them (K18 LLD 4.11; contract k18.key-service.v1), and data
//! keys. A component names a purpose, never an algorithm, and checks signatures by itself. Private
//! keys never leave K18.

pub(crate) mod cipher;
mod data_key;

use std::collections::HashMap;
use std::sync::{Arc, Mutex, PoisonError};
use std::time::Duration;

use mycelvion_callctx::Call;
use mycelvion_contract::{Catalogue, Problem, Unusable, with_causes};
use mycelvion_jose_pq::KeySet;
use mycelvion_service::{Client, Input, Provider};
use tokio::sync::Mutex as Turn;
use tokio::time::Instant;
use tracing::warn;

pub use data_key::{DataKey, SealError};

/// The interface of K18.
pub(crate) const CONTRACT: &[u8] = include_bytes!("generated/k18.key-service.v1.json");

const PURPOSE: &str = "system.verification-keys";
const TIMEOUT: Duration = Duration::from_secs(5);
/// After this time a set is read again, so that a new key is known soon (K02 LLD 4.3).
const REFRESH: Duration = Duration::from_mins(1);
/// A set of this age decides nothing any more: one of its keys could be locked.
const MAX_AGE: Duration = Duration::from_mins(5);
/// How long nobody asks a K18 that has just failed.
const PAUSE: Duration = Duration::from_secs(2);

/// Describes K18 for a client.
///
/// # Errors
///
/// Returns [`Unusable`] when the contract cannot be read.
pub fn provider(address: &str) -> Result<Provider, Unusable> {
    let provider = Provider::new("k18", address, CONTRACT)?;
    Ok(provider.failing_as("halted.keys").within(TIMEOUT))
}

/// Keeps the verification keys of every purpose that a component has asked for, and gets its data
/// keys.
pub struct Keys {
    calls: Client,
    catalogue: Arc<Catalogue>,
    purposes: Mutex<HashMap<String, Arc<Turn<Kept>>>>,
}

/// What is known about the keys of one purpose.
#[derive(Default)]
struct Kept {
    /// The last set, and when it was asked for.
    set: Option<(Arc<KeySet>, Instant)>,
    /// Why the last attempt failed, and when.
    failure: Option<(String, Instant)>,
}

impl Keys {
    /// Keeps nothing yet. The client is one for [`provider`], the catalogue is that of the
    /// component.
    #[must_use]
    pub fn new(calls: Client, catalogue: Arc<Catalogue>) -> Self {
        Self {
            calls,
            catalogue,
            purposes: Mutex::default(),
        }
    }

    /// Returns the keys of a purpose, at most five minutes old. Everybody who needs them at the
    /// same time waits for one answer of K18.
    ///
    /// # Errors
    ///
    /// Returns a [`Problem`] when K18 has given none that still count.
    pub async fn of(&self, purpose: &str) -> Result<Arc<KeySet>, Problem> {
        let kept = {
            let mut purposes = self.purposes.lock().unwrap_or_else(PoisonError::into_inner);
            Arc::clone(purposes.entry(purpose.to_owned()).or_default())
        };
        let mut kept = kept.lock().await;
        if let Some(set) = kept.younger_than(REFRESH) {
            return Ok(set);
        }
        if let Some(reason) = kept.pausing() {
            let problem = || self.catalogue.problem("halted.keys").because(reason);
            return kept.younger_than(MAX_AGE).ok_or_else(problem);
        }
        let asked = Instant::now();
        match self.ask(purpose).await {
            Ok(set) => {
                let set = Arc::new(set);
                *kept = Kept {
                    set: Some((Arc::clone(&set), asked)),
                    failure: None,
                };
                Ok(set)
            }
            Err(problem) => {
                let reason = with_causes(&problem);
                if kept.failure.is_none() {
                    warn!(purpose, error = reason, "verification keys not received");
                }
                kept.failure = Some((reason, Instant::now()));
                kept.younger_than(MAX_AGE).ok_or(problem)
            }
        }
    }

    async fn ask(&self, purpose: &str) -> Result<KeySet, Problem> {
        let input = Input::new().path("purpose", purpose);
        let call = Call::start(PURPOSE);
        self.calls.call(&call, "jwksForPurpose", input).await
    }
}

impl Kept {
    fn younger_than(&self, limit: Duration) -> Option<Arc<KeySet>> {
        let (set, asked) = self.set.as_ref()?;
        (asked.elapsed() < limit).then(|| Arc::clone(set))
    }

    /// Returns the reason of the last failure as long as it is too early for another attempt.
    fn pausing(&self) -> Option<String> {
        let (reason, failed) = self.failure.as_ref()?;
        (failed.elapsed() < PAUSE).then(|| reason.clone())
    }
}

#[cfg(test)]
#[cfg(feature = "local-kernel")]
mod tests;

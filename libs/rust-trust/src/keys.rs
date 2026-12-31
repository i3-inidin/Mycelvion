//! Verification keys as K18 publishes them (K18 LLD 4.11; contract k18.key-service.v1), and data
//! keys. A component names a purpose, never an algorithm, and checks signatures by itself. Private
//! keys never leave K18.

pub(crate) mod cipher;
mod data_key;

use std::collections::HashMap;
use std::sync::{Arc, Mutex, MutexGuard, PoisonError};
use std::time::Duration;

use mycelvion_callctx::Call;
use mycelvion_contract::{Catalogue, Problem, Unusable, with_causes};
use mycelvion_jose_pq::KeySet;
use mycelvion_service::{Client, Input, Provider};
use tokio::sync::Mutex as Turn;
use tokio::time::{Instant, sleep_until};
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
/// The time between two looks for unknown keys. Anybody can invent the name of a key, and that must
/// not cause a request each time. Whoever comes in between waits, and one look serves them all. It
/// is as short as in go-trust, so that nobody misses a time limit because of it.
const LOOK: Duration = Duration::from_millis(100);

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
    purposes: Mutex<HashMap<String, Arc<Purpose>>>,
}

/// The keys of one purpose.
#[derive(Default)]
struct Purpose {
    /// Belongs to whoever asks K18 or waits to do so. Only they hold it for long, so nobody whose
    /// key is in the set waits for somebody whose key is not.
    turn: Turn<()>,
    kept: Mutex<Kept>,
}

/// What is known about the keys of one purpose.
#[derive(Default)]
struct Kept {
    /// The last set, and when it was asked for.
    set: Option<(Arc<KeySet>, Instant)>,
    /// When the last attempt began.
    begun: Option<Instant>,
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

    /// Returns the keys of a purpose, at most five minutes old. Whoever has none that count waits
    /// for one answer of K18 together with everybody else; the others go on with those they have.
    ///
    /// A key that is not there can be newer than the set: see [`Keys::since`].
    ///
    /// # Errors
    ///
    /// Returns a [`Problem`] when K18 has given none that still count.
    pub async fn of(&self, purpose: &str) -> Result<Arc<KeySet>, Problem> {
        let own = self.purpose(purpose);
        if let Some(set) = own.kept().younger_than(REFRESH) {
            return Ok(set);
        }
        let _turn = if let Ok(turn) = own.turn.try_lock() {
            turn
        } else {
            if let Some(set) = own.kept().younger_than(MAX_AGE) {
                return Ok(set);
            }
            own.turn.lock().await
        };
        if let Some(set) = own.kept().younger_than(REFRESH) {
            return Ok(set);
        }
        let renewed = self.renew(purpose, &own).await;
        renewed.or_else(|problem| own.kept().younger_than(MAX_AGE).ok_or(problem))
    }

    /// Returns the keys of a purpose as they were at a time or later. It is for a signature by a
    /// key that a newer set can have ([`KeySet::may_lack`]): after an emergency rotation K18 signs
    /// at once with a key that the set in memory does not have (K18 LLD 4.7). A key that is
    /// missing here as well does not count.
    ///
    /// All callers together cause ten such looks in a second at most, one after the other, whatever
    /// keys they name.
    ///
    /// # Errors
    ///
    /// Returns a [`Problem`] when K18 does not answer. Then nobody knows whether the key counts.
    pub async fn since(&self, purpose: &str, time: Instant) -> Result<Arc<KeySet>, Problem> {
        let own = self.purpose(purpose);
        if let Some(set) = own.kept().asked_since(time) {
            return Ok(set);
        }
        let _turn = own.turn.lock().await;
        if let Some(set) = own.kept().asked_since(time) {
            return Ok(set);
        }
        let rest = own.kept().rest();
        if let Some(end) = rest {
            sleep_until(end).await;
        }
        self.renew(purpose, &own).await
    }

    fn purpose(&self, name: &str) -> Arc<Purpose> {
        let mut purposes = self.purposes.lock().unwrap_or_else(PoisonError::into_inner);
        Arc::clone(purposes.entry(name.to_owned()).or_default())
    }

    /// Asks K18, unless it has just failed. The caller has the turn.
    async fn renew(&self, purpose: &str, own: &Purpose) -> Result<Arc<KeySet>, Problem> {
        let pausing = own.kept().pausing();
        if let Some(reason) = pausing {
            return Err(self.catalogue.problem("halted.keys").because(reason));
        }
        let asked = Instant::now();
        own.kept().begun = Some(asked);
        let answer = self.ask(purpose).await;
        let mut kept = own.kept();
        match answer {
            Ok(set) => {
                let set = Arc::new(set);
                kept.set = Some((Arc::clone(&set), asked));
                kept.failure = None;
                Ok(set)
            }
            Err(problem) => {
                let reason = with_causes(&problem);
                if kept.failure.is_none() {
                    warn!(purpose, error = reason, "verification keys not received");
                }
                kept.failure = Some((reason, Instant::now()));
                Err(problem)
            }
        }
    }

    async fn ask(&self, purpose: &str) -> Result<KeySet, Problem> {
        let input = Input::new().path("purpose", purpose);
        let call = Call::start(PURPOSE);
        self.calls.call(&call, "jwksForPurpose", input).await
    }
}

impl Purpose {
    fn kept(&self) -> MutexGuard<'_, Kept> {
        self.kept.lock().unwrap_or_else(PoisonError::into_inner)
    }
}

impl Kept {
    fn younger_than(&self, limit: Duration) -> Option<Arc<KeySet>> {
        let (set, asked) = self.set.as_ref()?;
        (asked.elapsed() < limit).then(|| Arc::clone(set))
    }

    fn asked_since(&self, time: Instant) -> Option<Arc<KeySet>> {
        let (set, asked) = self.set.as_ref()?;
        (*asked >= time).then(|| Arc::clone(set))
    }

    /// Returns when the next look for an unknown key may begin, if that is later than now. After a
    /// failure nobody has to wait for it, because nobody asks anyway.
    fn rest(&self) -> Option<Instant> {
        let end = self.begun? + LOOK;
        (self.pausing().is_none() && end > Instant::now()).then_some(end)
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

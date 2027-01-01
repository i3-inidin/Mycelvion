//! Follows K02's list of what was revoked, so that a component can check the tokens of its callers
//! without asking K02 for each one (K02 LLD 4.3 and 6.4; contract k02.identity.v1).

use std::collections::HashMap;
use std::sync::{Arc, PoisonError, RwLock, RwLockReadGuard, RwLockWriteGuard};
use std::time::Duration;

use mycelvion_callctx::{Call, Cutoffs};
use mycelvion_contract::{Cause, Problem, Unusable, with_causes};
use mycelvion_service::{Client, Input, Provider};
use mycelvion_wire::Timestamp;
use serde::Deserialize;
use tokio::time::{Instant, sleep};
use tracing::warn;

/// The interface of K02.
pub(crate) const CONTRACT: &[u8] = include_bytes!("generated/k02.identity.v1.json");

const PURPOSE: &str = "system.revocations";
const TIMEOUT: Duration = Duration::from_secs(5);
/// The time between two questions while there is a current list.
const PAUSE: Duration = Duration::from_secs(10);
/// The same while there is none: until then no token can be checked, and whoever needs this
/// component waits as well.
const FIRST_PAUSE: Duration = Duration::from_secs(2);
/// Six missed questions: after that nobody can say any more what was revoked.
const MAX_AGE: Duration = Duration::from_mins(1);
/// The longest life of a token with the clock skew; older cut-offs change nothing.
const TOKEN_LIFE: Duration = Duration::from_mins(6);

/// Describes K02 for a client.
///
/// # Errors
///
/// Returns [`Unusable`] when the contract cannot be read.
pub fn provider(address: &str) -> Result<Provider, Unusable> {
    let provider = Provider::new("k02", address, CONTRACT)?;
    Ok(provider.failing_as("halted.provider").within(TIMEOUT))
}

/// Keeps the cut-off list of K02.
pub struct Revocations {
    calls: Client,
    list: RwLock<List>,
}

/// What K02 has told so far.
#[derive(Default)]
struct List {
    cutoffs: HashMap<(String, String), Timestamp>,
    /// The time up to which K02 has told everything.
    until: Option<Timestamp>,
    /// When it said so.
    read: Option<Instant>,
}

/// What was revoked since a time.
#[derive(Deserialize)]
struct Revoked {
    until: Timestamp,
    entries: Vec<Entry>,
}

/// Something whose tokens from before a time no longer count.
#[derive(Deserialize)]
struct Entry {
    kind: String,
    id: String,
    revoked_before: Timestamp,
}

impl Revocations {
    /// Creates an empty list. Until [`run`](Self::run) has read it, no token can be checked.
    #[must_use]
    pub fn new(calls: Client) -> Self {
        Self {
            calls,
            list: RwLock::default(),
        }
    }

    /// Reads the list every ten seconds, and every two seconds while there is none. It never ends
    /// by itself.
    pub async fn run(self: Arc<Self>) -> Cause {
        let mut is_failing = false;
        loop {
            let outcome = self.ask().await;
            if let (Err(problem), false) = (&outcome, is_failing) {
                warn!(
                    error = with_causes(problem),
                    "list of revocations not received"
                );
            }
            is_failing = outcome.is_err();
            sleep(self.pause()).await;
        }
    }

    /// Returns the time until the next question.
    fn pause(&self) -> Duration {
        if self.missing().is_some() {
            FIRST_PAUSE
        } else {
            PAUSE
        }
    }

    /// Returns the problem of a component without a current list, or nothing when there is one.
    #[must_use]
    pub fn missing(&self) -> Option<Problem> {
        let age = self.read().read.map(|read| read.elapsed());
        let reason = match age {
            Some(age) if age < MAX_AGE => return None,
            Some(age) => {
                let seconds = age.as_secs();
                format!("the list of revocations from k02 is {seconds} s old")
            }
            None => "no list of revocations from k02 yet".to_owned(),
        };
        Some(self.calls.missing(reason))
    }

    /// Reads what was revoked since the last time.
    async fn ask(&self) -> Result<(), Problem> {
        let started = Instant::now();
        let oldest = Timestamp::now().before(TOKEN_LIFE);
        let since = self.read().until.unwrap_or(oldest);
        let input = Input::new().query("since", since.to_string());
        let call = Call::start(PURPOSE);
        let revoked: Revoked = self.calls.call(&call, "listRevocations", input).await?;
        let mut list = self.write();
        for entry in revoked.entries {
            let about = (entry.kind, entry.id);
            let cutoff = list.cutoffs.entry(about).or_insert(entry.revoked_before);
            *cutoff = entry.revoked_before.max(*cutoff);
        }
        list.cutoffs.retain(|_, cutoff| *cutoff >= oldest);
        list.until = Some(revoked.until);
        list.read = Some(started);
        Ok(())
    }

    fn read(&self) -> RwLockReadGuard<'_, List> {
        self.list.read().unwrap_or_else(PoisonError::into_inner)
    }

    fn write(&self) -> RwLockWriteGuard<'_, List> {
        self.list.write().unwrap_or_else(PoisonError::into_inner)
    }
}

impl Cutoffs for Revocations {
    fn revoked_before(&self, kind: &str, id: &str) -> Result<Option<Timestamp>, Cause> {
        if let Some(problem) = self.missing() {
            return Err(problem.into());
        }
        let about = (kind.to_owned(), id.to_owned());
        Ok(self.read().cutoffs.get(&about).copied())
    }
}

#[cfg(test)]
#[cfg(feature = "local-kernel")]
mod tests;

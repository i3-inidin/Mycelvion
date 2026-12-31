//! Hides whom a request reaches from the database of the guardian (K20 LLD 5). The database only
//! sees an index that is made with a data key of K18. The key belongs to the database: it is made
//! once and kept there as K18 has wrapped it, so that all instances count for the same recipients.

use std::sync::Arc;
use std::time::Duration;

use mycelvion_callctx::{Call, Pending};
use mycelvion_contract::{Catalogue, Class, Problem, with_causes};
use mycelvion_store::{Database, Parameter, Type};
use mycelvion_trust::keys::{DataKey, Keys, SealError};
use mycelvion_wire::{KeyRef, Pseudonym};
use tokio::sync::{Mutex, watch};
use tokio::time::Instant;
use tracing::warn;

use super::memory::AWAY;
use crate::domain::limits::{Count, Reached};
use crate::domain::ports::Recipients;

/// The error of the unit when K18 does not give the key.
const NO_KEY: &str = "halted.keys";

/// The purpose of the key at K18, and what has to be named again to open it.
const KEY: &str = "k20.data";
const BINDING: &str = "k20.index_key";

/// Why the guardian asks: for all requests, not for one of them.
const PURPOSE: &str = "system.recipients";

/// After this time the key is opened again, while the open one still works (K20 LLD 2).
const REFRESH: Duration = Duration::from_mins(1);
/// How long nobody asks after a failure.
const PAUSE: Duration = Duration::from_secs(2);

const READ: &str = "SELECT key, wrapped FROM index_key";
const KEEP: &str = "INSERT INTO index_key (key, wrapped) VALUES ($1, $2) ON CONFLICT DO NOTHING";

/// Makes an index for everybody whom a request reaches.
pub struct HiddenRecipients {
    database: Arc<Database>,
    keys: Arc<Keys>,
    catalogue: Arc<Catalogue>,
    kept: Mutex<Kept>,
    noted: watch::Sender<Option<String>>,
}

/// What is known about the key.
#[derive(Default)]
struct Kept {
    /// The open key, and when it was asked for.
    key: Option<(Arc<DataKey>, Instant)>,
    /// Why the last attempt failed, and when it ended.
    failure: Option<(String, Instant)>,
}

impl HiddenRecipients {
    /// Takes the database of the guardian, whose schema is current, and the way to K18.
    #[must_use]
    pub fn new(database: Arc<Database>, keys: Arc<Keys>, catalogue: Arc<Catalogue>) -> Self {
        Self {
            database,
            keys,
            catalogue,
            kept: Mutex::default(),
            noted: watch::Sender::new(None),
        }
    }

    /// Tells why the key could not be opened the last time, or nothing.
    #[must_use]
    pub fn failure(&self) -> Option<String> {
        self.noted.borrow().clone()
    }

    /// Returns the open key. Everybody who needs it at the same time waits for one attempt.
    async fn key(&self) -> Result<Arc<DataKey>, Problem> {
        let mut kept = self.kept.lock().await;
        if let Some(key) = kept.younger_than(REFRESH) {
            return Ok(key);
        }
        if let Some(reason) = kept.pausing() {
            let problem = || self.catalogue.problem(NO_KEY).because(reason);
            return kept.usable().ok_or_else(problem);
        }
        let asked = Instant::now();
        match self.open().await {
            Ok(key) => {
                let key = Arc::new(key);
                *kept = Kept {
                    key: Some((Arc::clone(&key), asked)),
                    failure: None,
                };
                self.noted.send_replace(None);
                Ok(key)
            }
            Err(problem) => {
                let reason = with_causes(&problem);
                if self.noted.send_replace(Some(reason.clone())).is_none() {
                    warn!(error = reason, "the key for recipients cannot be opened");
                }
                kept.failure = Some((reason, Instant::now()));
                kept.usable().ok_or(problem)
            }
        }
    }

    /// Lets K18 open the key of the database, or make it when there is none yet.
    async fn open(&self) -> Result<DataKey, Problem> {
        let call = Call::start(PURPOSE);
        if let Some((key, wrapped)) = self.stored().await? {
            let opened = self.keys.open_data_key(&call, key, wrapped, BINDING);
            return opened.await.map_err(|problem| self.without_key(problem));
        }
        let new = self.keys.new_data_key(&call, KEY, BINDING).await;
        let new = new.map_err(|problem| self.without_key(problem))?;
        let values: [Parameter<'_>; 2] = [
            (&new.key().as_str(), Type::TEXT),
            (&new.wrapped(), Type::BYTEA),
        ];
        let kept = self.database.execute(KEEP, &values).await;
        let kept = kept.map_err(|fault| fault.into_problem(&self.catalogue, AWAY))?;
        if kept == 1 {
            return Ok(new);
        }
        // Another instance was faster, and only its key counts.
        let stored = self.stored().await?;
        let stored = stored.ok_or_else(|| self.catalogue.unexpected("the key has gone"));
        let (key, wrapped) = stored?;
        let opened = self.keys.open_data_key(&call, key, wrapped, BINDING);
        opened.await.map_err(|problem| self.without_key(problem))
    }

    /// Reads the key as K18 has wrapped it.
    async fn stored(&self) -> Result<Option<(KeyRef, Vec<u8>)>, Problem> {
        let rows = self.database.query(READ, &[]).await;
        let rows = rows.map_err(|fault| fault.into_problem(&self.catalogue, AWAY))?;
        let Some(row) = rows.first() else {
            return Ok(None);
        };
        let defect = |error| self.catalogue.unexpected(error);
        let name: String = row.try_get(0).map_err(defect)?;
        let wrapped = row.try_get(1).map_err(defect)?;
        let name = KeyRef::parse(name);
        let name = name.map_err(|error| self.catalogue.unexpected(error))?;
        Ok(Some((name, wrapped)))
    }

    /// Returns the problem of the unit when K18 gives no key. A refusal of K18 is about the
    /// guardian and not about the request, so it halts and does not block.
    fn without_key(&self, problem: Problem) -> Problem {
        match problem.class() {
            Class::Halted | Class::Internal => problem,
            _ => self.catalogue.problem(NO_KEY).because(problem),
        }
    }
}

impl Kept {
    fn younger_than(&self, limit: Duration) -> Option<Arc<DataKey>> {
        let (_, asked) = self.key.as_ref()?;
        self.usable().filter(|_| asked.elapsed() < limit)
    }

    /// Returns the open key as long as it works.
    fn usable(&self) -> Option<Arc<DataKey>> {
        let (key, _) = self.key.as_ref()?;
        key.is_usable().then(|| Arc::clone(key))
    }

    /// Returns the reason of the last failure as long as it is too early for another attempt.
    fn pausing(&self) -> Option<String> {
        let (reason, failed) = self.failure.as_ref()?;
        (failed.elapsed() < PAUSE).then(|| reason.clone())
    }
}

/// Makes the index for one domain or address.
fn hidden(key: &DataKey, sender: &Pseudonym, reached: &Reached) -> Result<Count, SealError> {
    Ok(Count {
        kind: reached.kind,
        index: key.index(&reached.by(sender), reached.kind.word())?,
        most: reached.most,
    })
}

impl Recipients for HiddenRecipients {
    fn hide<'a>(
        &'a self,
        sender: &'a Pseudonym,
        reached: &'a [Reached],
    ) -> Pending<'a, Result<Vec<Count>, Problem>> {
        Box::pin(async move {
            if reached.is_empty() {
                return Ok(Vec::new());
            }
            let key = self.key().await?;
            let counts = reached.iter().map(|each| hidden(&key, sender, each));
            let counts = counts.collect::<Result<_, _>>();
            counts.map_err(|error| self.catalogue.problem(NO_KEY).because(error))
        })
    }
}

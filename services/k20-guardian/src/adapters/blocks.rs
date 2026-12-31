//! Events about blocks on their way to the event transport (K20 LLD 2.8). They go into the database
//! of the guardian, from where `libs/rust-events` sends them.

use std::collections::VecDeque;
use std::sync::{Arc, Mutex, MutexGuard, PoisonError};
use std::time::Duration;

use mycelvion_callctx::Pending;
use mycelvion_contract::{Cause, Contract, with_causes};
use mycelvion_store::{Database, Fault, Parameter, Type};
use mycelvion_wire::{EvidenceRef, Id, Timestamp};
use serde_json::json;
use tokio::time::sleep;
use tracing::{error, info, warn};

use super::chain::PROTOCOL;
use crate::domain::ports::{Blocks, Record};
use crate::domain::token::{Claims, SKEW};

/// The generated contract of the events.
pub const CONTRACT: &[u8] = include_bytes!("generated/k20.events.v1.json");

/// The name of the event.
const BLOCKED: &str = "k20.blocked";

/// Keeps an event and uses up its token, in one statement.
const KEEP: &str = "SELECT keep_block($1, $2, $3, $4, to_timestamp($5), to_timestamp($6))";

/// The time until the database is asked again when it has not taken an event.
const AGAIN: Duration = Duration::from_secs(5);

/// The most events that wait for the database.
const MOST: usize = 1_000;

/// Tells others about the blocks of one guardian.
pub struct Announcer {
    database: Arc<Database>,
    contract: Contract,
    source: String,
    guardian: String,
    waiting: Mutex<Waiting>,
}

/// What the database has not taken yet.
#[derive(Default)]
struct Waiting {
    events: VecDeque<Arc<Event>>,
    /// Why they wait.
    reason: Option<String>,
    /// How many events will never be sent, and why the last one of them.
    lost: Option<(u64, String)>,
}

/// An event about a block.
struct Event {
    id: Id,
    time: Timestamp,
    /// What it says, as JSON, but for what only the database knows.
    about: String,
    token: Option<Claims>,
}

impl Announcer {
    /// Takes the database of the guardian, whose schema is current, and the name in the
    /// certificate of the guardian, in full and as it calls itself.
    ///
    /// # Errors
    ///
    /// Returns why the generated contract cannot be used.
    pub fn new(database: Arc<Database>, source: String, guardian: &str) -> Result<Self, Cause> {
        Ok(Self {
            database,
            contract: Contract::load(CONTRACT)?,
            source,
            guardian: guardian.to_owned(),
            waiting: Mutex::default(),
        })
    }

    /// Asks the database again and again to take what waits. It never ends by itself.
    pub async fn follow(self: Arc<Self>) -> Cause {
        loop {
            sleep(AGAIN).await;
            self.keep_waiting().await;
        }
    }

    /// Tells how many events wait for the database or are lost, and why, or nothing.
    #[must_use]
    pub fn notice(&self) -> Option<String> {
        let waiting = self.waiting();
        let number = waiting.events.len();
        let wait = |reason: &String| format!("{number} waiting for the database: {reason}");
        let lose = |(number, reason): &(u64, String)| format!("{number} lost: {reason}");
        let waits = waiting.reason.iter().map(wait);
        let all: Vec<String> = waits.chain(waiting.lost.iter().map(lose)).collect();
        (!all.is_empty()).then(|| all.join("; "))
    }

    fn waiting(&self) -> MutexGuard<'_, Waiting> {
        self.waiting.lock().unwrap_or_else(PoisonError::into_inner)
    }

    /// Makes the event about a block. One that does not have the form of the contract is refused
    /// here, because in the database it would hold up all later ones.
    fn event(
        &self,
        record: Record<'_>,
        token: Option<&Claims>,
        entry: &EvidenceRef,
    ) -> Result<Event, Cause> {
        let mut about = json!({
            "guardian": self.guardian,
            "protocol": PROTOCOL,
            "reason": record.reason,
            "evidence": entry,
        });
        if let Some(claims) = token {
            about["token"] = json!(claims.id);
            about["action"] = json!(claims.action);
        }
        if let Some(agent) = token.and_then(Claims::agent) {
            about["agent"] = json!(agent);
        }
        if !record.rules.is_empty() {
            about["rules"] = json!(record.rules);
        }
        let (id, time) = (Id::generate(), Timestamp::now());
        let whole = json!({
            "specversion": "1.0",
            "id": id,
            "source": self.source,
            "type": BLOCKED,
            "time": time,
            "data": about,
        });
        let known = self.contract.event_type(BLOCKED);
        let known = known.ok_or("the contract does not have the event")?;
        known.check(whole.to_string().as_bytes())?;
        Ok(Event {
            id,
            time,
            about: about.to_string(),
            token: token.cloned(),
        })
    }

    /// Puts an event into the database, or keeps it here until the database takes it. As long as
    /// others wait, no request waits for another attempt.
    async fn keep(&self, event: Event) {
        let mut failure = None;
        if self.waiting().reason.is_none() {
            let Err(fault) = self.write(&event).await else {
                return;
            };
            failure = Some(with_causes(&fault));
        }
        self.waiting().add(event, failure);
    }

    /// Lets the database take what waits. One that it refuses does not hold up the others.
    async fn keep_waiting(&self) {
        let events: Vec<_> = self.waiting().events.iter().cloned().collect();
        let mut failure = None;
        for event in events {
            let Err(fault) = self.write(&event).await else {
                self.waiting().events.retain(|other| other.id != event.id);
                continue;
            };
            failure = Some(with_causes(&fault));
            if matches!(fault, Fault::Away(_)) {
                break;
            }
        }
        let mut waiting = self.waiting();
        if failure.is_some() {
            waiting.reason = failure;
        } else if waiting.events.is_empty() && waiting.reason.take().is_some() {
            info!("no event about a block waits any more");
        }
    }

    /// Puts an event into the database and uses up its token.
    async fn write(&self, event: &Event) -> Result<(), Fault> {
        let token = event.token.as_ref();
        let values: [Parameter<'_>; 6] = [
            (&event.id.as_str(), Type::TEXT),
            (&event.time.time(), Type::TIMESTAMPTZ),
            (&event.about, Type::TEXT),
            (&token.map(|claims| claims.id.as_str()), Type::TEXT),
            // The clocks of K19 and of the database may differ.
            (
                &token.map(|claims| claims.issued_at.saturating_sub(SKEW)),
                Type::INT8,
            ),
            (&token.map(|claims| claims.expires), Type::INT8),
        ];
        self.database.execute(KEEP, &values).await?;
        Ok(())
    }
}

impl Waiting {
    /// Adds an event, and why the database has not taken it if that was tried just now.
    fn add(&mut self, event: Event, failure: Option<String>) {
        if let Some(reason) = failure {
            if self.reason.is_none() {
                warn!(error = reason, "events about blocks wait");
            }
            self.reason = Some(reason);
        }
        if self.events.len() < MOST {
            self.events.push_back(Arc::new(event));
        } else {
            self.lose("too many wait for the database".to_owned());
        }
    }

    /// Counts an event that will never be sent.
    fn lose(&mut self, reason: String) {
        error!(error = reason, "an event about a block is lost");
        let before = self.lost.take().map_or(0, |(number, _)| number);
        self.lost = Some((before + 1, reason));
    }
}

impl Blocks for Announcer {
    fn tell<'a>(
        &'a self,
        record: Record<'a>,
        token: Option<&'a Claims>,
        entry: &'a EvidenceRef,
    ) -> Pending<'a, ()> {
        Box::pin(async move {
            match self.event(record, token, entry) {
                Ok(event) => self.keep(event).await,
                Err(fault) => self.waiting().lose(with_causes(fault.as_ref())),
            }
        })
    }
}

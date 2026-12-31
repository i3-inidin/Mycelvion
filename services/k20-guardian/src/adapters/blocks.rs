//! Events about blocks on their way to the event transport (K20 LLD 2.8). They go into the database
//! of the guardian, from where `libs/rust-events` sends them.

use std::collections::VecDeque;
use std::sync::{Arc, Mutex, MutexGuard, PoisonError};
use std::time::Duration;

use mycelvion_callctx::Pending;
use mycelvion_contract::{Cause, Contract, with_causes};
use mycelvion_store::{Database, Fault, Parameter, Type, answered};
use mycelvion_wire::{EvidenceRef, Id, Timestamp};
use serde_json::json;
use tokio::time::{sleep, timeout};
use tracing::{error, info, warn};

use super::chain::PROTOCOL;
use crate::domain::ports::{Blocks, Record};
use crate::domain::token::{Claims, SKEW, Tool};

/// The generated contract of the events.
pub const CONTRACT: &[u8] = include_bytes!("generated/k20.events.v1.json");

/// The name of the event.
const BLOCKED: &str = "k20.blocked";

/// Keeps an event and uses up its token, in one statement.
const KEEP: &str = "SELECT keep_block($1, $2, $3, $4, $5, to_timestamp($6), to_timestamp($7))";

/// The time that a request waits for the database to take its event.
const PATIENCE: Duration = Duration::from_secs(2);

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
    tool: Tool,
    waiting: Mutex<Waiting>,
}

/// What the database has not taken yet.
#[derive(Default)]
struct Waiting {
    events: VecDeque<Arc<Event>>,
    /// Why they wait.
    reason: Option<String>,
    /// How many events will never be sent, and what the log says about the last one of them.
    lost: Option<(u64, String)>,
}

/// An event about a block.
struct Event {
    id: Id,
    time: Timestamp,
    /// What it says, as JSON, but for what only the database knows.
    about: String,
    token: Option<Claims>,
    /// How administrators find the block.
    name: String,
}

/// Why an event is not in the database.
enum Failure {
    /// The database cannot take any event now.
    Away(String),
    /// It will never take this one.
    Refused(String),
}

impl Announcer {
    /// Takes the database of the guardian, whose schema is current, the name in the certificate of
    /// the guardian, in full and as it calls itself, and its tool.
    ///
    /// # Errors
    ///
    /// Returns why the generated contract cannot be used.
    pub fn new(
        database: Arc<Database>,
        source: String,
        guardian: &str,
        tool: Tool,
    ) -> Result<Self, Cause> {
        Ok(Self {
            database,
            contract: Contract::load(CONTRACT)?,
            source,
            guardian: guardian.to_owned(),
            tool,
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
        let lose = |(number, reason): &(u64, String)| format!("{number} lost, the last: {reason}");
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
            name: name(token, entry),
        })
    }

    /// Puts an event into the database, or keeps it here until the database takes it. As long as
    /// others wait, no request waits for another attempt.
    async fn keep(&self, event: Event) {
        {
            let mut waiting = self.waiting();
            if waiting.reason.is_some() {
                waiting.add(event);
                return;
            }
        }
        let late = || Err(Failure::Away("no answer in time".to_owned()));
        // A statement that is given up here can still succeed. Then the next attempt adds nothing.
        let kept = timeout(PATIENCE, self.write(&event)).await;
        match kept.unwrap_or_else(|_| late()) {
            Ok(()) => {}
            Err(Failure::Refused(reason)) => self.waiting().lose(&event.name, &reason),
            Err(Failure::Away(reason)) => {
                warn!(error = reason, "events about blocks wait");
                let mut waiting = self.waiting();
                waiting.reason = Some(reason);
                waiting.add(event);
            }
        }
    }

    /// Lets the database take what waits. One that it refuses does not hold up the others.
    async fn keep_waiting(&self) {
        let events: Vec<_> = self.waiting().events.iter().cloned().collect();
        let mut failure = None;
        for event in events {
            let refused = match self.write(&event).await {
                Ok(()) => None,
                Err(Failure::Refused(reason)) => Some(reason),
                Err(Failure::Away(reason)) => {
                    failure = Some(reason);
                    break;
                }
            };
            let mut waiting = self.waiting();
            waiting.events.retain(|other| other.id != event.id);
            if let Some(reason) = refused {
                waiting.lose(&event.name, &reason);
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
    async fn write(&self, event: &Event) -> Result<(), Failure> {
        let token = event.token.as_ref();
        let is_ours = token.is_some_and(|claims| self.tool.is(&claims.tool));
        let values: [Parameter<'_>; 7] = [
            (&event.id.as_str(), Type::TEXT),
            (&event.time.time(), Type::TIMESTAMPTZ),
            (&event.about, Type::TEXT),
            (&token.map(|claims| claims.id.as_str()), Type::TEXT),
            (&is_ours, Type::BOOL),
            // The clocks of K19 and of the database may differ.
            (
                &token.map(|claims| claims.issued_at.saturating_sub(SKEW)),
                Type::INT8,
            ),
            (&token.map(|claims| claims.expires), Type::INT8),
        ];
        let away = |fault: Fault| Failure::Away(with_causes(&fault));
        // Whoever cannot sign in can later, when somebody has acted, and this event is not why.
        let session = self.database.session().await.map_err(away)?;
        match answered(session.execute_typed(KEEP, &values)).await {
            Ok(_) => Ok(()),
            Err(fault @ Fault::Away(_)) => Err(away(fault)),
            Err(fault @ Fault::Defect(_)) => Err(Failure::Refused(with_causes(&fault))),
        }
    }
}

/// Names a block as the administrators find it at K19 and K11, and in the evidence chain.
fn name(token: Option<&Claims>, entry: &EvidenceRef) -> String {
    let EvidenceRef { sequence, hash } = entry;
    let evidence = format!("evidence {sequence}@{hash}");
    match token {
        Some(claims) => format!("token {}, {evidence}", claims.id),
        None => format!("no valid token, {evidence}"),
    }
}

impl Waiting {
    /// Adds an event if there is a place for it.
    fn add(&mut self, event: Event) {
        if self.events.len() < MOST {
            self.events.push_back(Arc::new(event));
        } else {
            self.lose(&event.name, "too many wait for the database");
        }
    }

    /// Counts an event that will never be sent. The log names the block, because K11 takes the end
    /// of its execution for unknown, and somebody has to find out what it was.
    fn lose(&mut self, name: &str, reason: &str) {
        let error = format!("{name}: {reason}");
        error!(error, "an event about a block is lost");
        let before = self.lost.take().map_or(0, |(number, _)| number);
        self.lost = Some((before + 1, error));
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
                Err(fault) => {
                    let reason = with_causes(fault.as_ref());
                    self.waiting().lose(&name(token, entry), &reason);
                }
            }
        })
    }
}

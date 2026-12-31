//! The events that wait in the database of a unit, and how they get to the event transport.

use std::sync::Arc;
use std::time::Duration;

use mycelvion_contract::{Cause, Contract, with_causes};
use mycelvion_service::{Base, Gauge, Name};
use mycelvion_store::{Database, Parameter, Type};
use mycelvion_wire::Timestamp;
use tokio::sync::watch;
use tokio::time::sleep;
use tracing::{info, warn};

use crate::channel::Channel;
use crate::event::Event;
use crate::publisher::Publisher;

/// The table in which events wait. A unit gives it to its database as one of its steps, and writes
/// every event into it in the same statement as the change that the event is about.
pub const TABLE: &str = include_str!("outbox.sql");

const OLDEST: &str = "SELECT id, name, time, data FROM outbox ORDER BY sequence LIMIT 1";

const REMOVE: &str = "DELETE FROM outbox WHERE id = $1";

/// The time between two looks into the table.
const PAUSE: Duration = Duration::from_secs(1);

/// The time until it is tried again when an event could not be sent.
const AGAIN: Duration = Duration::from_secs(5);

/// The events of a unit that wait for the event transport.
pub struct Outbox {
    publisher: Publisher,
    /// How long the oldest one waits.
    age: Gauge,
}

impl Outbox {
    /// Reads the settings of a unit that publishes the events of a contract. Their faults are in
    /// the settings afterwards.
    ///
    /// # Errors
    ///
    /// Returns why the generated contract cannot be used.
    pub fn new(base: &mut Base, contract: &[u8]) -> Result<Self, Cause> {
        let publisher = Publisher::new(base, Contract::load(contract)?);
        let age = base.telemetry.gauge("outbox.age", "s", &[Name::Kind]);
        Ok(Self { publisher, age })
    }

    /// Sends what is in the table [`TABLE`] of the database, as long as the unit runs. The unit
    /// does its work without the transport; as long as an event waits because something fails, the
    /// health has a notice that says since when and why.
    pub fn start(self, base: &Base, database: Arc<Database>) {
        let (report, waiting) = watch::channel(None);
        base.run("events", self.run(database, report));
        base.health
            .add_notice("events", move || waiting.borrow().clone());
    }

    /// Sends what waits again and again, and logs every change of what fails. It never ends by
    /// itself.
    async fn run(self, database: Arc<Database>, report: watch::Sender<Option<String>>) -> Cause {
        loop {
            let failure = self.send_all(&database).await.err();
            let failure = failure.map(|cause| with_causes(cause.as_ref()));
            let known = report.send_replace(failure.clone());
            match (&known, &failure) {
                (None, Some(error)) => warn!(error, "events wait"),
                (Some(_), None) => info!("no event waits any more"),
                _ => {}
            }
            sleep(if failure.is_some() { AGAIN } else { PAUSE }).await;
        }
    }

    /// Sends everything that waits now, or returns why the oldest event still waits.
    async fn send_all(&self, database: &Database) -> Result<(), Cause> {
        let mut channel = None;
        while let Some(event) = oldest(database).await? {
            if let Err(cause) = self.send(&mut channel, &event, database).await {
                let age = Timestamp::now().since(event.time);
                self.age.set(age.as_secs_f64(), &["event"]);
                let cause = with_causes(cause.as_ref());
                return Err(format!("{} waits since {}: {cause}", event.name, event.time).into());
            }
        }
        self.age.set(0.0, &["event"]);
        Ok(())
    }

    /// Sends one event and takes it out of the table. When that fails, or when another instance of
    /// the unit sends it at the same moment, it is sent twice. The transport keeps the first one.
    async fn send(
        &self,
        channel: &mut Option<Channel>,
        event: &Event,
        database: &Database,
    ) -> Result<(), Cause> {
        let channel = match channel {
            Some(open) => open,
            none => none.insert(self.publisher.connect().await?),
        };
        self.publisher.publish(channel, event).await?;
        let id: [Parameter<'_>; 1] = [(&event.id.as_str(), Type::TEXT)];
        database.execute(REMOVE, &id).await?;
        Ok(())
    }
}

/// Finds the event that is the next one.
async fn oldest(database: &Database) -> Result<Option<Event>, Cause> {
    let found = database.query(OLDEST, &[]).await?;
    found.first().map(Event::read).transpose()
}

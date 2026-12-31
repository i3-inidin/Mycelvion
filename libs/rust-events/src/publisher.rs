//! Storing events in the event transport.

use std::sync::Arc;

use mycelvion_contract::{Cause, Contract};
use mycelvion_identity::Identity;
use mycelvion_service::{Base, Counter, Name};
use serde::Deserialize;

use crate::channel::Channel;
use crate::event::{Event, MEDIA_TYPE};

/// The name in the certificate of the server when nothing else is set.
pub(crate) const SERVER: &str = "k18-nats";

/// Publishes the events of one unit.
pub(crate) struct Publisher {
    contract: Contract,
    identity: Arc<Identity>,
    address: String,
    server: String,
    published: Counter,
}

/// What the transport says about an event.
#[derive(Deserialize)]
struct Answer {
    /// The stream that has it.
    stream: Option<String>,
    error: Option<Refusal>,
}

/// Why the transport does not store an event.
#[derive(Deserialize)]
struct Refusal {
    description: String,
}

impl Publisher {
    /// Reads the settings of a unit. Their faults are in the settings afterwards.
    pub(crate) fn new(base: &mut Base, contract: Contract) -> Self {
        let server = base.settings.optional("EVENTS_SERVER");
        let attributes = &[Name::Subject, Name::Outcome];
        let published = base
            .telemetry
            .counter("events.published", "{event}", attributes);
        Self {
            contract,
            identity: Arc::clone(&base.identity),
            address: base.settings.endpoint("EVENTS_ADDRESS"),
            server: server.unwrap_or_else(|| SERVER.to_owned()),
            published,
        }
    }

    /// Opens a connection. It is meant for what waits now, so that a renewed certificate and a new
    /// revocation list count the next time.
    pub(crate) async fn connect(&self) -> Result<Channel, Cause> {
        Channel::open(&self.identity, &self.server, &self.address).await
    }

    /// Returns when the transport has stored an event.
    pub(crate) async fn publish(&self, channel: &mut Channel, event: &Event) -> Result<(), Cause> {
        let source = self.identity.name().to_string();
        let (subject, text) = event.form(&self.contract, &source)?;
        let headers = [
            ("Content-Type", MEDIA_TYPE),
            ("Nats-Msg-Id", event.id.as_str()),
            ("Nats-Expected-Stream", self.contract.component()),
        ];
        let answer = channel.ask(subject, &headers, &text).await;
        let stored = answer.and_then(|answer| self.confirm(&answer));
        let outcome = if stored.is_ok() { "done" } else { "failed" };
        self.published.add(1, &[subject, outcome]);
        stored
    }

    /// Reads whether the stream of the component has an event. The server recognises one that it
    /// has stored before, and says yes to it as well.
    fn confirm(&self, answer: &[u8]) -> Result<(), Cause> {
        let answer: Answer = serde_json::from_slice(answer)?;
        match answer.error {
            Some(refusal) => Err(refusal.description.into()),
            None if answer.stream.as_deref() == Some(self.contract.component()) => Ok(()),
            None => Err("the answer does not say that the event is stored".into()),
        }
    }
}

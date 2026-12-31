//! Events that a component publishes over the event transport (ADR-0036): under which subject, and
//! which form they have.

use std::sync::Arc;

use serde::Deserialize;

use crate::check::{Fault, Schemas};

/// An event as the generated file describes it.
#[derive(Deserialize)]
pub(crate) struct DescribedEvent {
    #[serde(rename = "message")]
    name: String,
    subject: String,
    /// The name of the schema.
    pub(crate) schema: String,
}

/// One kind of event.
pub struct EventType {
    described: DescribedEvent,
    schemas: Arc<Schemas>,
}

impl EventType {
    /// Connects a described event with the schemas of its contract.
    pub(crate) fn new(described: DescribedEvent, schemas: &Arc<Schemas>) -> Self {
        Self {
            described,
            schemas: Arc::clone(schemas),
        }
    }

    /// Returns the name, e.g. `k18.key.locked`.
    #[must_use]
    pub fn name(&self) -> &str {
        &self.described.name
    }

    /// Returns the subject under which it is published, e.g. `mycelvion.k18.keys`.
    #[must_use]
    pub fn subject(&self) -> &str {
        &self.described.subject
    }

    /// Checks an event, given as the JSON text that others get.
    ///
    /// # Errors
    ///
    /// Returns a [`Fault`] when it does not have the form of the contract.
    pub fn check(&self, text: &[u8]) -> Result<(), Fault> {
        let schema = &self.described.schema;
        self.schemas.check_text("event", schema, text)
    }
}

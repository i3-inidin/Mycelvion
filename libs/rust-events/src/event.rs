//! The form in which others get an event: a `CloudEvent` as JSON.

use mycelvion_contract::{Cause, Contract};
use mycelvion_store::Row;
use mycelvion_wire::{Id, Timestamp};
use serde::Serialize;
use serde_json::Value;

/// The media type of an event on the transport.
pub(crate) const MEDIA_TYPE: &str = "application/cloudevents+json";

/// An event that waits in the database of its unit.
#[derive(Debug, Clone, PartialEq, Serialize)]
pub(crate) struct Event {
    /// Receivers recognise a repeat by it.
    pub(crate) id: Id,
    #[serde(rename = "type")]
    pub(crate) name: String,
    pub(crate) time: Timestamp,
    pub(crate) data: Value,
}

/// An event with what is the same for all of a unit.
#[derive(Serialize)]
struct CloudEvent<'a> {
    specversion: &'static str,
    source: &'a str,
    #[serde(flatten)]
    event: &'a Event,
}

impl Event {
    /// Reads a row of the table.
    pub(crate) fn read(row: &Row) -> Result<Self, Cause> {
        Ok(Self {
            id: Id::parse(row.try_get::<_, &str>("id")?)?,
            name: row.try_get("name")?,
            time: Timestamp::at(row.try_get("time")?),
            data: serde_json::from_str(row.try_get("data")?)?,
        })
    }

    /// Returns the subject of the event and its text, if both are in the contract.
    pub(crate) fn form<'a>(
        &self,
        contract: &'a Contract,
        source: &str,
    ) -> Result<(&'a str, Vec<u8>), Cause> {
        let unknown = || format!("{} has no event {}", contract.name(), self.name);
        let known = contract.event_type(&self.name).ok_or_else(unknown)?;
        let text = serde_json::to_vec(&CloudEvent {
            specversion: "1.0",
            source,
            event: self,
        })?;
        known.check(&text)?;
        Ok((known.subject(), text))
    }
}

//! The operations `createKey`, `getKey` and `rotateKey`.

use std::sync::Arc;

use http::StatusCode;
use mycelvion_contract::Problem;
use mycelvion_service::{Answer, Outcome, Request};
use mycelvion_wire::{KeyRef, Timestamp};
use serde::{Deserialize, Serialize};

use super::Api;
use crate::domain::Refusal;
use crate::domain::facade::{CreateOrder, Description};
use crate::domain::rings::{Period, Retention, Ring};

/// The body of a request.
#[derive(Deserialize)]
struct CreateRequest {
    purpose: String,
    ring: Option<Wanted>,
}

/// The ring that a caller wants to have.
#[derive(Deserialize)]
struct Wanted {
    holder: String,
    year: Option<u16>,
    retention: Option<Retention>,
}

/// What is told about a key.
#[derive(Serialize)]
struct Key<'a> {
    #[serde(rename = "ref")]
    reference: &'a KeyRef,
    purpose: &'a str,
    algorithm: &'static str,
    state: &'static str,
    store: &'a str,
    #[serde(skip_serializing_if = "Option::is_none")]
    ring: Option<String>,
    created: Timestamp,
    #[serde(skip_serializing_if = "Option::is_none")]
    rotation_due: Option<Timestamp>,
}

impl CreateRequest {
    fn order(self) -> Result<CreateOrder, Refusal> {
        let purpose = self.purpose;
        let ring = self.ring.map(|wanted| {
            let period = match (wanted.year, wanted.retention) {
                (Some(year), Some(retention)) => Some(Period { year, retention }),
                (None, None) => None,
                _ => return Err(Refusal::Invalid("year and retention belong together")),
            };
            let ring = Ring::new(&purpose, &wanted.holder, period);
            ring.map_err(|_| Refusal::Invalid("the holder is no pseudonym"))
        });
        let ring = ring.transpose()?;
        Ok(CreateOrder { purpose, ring })
    }
}

impl<'a> From<&'a Description> for Key<'a> {
    fn from(description: &'a Description) -> Self {
        let version = &description.version;
        Self {
            reference: &version.reference,
            purpose: version.reference.purpose(),
            algorithm: version.kind.algorithm(),
            state: version.state(Timestamp::now()).name(),
            store: &version.store,
            ring: description.ring.as_ref().map(Ring::to_string),
            created: version.created,
            rotation_due: description.rotation_due,
        }
    }
}

/// Creates a ring, or a key that exists only on request.
pub(super) async fn create(api: Arc<Api>, request: Request) -> Outcome {
    let body: CreateRequest = api.read(&request)?;
    let order = api.told(body.order())?;
    let created = api.told(api.facade.create(&request.call, order).await)?;
    Ok(Answer::json(StatusCode::CREATED, &Key::from(&created)))
}

/// Tells what is known about a version.
pub(super) async fn describe(api: Arc<Api>, request: Request) -> Outcome {
    let version = named(&api, &request)?;
    let found = api.told(api.facade.describe(&request.call, &version).await)?;
    Ok(Answer::json(StatusCode::OK, &Key::from(&found)))
}

/// Creates the version after another one.
pub(super) async fn rotate(api: Arc<Api>, request: Request) -> Outcome {
    let version = named(&api, &request)?;
    let next = api.told(api.facade.rotate(&request.call, &version).await)?;
    Ok(Answer::json(StatusCode::ACCEPTED, &Key::from(&next)))
}

/// Returns the version that the path names.
fn named(api: &Api, request: &Request) -> Result<KeyRef, Problem> {
    let version = KeyRef::parse(request.path("ref").unwrap_or_default());
    version.map_err(|error| api.catalogue.unexpected(error))
}

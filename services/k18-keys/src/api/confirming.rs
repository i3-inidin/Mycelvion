//! The operations `getLockedKeys` and `confirmSignatures`.

use std::sync::Arc;

use http::StatusCode;
use mycelvion_service::{Answer, Outcome, Request};
use mycelvion_wire::Timestamp;
use serde::{Deserialize, Serialize};
use serde_json::{Value, to_value};

use super::Api;
use crate::domain::facade::LockedKey;
use crate::domain::journal::JournalRef;
use crate::domain::signatures::{Claim, Entry};

/// The member that says in a key set whether a key still signs. A key without a set has none.
const STATE: &str = "x-mycelvion-state";

/// The locked versions. This is no key set on purpose: whoever reads one trusts its keys.
#[derive(Serialize)]
struct LockedKeys {
    locked: Vec<Locked>,
}

#[derive(Serialize)]
struct Locked {
    key: Value,
    #[serde(skip_serializing_if = "Option::is_none")]
    locked_at: Option<Timestamp>,
}

/// The body of a question.
#[derive(Deserialize)]
struct ConfirmRequest {
    purpose: String,
    signatures: Vec<Claim>,
}

/// What the journal says.
#[derive(Serialize)]
#[serde(tag = "result", rename_all = "snake_case")]
enum ConfirmResult {
    Made {
        time: Timestamp,
        journal: JournalRef,
    },
    NotFound,
}

impl Locked {
    fn new(locked: &LockedKey) -> Result<Self, serde_json::Error> {
        let mut key = to_value(&locked.key)?;
        if let Some(members) = key.as_object_mut() {
            members.remove(STATE);
        }
        Ok(Self {
            key,
            locked_at: locked.locked_at,
        })
    }
}

impl From<Option<Entry>> for ConfirmResult {
    fn from(found: Option<Entry>) -> Self {
        found.map_or(Self::NotFound, |entry| Self::Made {
            time: entry.time,
            journal: entry.place,
        })
    }
}

/// Lists the locked versions of a purpose.
pub(super) async fn locked_keys(api: Arc<Api>, request: Request) -> Outcome {
    let purpose = request.path("purpose").unwrap_or_default();
    let found = api.facade.locked_keys(&request.call, purpose).await;
    let locked: Result<_, _> = api.told(found)?.iter().map(Locked::new).collect();
    let locked = locked.map_err(|error| api.catalogue.unexpected(error))?;
    Ok(Answer::json(StatusCode::OK, &LockedKeys { locked }))
}

/// Tells whether K18 has made signatures.
pub(super) async fn confirm(api: Arc<Api>, request: Request) -> Outcome {
    let body: ConfirmRequest = api.read(&request)?;
    let ConfirmRequest {
        purpose,
        signatures,
    } = body;
    let facade = &api.facade;
    let found = facade.confirm(&request.call, &purpose, signatures).await;
    let result = ConfirmResult::from(api.told(found)?);
    Ok(Answer::json(StatusCode::OK, &result))
}

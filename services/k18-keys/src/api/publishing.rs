//! The operations `jwksForPurpose`, `jwksAll` and `health`.

use std::sync::Arc;

use http::StatusCode;
use mycelvion_jose_pq::KeySet;
use mycelvion_service::{Answer, Outcome, Request};

use super::Api;
use crate::domain::Refusal;
use crate::domain::rings::Ring;

/// The media type of a key set (RFC 7517, 8.5).
const KEY_SET: &str = "application/jwk-set+json";

/// Publishes the verification keys of one purpose, or of one ring.
pub(super) async fn keys_of_purpose(api: Arc<Api>, request: Request) -> Outcome {
    let purpose = request.path("purpose").unwrap_or_default();
    let ring = request.query("ring").map(Ring::parse).transpose();
    let ring = ring.map_err(|_| Refusal::Invalid("there is no such ring"));
    let keys = api.facade.verification_keys(purpose, api.told(ring)?).await;
    Ok(published(&api.told(keys)?))
}

/// Publishes the verification keys of all purposes without rings.
pub(super) async fn all_keys(api: Arc<Api>, _: Request) -> Outcome {
    let keys = api.facade.all_verification_keys().await;
    Ok(published(&api.told(keys)?))
}

/// Tells how the facade and its key store are.
pub(super) fn health(api: &Api) -> Answer {
    Answer::json(StatusCode::OK, &api.facade.health())
}

fn published(keys: &KeySet) -> Answer {
    Answer::of(StatusCode::OK, KEY_SET, keys)
}

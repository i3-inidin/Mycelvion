//! The operations `destroy` and `getDestructionCertificate`.

use std::sync::Arc;

use http::header::LOCATION;
use http::{HeaderValue, StatusCode};
use mycelvion_jose_pq::SignatureSet;
use mycelvion_service::{Answer, Outcome, Request};
use mycelvion_wire::{EvidenceRef, Id, KeyRef, Timestamp};
use serde::{Deserialize, Serialize};

use super::Api;
use crate::domain::Refusal;
use crate::domain::destruction::{Content, Destruction, Reason, Subject};
use crate::domain::facade::DestroyOrder;
use crate::domain::rings::Ring;

/// The body of a request.
#[derive(Deserialize)]
struct DestructionRequest {
    key: Option<KeyRef>,
    ring: Option<String>,
    reason: Reason,
    request: Id,
    hold_checked: Option<Timestamp>,
}

/// How far a destruction is, with its proof.
#[derive(Serialize)]
struct DestructionCertificate<'a> {
    #[serde(flatten)]
    content: &'a Content,
    state: &'static str,
    #[serde(skip_serializing_if = "Option::is_none")]
    signature: Option<&'a SignatureSet>,
    #[serde(skip_serializing_if = "Option::is_none")]
    evidence: Option<&'a EvidenceRef>,
}

impl DestructionRequest {
    fn order(self) -> Result<DestroyOrder, Refusal> {
        let subject = match (self.ring, self.key) {
            (Some(ring), None) => {
                let ring = Ring::parse(&ring);
                Subject::Ring(ring.map_err(|_| Refusal::Invalid("there is no such ring"))?)
            }
            (None, Some(version)) => Subject::Key(version),
            _ => return Err(Refusal::Invalid("either a ring or a key is destroyed")),
        };
        Ok(DestroyOrder {
            subject,
            reason: self.reason,
            request: self.request,
            hold_checked: self.hold_checked,
        })
    }
}

impl<'a> From<&'a Destruction> for DestructionCertificate<'a> {
    fn from(destruction: &'a Destruction) -> Self {
        let content = &destruction.content;
        Self {
            content,
            state: content.state(Timestamp::now()),
            signature: destruction.signature.as_ref(),
            evidence: destruction.evidence.as_ref(),
        }
    }
}

/// Destroys a ring, or one version of its key.
pub(super) async fn destroy(api: Arc<Api>, request: Request) -> Outcome {
    let body: DestructionRequest = api.read(&request)?;
    let order = api.told(body.order())?;
    let destruction = api.told(api.facade.destroy(&request.call, order).await)?;
    let place = format!("/v1/destructions/{}", destruction.content.id);
    let place = HeaderValue::try_from(place).map_err(|error| api.catalogue.unexpected(error))?;
    let certificate = DestructionCertificate::from(&destruction);
    let answer = Answer::json(StatusCode::ACCEPTED, &certificate);
    Ok(answer.with_header(LOCATION, place))
}

/// Tells how far a destruction is.
pub(super) async fn certificate(api: Arc<Api>, request: Request) -> Outcome {
    let id = Id::parse(request.path("id").unwrap_or_default());
    let id = id.map_err(|error| api.catalogue.unexpected(error))?;
    let destruction = api.told(api.facade.certificate(&request.call, &id).await)?;
    let certificate = DestructionCertificate::from(&destruction);
    Ok(Answer::json(StatusCode::OK, &certificate))
}

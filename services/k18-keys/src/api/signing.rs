//! The operation `sign`.

use std::sync::Arc;

use base64::Engine;
use base64::engine::general_purpose::URL_SAFE_NO_PAD;
use http::StatusCode;
use mycelvion_jose_pq::Algorithm;
use mycelvion_service::{Answer, Outcome, Request};
use mycelvion_wire::{Hash, KeyRef};
use serde::{Deserialize, Serialize};

use super::{Api, from_base64_url};
use crate::domain::Refusal;
use crate::domain::facade::{SignOrder, Signature};
use crate::domain::journal::JournalRef;
use crate::domain::store::Input;

/// The body of a request.
#[derive(Deserialize)]
struct SignRequest {
    purpose: String,
    algorithm: Algorithm,
    key: Option<KeyRef>,
    additional: Option<Algorithm>,
    additional_key: Option<KeyRef>,
    hash: Option<Hash>,
    mu: Option<String>,
    message: Option<String>,
}

/// The body of an answer.
#[derive(Serialize)]
struct SignResult {
    #[serde(flatten)]
    first: Part,
    #[serde(skip_serializing_if = "Option::is_none")]
    additional: Option<Part>,
    journal: JournalRef,
}

/// A signature in the form of the contract.
#[derive(Serialize)]
struct Part {
    key: KeyRef,
    algorithm: Algorithm,
    signature: String,
}

impl SignRequest {
    /// Puts together what belongs to the same algorithm.
    fn order(self) -> Result<SignOrder, Refusal> {
        let mut keys = vec![(self.algorithm, self.key)];
        match (self.additional, self.additional_key) {
            (Some(algorithm), key) => keys.push((algorithm, key)),
            (None, Some(_)) => return Err(Refusal::Invalid("additional_key without additional")),
            (None, None) => {}
        }
        let mut inputs: Vec<Input> = self.hash.map(Input::Hash).into_iter().collect();
        if let Some(mu) = &self.mu {
            let fault = "mu is not 64 bytes in Base64";
            let mu = from_base64_url(mu, fault)?.try_into();
            inputs.push(Input::Mu(mu.map_err(|_| Refusal::Invalid(fault))?));
        }
        if let Some(message) = &self.message {
            let message = from_base64_url(message, "message is not Base64")?;
            inputs.push(Input::Statement(message));
        }
        Ok(SignOrder {
            purpose: self.purpose,
            keys,
            inputs,
        })
    }
}

impl From<Signature> for Part {
    fn from(signature: Signature) -> Self {
        Self {
            key: signature.key,
            algorithm: signature.algorithm,
            signature: URL_SAFE_NO_PAD.encode(&signature.value),
        }
    }
}

/// Signs with the keys of a purpose.
pub(super) async fn sign(api: Arc<Api>, request: Request) -> Outcome {
    let body: SignRequest = api.read(&request)?;
    let order = api.told(body.order())?;
    let signed = api.told(api.facade.sign(&request.call, order).await)?;
    let mut parts = signed.signatures.into_iter().map(Part::from);
    let Some(first) = parts.next() else {
        return Err(api.catalogue.unexpected("signed with no key"));
    };
    let result = SignResult {
        first,
        additional: parts.next(),
        journal: signed.entry,
    };
    Ok(Answer::json(StatusCode::OK, &result))
}

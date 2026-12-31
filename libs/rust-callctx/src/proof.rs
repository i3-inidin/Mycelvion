//! The check of proofs of possession for access tokens (`DPoP`, RFC 9449): the caller signs method,
//! address and token with the key the token is bound to, so a stolen token is useless.

use std::collections::HashMap;
use std::sync::{Mutex, PoisonError};

use aws_lc_rs::digest::{SHA256, digest};
use base64::Engine;
use base64::engine::general_purpose::URL_SAFE_NO_PAD;
use http::HeaderName;
use http::header::HOST;
use http::request::Parts;
use mycelvion_jose_pq::{Algorithm, verify};
use mycelvion_wire::{Id, read};
use serde::Deserialize;

use crate::verifier::SKEW;

/// Carries the proof of possession.
pub(crate) const PROOF: HeaderName = HeaderName::from_static("dpop");

/// The type of a proof.
pub(crate) const KIND: &str = "dpop+jwt";

/// The age of a proof in seconds.
const MAX_AGE: i64 = 60;

/// Bounds the memory of seen proofs; more would mean more than a thousand calls a second.
const MAX_SEEN: usize = 100_000;

/// The payload of a proof.
#[derive(Deserialize)]
struct Claims {
    jti: Id,
    htm: String,
    htu: String,
    iat: i64,
    ath: String,
}

/// Checks proofs and accepts each one once.
#[derive(Default)]
pub(crate) struct Proofs {
    /// The end of the time in which a proof could be shown again.
    seen: Mutex<HashMap<String, i64>>,
}

impl Proofs {
    /// Checks form, signature, request, age and first use of the proof that comes with a token.
    /// The key travels in the proof itself, so it counts only when the token is bound to it.
    pub(crate) fn check(
        &self,
        request: &Parts,
        token: &str,
        thumbprint: &str,
        now: i64,
    ) -> Result<(), String> {
        let mut given = request.headers.get_all(PROOF).iter();
        let (Some(text), None) = (given.next(), given.next()) else {
            return Err("there is not exactly one proof of possession".to_owned());
        };
        let text = text.to_str().map_err(|_| "proof of possession: no text")?;
        let message = verify(text, KIND, &[Algorithm::MlDsa65], |header| {
            let offered = header.key.clone()?;
            (offered.thumbprint() == thumbprint).then_some(offered)
        })
        .map_err(|error| format!("proof of possession: {error}"))?;
        let proof: Claims =
            read(&message.payload).map_err(|error| format!("proof of possession: {error}"))?;
        let wanted = address(request);
        if proof.htm != request.method.as_str() || Some(proof.htu) != wanted {
            return Err("proof for another request".to_owned());
        }
        if proof.ath != token_hash(token) {
            return Err("proof for another token".to_owned());
        }
        if now.saturating_sub(proof.iat) > MAX_AGE || proof.iat.saturating_sub(now) > SKEW {
            return Err("proof is not from now".to_owned());
        }
        if !self.is_first(format!("{thumbprint}/{}", proof.jti), now) {
            return Err("proof was used before".to_owned());
        }
        Ok(())
    }

    /// Reports whether a proof is seen for the first time. When the memory is full, the proof is
    /// refused, because it could not be told from a repeated one later.
    fn is_first(&self, proof: String, now: i64) -> bool {
        let mut seen = self.seen.lock().unwrap_or_else(PoisonError::into_inner);
        if seen.len() >= MAX_SEEN {
            seen.retain(|_, end| *end >= now);
        }
        if seen.len() >= MAX_SEEN || seen.contains_key(&proof) {
            return false;
        }
        seen.insert(proof, now + MAX_AGE + 2 * SKEW);
        true
    }
}

/// Returns the address of a request as a proof names it: without query and fragment.
fn address(request: &Parts) -> Option<String> {
    let host = match request.uri.authority() {
        Some(authority) => authority.as_str(),
        None => request.headers.get(HOST)?.to_str().ok()?,
    };
    Some(format!("https://{host}{}", request.uri.path()))
}

/// Returns the hash of a token as a proof carries it.
pub(crate) fn token_hash(token: &str) -> String {
    URL_SAFE_NO_PAD.encode(digest(&SHA256, token.as_bytes()))
}

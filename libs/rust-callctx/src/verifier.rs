//! The offline check of access tokens (K02 LLD 4.3).

use std::sync::Arc;

use http::header::AUTHORIZATION;
use http::request::Parts;
use mycelvion_contract::{Cause, Contract, Unusable};
use mycelvion_jose_pq::{Algorithm, KeySet, verify};
use mycelvion_wire::{Timestamp, read};

use crate::proof::Proofs;
use crate::{Pending, Token};

#[cfg(test)]
#[cfg(feature = "local-issuer")]
mod tests;

/// The type of an access token and the purpose of its keys in K18.
pub(crate) const KIND: &str = "at+jwt";
const PURPOSE: &str = "k02.access-token";

/// The clock skew between two components, and the longest lives of tokens, in seconds.
pub(crate) const SKEW: i64 = 30;
const MAX_LIFE: i64 = 5 * 60;
const MAX_STEP_LIFE: i64 = 3 * 60;

/// The nanoseconds of a second.
const NANOSECONDS: i128 = 1_000_000_000;

/// The form of the claims.
const CLAIMS: &[u8] = include_bytes!("generated/k02.access-token.v1.json");

/// Why a token does not count.
#[derive(Debug, thiserror::Error)]
pub enum TokenFault {
    /// The token or its proof is not valid. The reason is for the log and the evidence chain, not
    /// for the caller.
    #[error("access token refused: {0}")]
    Refused(String),
    /// The token can be neither accepted nor refused, because the keys or the cut-off list are not
    /// available. The component halts then (ADR-0014).
    #[error("access token cannot be verified")]
    Unverifiable(#[source] Cause),
    /// Signature and times of the token are right, but its proof cannot be remembered, because too
    /// many calls with a proof have come in the last two minutes. Whether the token was revoked is
    /// not checked then.
    #[error("no place for another proof of possession, {0} are remembered")]
    Overloaded(usize),
}

/// Gives the verification keys of `k02.access-token`, at most five minutes old.
pub trait TokenKeys: Send + Sync {
    /// Returns the current keys, or why there are none.
    fn token_keys(&self) -> Pending<'_, Result<KeySet, Cause>>;
}

/// Tells from when on tokens are invalid (K02 LLD 6.4).
pub trait Cutoffs: Send + Sync {
    /// Returns the cut-off of something a token names. The kind is that of the revocation list:
    /// `principal`, `agent`, `runtime`, `delegation`, `area` or `task_plan`.
    ///
    /// # Errors
    ///
    /// Returns why the list is too old to decide.
    fn revoked_before(&self, kind: &str, id: &str) -> Result<Option<Timestamp>, Cause>;
}

/// Checks the tokens of requests for one component.
pub struct Verifier {
    issuer: String,
    audience: String,
    claims: Contract,
    keys: Arc<dyn TokenKeys>,
    cutoffs: Arc<dyn Cutoffs>,
    proofs: Proofs,
}

impl Verifier {
    /// Creates a verifier. The issuer is the address of the installation's K02, the audience the
    /// component's own number, e.g. `k18`.
    ///
    /// # Errors
    ///
    /// Returns [`Unusable`] when the contract of the claims cannot be read.
    pub fn new(
        issuer: &str,
        audience: &str,
        keys: Arc<dyn TokenKeys>,
        cutoffs: Arc<dyn Cutoffs>,
    ) -> Result<Self, Unusable> {
        Ok(Self {
            issuer: issuer.to_owned(),
            audience: audience.to_owned(),
            claims: Contract::load(CLAIMS)?,
            keys,
            cutoffs,
            proofs: Proofs::default(),
        })
    }

    /// Remembers at most this many proofs of possession, and not as many as come with 2,000 calls a
    /// second.
    #[must_use]
    pub fn remembering(mut self, proofs: usize) -> Self {
        self.proofs.limit = proofs;
        self
    }

    /// Returns the token of a request, or `None` when the request has none.
    ///
    /// # Errors
    ///
    /// Returns why the token does not count.
    pub async fn verify(&self, request: &Parts) -> Result<Option<Token>, TokenFault> {
        self.verify_at(request, Timestamp::now()).await
    }

    async fn verify_at(
        &self,
        request: &Parts,
        now: Timestamp,
    ) -> Result<Option<Token>, TokenFault> {
        let mut given = request.headers.get_all(AUTHORIZATION).iter();
        let Some(first) = given.next() else {
            return Ok(None);
        };
        let text = first.to_str().ok();
        let bearer = text.and_then(|text| text.strip_prefix("Bearer "));
        let (Some(text), None) = (bearer, given.next()) else {
            let reason = "the authorization header is not one bearer token";
            return Err(TokenFault::Refused(reason.to_owned()));
        };
        let keys = self.keys.token_keys().await;
        let keys = keys.map_err(TokenFault::Unverifiable)?;
        let now = now.time().unix_timestamp();
        let token = self.read(text, &keys).map_err(TokenFault::Refused)?;
        check_times(&token, now).map_err(TokenFault::Refused)?;
        let thumbprint = &token.confirmation.jkt;
        self.proofs.check(request, text, thumbprint, now)?;
        self.check_cutoffs(&token)?;
        Ok(Some(token))
    }

    /// Checks signature, form, issuer and audience.
    fn read(&self, text: &str, keys: &KeySet) -> Result<Token, String> {
        let message = verify(text, KIND, &[Algorithm::MlDsa65], |header| {
            let key = keys.find_for(PURPOSE, header.key_id.as_deref()?);
            key.cloned()
        })
        .map_err(|error| error.to_string())?;
        let checked = self.claims.check_document(&message.payload);
        checked.map_err(|fault| fault.to_string())?;
        let token: Token = read(&message.payload).map_err(|error| error.to_string())?;
        if token.issuer != self.issuer {
            return Err("it has another issuer".to_owned());
        }
        if token.audience != self.audience {
            return Err(format!("it is for {}", token.audience));
        }
        Ok(token)
    }

    /// Refuses a token when something it names was revoked after it was issued, or after the
    /// sign-in it goes back to.
    fn check_cutoffs(&self, token: &Token) -> Result<(), TokenFault> {
        for each in token.revocables() {
            let cutoff = self.cutoffs.revoked_before(each.kind, each.id);
            let cutoff = cutoff.map_err(TokenFault::Unverifiable)?;
            let since = i128::from(each.since) * NANOSECONDS;
            if cutoff.is_some_and(|cutoff| since < cutoff.time().unix_timestamp_nanos()) {
                let reason = format!("its {} was revoked", each.kind);
                return Err(TokenFault::Refused(reason));
            }
        }
        Ok(())
    }
}

/// Checks that a token is valid now and not longer than K02 may issue it.
fn check_times(token: &Token, now: i64) -> Result<(), String> {
    let longest = if token.step.is_some() {
        MAX_STEP_LIFE
    } else {
        MAX_LIFE
    };
    if now >= token.expires.saturating_add(SKEW) {
        return Err("it has expired".to_owned());
    }
    if token.issued_at > now + SKEW {
        return Err("it was issued in the future".to_owned());
    }
    if token.expires.saturating_sub(token.issued_at) > longest {
        return Err("it is valid for too long".to_owned());
    }
    Ok(())
}

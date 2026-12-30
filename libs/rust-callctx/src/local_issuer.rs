//! Access tokens and proofs made inside one process, so that tests can call as people and agents
//! do. The module exists only behind the feature `local-issuer`; a running installation gets its
//! tokens from K02.

use std::collections::HashMap;
use std::sync::{Mutex, PoisonError};

use aws_lc_rs::signature::{KeyPair, ML_DSA_65_SIGNING, PqdsaKeyPair};
use http::header::AUTHORIZATION;
use http::{HeaderMap, HeaderValue, Method};
use mycelvion_contract::Cause;
use mycelvion_jose_pq::{Algorithm, Draft, Header, KeySet, PublicKey};
use mycelvion_wire::{Id, Timestamp};
use serde_json::{Value, json};

use crate::proof::{self, PROOF, token_hash};
use crate::verifier::KIND;
use crate::{Cutoffs, Pending, TokenKeys};

/// An ML-DSA-65 key in memory. A caller binds its tokens to one, and the issuer signs with one.
pub struct LocalKey {
    pair: PqdsaKeyPair,
    public: PublicKey,
}

impl LocalKey {
    /// Creates a key. The name is that of K18, or empty for a caller's own key.
    ///
    /// # Errors
    ///
    /// Returns why there is no key.
    pub fn new(name: &str) -> Result<Self, Cause> {
        let pair = PqdsaKeyPair::generate(&ML_DSA_65_SIGNING)?;
        let name = Some(name).filter(|name| !name.is_empty());
        let public = PublicKey::new(Algorithm::MlDsa65, name, pair.public_key().as_ref())?;
        Ok(Self { pair, public })
    }

    /// Returns the public part.
    #[must_use]
    pub fn public(&self) -> &PublicKey {
        &self.public
    }

    /// Returns a signed compact message.
    ///
    /// # Errors
    ///
    /// Returns why it cannot be signed.
    pub fn sign(&self, header: &Header, payload: &Value) -> Result<String, Cause> {
        let draft = Draft::new(header, payload.to_string().as_bytes())?;
        let mut signature = vec![0; self.pair.algorithm().signature_len()];
        let length = self.pair.sign(draft.input(), &mut signature)?;
        signature.truncate(length);
        Ok(draft.finish(&signature))
    }

    /// Adds a token and a new proof for it to the headers of a request. The address is that of the
    /// operation, without a query.
    ///
    /// # Errors
    ///
    /// Returns why there is no proof.
    pub fn authorize(
        &self,
        method: &Method,
        address: &str,
        token: &str,
        headers: &mut HeaderMap,
    ) -> Result<(), Cause> {
        let header = Header {
            algorithm: Algorithm::MlDsa65,
            key_id: None,
            kind: Some(proof::KIND.to_owned()),
            key: Some(self.public.clone()),
        };
        let claims = json!({
            "jti": Id::generate(), "htm": method.as_str(), "htu": address,
            "iat": Timestamp::now().time().unix_timestamp(), "ath": token_hash(token)});
        let proof = HeaderValue::try_from(self.sign(&header, &claims)?)?;
        headers.insert(PROOF, proof);
        let token = HeaderValue::try_from(format!("Bearer {token}"))?;
        headers.insert(AUTHORIZATION, token);
        Ok(())
    }
}

/// Returns the claims of a person's token that K02 could issue now, bound to the key of a caller.
/// Tests change them as they need.
#[must_use]
pub fn claims(issuer: &str, audience: &str, subject: &str, caller: &LocalKey) -> Value {
    let now = Timestamp::now().time().unix_timestamp();
    json!({
        "iss": issuer, "sub": subject, "aud": audience, "scope": "knowledge:read",
        "area": "sales", "cnf": {"jkt": caller.public().thumbprint()}, "client_id": "s-k01",
        "auth_time": now - 60, "iat": now, "exp": now + 300, "jti": Id::generate()})
}

/// Returns the header of an access token.
#[must_use]
pub fn header(key: &PublicKey) -> Header {
    Header {
        algorithm: key.algorithm(),
        key_id: Some(key.key_id().to_owned()),
        kind: Some(KIND.to_owned()),
        key: None,
    }
}

/// Issues tokens with a key of its own and knows what the test has revoked.
pub struct LocalIssuer {
    key: LocalKey,
    revoked: Mutex<HashMap<(String, String), Timestamp>>,
}

impl LocalIssuer {
    /// Creates an issuer.
    ///
    /// # Errors
    ///
    /// Returns why there is no key.
    pub fn new() -> Result<Self, Cause> {
        Ok(Self {
            key: LocalKey::new("k02.access-token/main@1")?,
            revoked: Mutex::default(),
        })
    }

    /// Signs the claims of a token.
    ///
    /// # Errors
    ///
    /// Returns why they cannot be signed.
    pub fn issue(&self, claims: &Value) -> Result<String, Cause> {
        self.key.sign(&header(self.key.public()), claims)
    }

    /// Makes everything invalid that names this and was issued before a time.
    pub fn revoke(&self, kind: &str, id: &str, before: Timestamp) {
        let mut revoked = self.revoked.lock().unwrap_or_else(PoisonError::into_inner);
        revoked.insert((kind.to_owned(), id.to_owned()), before);
    }
}

impl TokenKeys for LocalIssuer {
    fn token_keys(&self) -> Pending<'_, Result<KeySet, Cause>> {
        let keys = KeySet::new([self.key.public().clone()]);
        Box::pin(async { Ok(keys?) })
    }
}

impl Cutoffs for LocalIssuer {
    fn revoked_before(&self, kind: &str, id: &str) -> Result<Option<Timestamp>, Cause> {
        let revoked = self.revoked.lock().unwrap_or_else(PoisonError::into_inner);
        Ok(revoked.get(&(kind.to_owned(), id.to_owned())).copied())
    }
}

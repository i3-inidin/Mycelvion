//! The dual signature of common.yaml (`SignatureSet`): one classical and one post-quantum signature
//! over the same payload, for everything verified longer than a year (guideline 7.3, K18 LLD 4.11).

use base64::Engine;
use base64::engine::general_purpose::URL_SAFE_NO_PAD;
use serde::{Deserialize, Serialize};

use crate::{Algorithm, Header, PublicKey, Refusal};

/// The longest JSON form that is read.
const MAX_SET: usize = 32 << 10;

/// A JWS in JSON general serialization with exactly two signatures. The payload may be left out;
/// then it travels elsewhere and the verifier supplies it.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct SignatureSet {
    #[serde(skip_serializing_if = "Option::is_none")]
    payload: Option<String>,
    signatures: Vec<Entry>,
}

/// One signature of a set with its protected header.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
struct Entry {
    protected: String,
    signature: String,
}

/// Names a key and its algorithm in a protected header.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct KeyName {
    /// The identifier, `<purpose>/<key>@<version>`.
    pub key_id: String,
    /// The algorithm of the key.
    pub algorithm: Algorithm,
}

/// A signature set that still needs its signatures. Each key signs its own input, because each
/// protected header names its own key.
#[derive(Debug, Clone)]
pub struct SetDraft {
    payload: String,
    classical: String,
    post_quantum: String,
}

impl SetDraft {
    /// Prepares a set over a payload.
    ///
    /// # Errors
    ///
    /// Returns [`Refusal::Unexpected`] when the keys are not one classical and one post-quantum.
    pub fn new(
        payload: &[u8],
        classical: &KeyName,
        post_quantum: &KeyName,
    ) -> Result<Self, Refusal> {
        if classical.algorithm.is_post_quantum() || !post_quantum.algorithm.is_post_quantum() {
            return Err(Refusal::Unexpected("not one classical and one other key"));
        }
        let header = |key: &KeyName| {
            Header {
                algorithm: key.algorithm,
                key_id: Some(key.key_id.clone()),
                kind: None,
                key: None,
            }
            .encode()
        };
        Ok(Self {
            payload: URL_SAFE_NO_PAD.encode(payload),
            classical: header(classical)?,
            post_quantum: header(post_quantum)?,
        })
    }

    /// Returns what the classical key signs.
    #[must_use]
    pub fn classical_input(&self) -> Vec<u8> {
        format!("{}.{}", self.classical, self.payload).into_bytes()
    }

    /// Returns what the post-quantum key signs.
    #[must_use]
    pub fn post_quantum_input(&self) -> Vec<u8> {
        format!("{}.{}", self.post_quantum, self.payload).into_bytes()
    }

    /// Adds the signatures. The set carries the payload.
    #[must_use]
    pub fn finish(self, classical: &[u8], post_quantum: &[u8]) -> SignatureSet {
        let entry = |protected: String, signature: &[u8]| Entry {
            protected,
            signature: URL_SAFE_NO_PAD.encode(signature),
        };
        SignatureSet {
            payload: Some(self.payload),
            signatures: vec![
                entry(self.classical, classical),
                entry(self.post_quantum, post_quantum),
            ],
        }
    }
}

impl SignatureSet {
    /// Reads the JSON form.
    ///
    /// # Errors
    ///
    /// Returns [`Refusal::Malformed`] for anything else.
    pub fn parse(text: &[u8]) -> Result<Self, Refusal> {
        if text.len() > MAX_SET {
            return Err(Refusal::Malformed("signature set is too long"));
        }
        mycelvion_wire::read(text).map_err(|_| Refusal::Malformed("signature set"))
    }

    /// Returns the set without its payload.
    #[must_use]
    pub fn detach(self) -> Self {
        Self {
            payload: None,
            ..self
        }
    }

    /// Checks that the set holds exactly one classical and one post-quantum signature over the
    /// payload, both by keys the lookup accepts, and returns the payload. For a detached set the
    /// caller supplies the payload; for an attached one it may name the payload it expects.
    ///
    /// # Errors
    ///
    /// Returns why the set is refused.
    pub fn verify(
        &self,
        payload: Option<&[u8]>,
        key_of: impl Fn(&Header) -> Option<PublicKey>,
    ) -> Result<Vec<u8>, Refusal> {
        let signed = self.signed_payload(payload)?;
        let [first, second] = &self.signatures[..] else {
            return Err(Refusal::Unexpected("not two signatures"));
        };
        let first = first.verify(&signed, &key_of)?;
        let second = second.verify(&signed, &key_of)?;
        if first.is_post_quantum() == second.is_post_quantum() {
            return Err(Refusal::Unexpected(
                "not one classical and one other signature",
            ));
        }
        URL_SAFE_NO_PAD
            .decode(signed)
            .map_err(|_| Refusal::Malformed("payload is not base64url"))
    }

    /// Returns the encoded payload the signatures cover.
    fn signed_payload(&self, supplied: Option<&[u8]>) -> Result<String, Refusal> {
        let supplied = supplied.map(|payload| URL_SAFE_NO_PAD.encode(payload));
        match (&self.payload, supplied) {
            (None, None) => Err(Refusal::Malformed("detached set without a payload")),
            (Some(own), Some(expected)) if *own != expected => {
                Err(Refusal::Unexpected("the set signs another payload"))
            }
            (Some(own), _) => Ok(own.clone()),
            (None, Some(expected)) => Ok(expected),
        }
    }
}

impl Entry {
    /// Checks one signature and returns its algorithm.
    fn verify(
        &self,
        payload: &str,
        key_of: impl Fn(&Header) -> Option<PublicKey>,
    ) -> Result<Algorithm, Refusal> {
        let header = Header::decode(&self.protected)?;
        let key = key_of(&header).ok_or(Refusal::Unexpected("unknown key"))?;
        if key.algorithm() != header.algorithm {
            return Err(Refusal::Unexpected(
                "key and header name different algorithms",
            ));
        }
        let signature = URL_SAFE_NO_PAD
            .decode(&self.signature)
            .map_err(|_| Refusal::Malformed("signature is not base64url"))?;
        key.verify(
            format!("{}.{payload}", self.protected).as_bytes(),
            &signature,
        )?;
        Ok(header.algorithm)
    }
}

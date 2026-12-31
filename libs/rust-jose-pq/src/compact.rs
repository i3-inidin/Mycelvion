//! Compact JWS (RFC 7515, 7.1) for access tokens and proofs of possession.

use base64::Engine;
use base64::engine::general_purpose::URL_SAFE_NO_PAD;
use serde::{Deserialize, Serialize};

use crate::{Algorithm, PublicKey, Refusal};

/// The longest compact JWS; a header field carries at most 16 KB (interface catalogue 3).
const MAX_TOKEN: usize = 16 << 10;

/// The protected header of a JWS.
#[derive(Debug, Clone, Serialize)]
pub struct Header {
    /// The algorithm of the signature.
    #[serde(rename = "alg")]
    pub algorithm: Algorithm,
    /// The identifier of the key.
    #[serde(rename = "kid", skip_serializing_if = "Option::is_none")]
    pub key_id: Option<String>,
    /// The type of the message, e.g. `at+jwt`.
    #[serde(rename = "typ", skip_serializing_if = "Option::is_none")]
    pub kind: Option<String>,
    /// The key itself, only for proofs of possession (RFC 9449).
    #[serde(rename = "jwk", skip_serializing_if = "Option::is_none")]
    pub key: Option<PublicKey>,
}

/// What is read of a header before anything is trusted.
#[derive(Deserialize)]
struct RawHeader {
    alg: String,
    kid: Option<String>,
    typ: Option<String>,
    jwk: Option<PublicKey>,
    crit: Option<serde_json::Value>,
}

impl Header {
    /// Reads a protected header. Critical extensions are refused, because the crate knows none
    /// (RFC 7515, 4.1.11).
    pub(crate) fn decode(part: &str) -> Result<Self, Refusal> {
        let text = URL_SAFE_NO_PAD
            .decode(part)
            .map_err(|_| Refusal::Malformed("header is not base64url"))?;
        let raw: RawHeader =
            mycelvion_wire::read(&text).map_err(|_| Refusal::Malformed("header"))?;
        if raw.crit.is_some() {
            return Err(Refusal::Unexpected("critical extension"));
        }
        let algorithm =
            Algorithm::parse(&raw.alg).ok_or(Refusal::Unexpected("unknown algorithm"))?;
        Ok(Self {
            algorithm,
            key_id: raw.kid,
            kind: raw.typ,
            key: raw.jwk,
        })
    }

    /// Returns the refusal of a message whose key the verifier does not accept.
    pub(crate) fn unknown_key(&self) -> Refusal {
        Refusal::UnknownKey(self.key_id.clone().unwrap_or_default())
    }

    /// Writes the header in the form that is signed.
    pub(crate) fn encode(&self) -> Result<String, Refusal> {
        let text = serde_json::to_vec(self).map_err(|_| Refusal::Malformed("header"))?;
        Ok(URL_SAFE_NO_PAD.encode(text))
    }
}

/// A verified compact JWS.
#[derive(Debug, Clone)]
pub struct Message {
    /// The header, which the signature covers.
    pub header: Header,
    /// The content.
    pub payload: Vec<u8>,
    /// The key that signed.
    pub key: PublicKey,
}

/// Checks a compact JWS and returns its content. Nothing of the message is used before the
/// signature is verified, except the header, which selects one of the keys the verifier accepts.
///
/// `key_of` must not accept a key only because the header carries it.
///
/// # Errors
///
/// Returns why the message is refused.
pub fn verify(
    token: &str,
    kind: &str,
    algorithms: &[Algorithm],
    key_of: impl FnOnce(&Header) -> Option<PublicKey>,
) -> Result<Message, Refusal> {
    if token.len() > MAX_TOKEN {
        return Err(Refusal::Malformed("too long"));
    }
    let parts: Vec<&str> = token.split('.').collect();
    let [protected, payload, signature] = parts[..] else {
        return Err(Refusal::Malformed("not three parts"));
    };
    let header = Header::decode(protected)?;
    if header.kind.as_deref() != Some(kind) {
        return Err(Refusal::Unexpected("another type"));
    }
    if !algorithms.contains(&header.algorithm) {
        return Err(Refusal::Unexpected("algorithm not allowed"));
    }
    let key = key_of(&header).ok_or_else(|| header.unknown_key())?;
    if key.algorithm() != header.algorithm {
        return Err(Refusal::Unexpected(
            "key and header name different algorithms",
        ));
    }
    let decode = |part: &str| {
        URL_SAFE_NO_PAD
            .decode(part)
            .map_err(|_| Refusal::Malformed("not base64url"))
    };
    let (content, signature) = (decode(payload)?, decode(signature)?);
    let signed = &token[..protected.len() + 1 + payload.len()];
    key.verify(signed.as_bytes(), &signature)?;
    Ok(Message {
        header,
        payload: content,
        key,
    })
}

/// A compact JWS that still needs its signature.
#[derive(Debug, Clone)]
pub struct Draft {
    input: String,
}

impl Draft {
    /// Prepares a message.
    ///
    /// # Errors
    ///
    /// Returns [`Refusal::Malformed`] when the header cannot be written.
    pub fn new(header: &Header, payload: &[u8]) -> Result<Self, Refusal> {
        let payload = URL_SAFE_NO_PAD.encode(payload);
        Ok(Self {
            input: format!("{}.{payload}", header.encode()?),
        })
    }

    /// Returns what has to be signed.
    #[must_use]
    pub fn input(&self) -> &[u8] {
        self.input.as_bytes()
    }

    /// Adds the signature.
    #[must_use]
    pub fn finish(self, signature: &[u8]) -> String {
        format!("{}.{}", self.input, URL_SAFE_NO_PAD.encode(signature))
    }
}

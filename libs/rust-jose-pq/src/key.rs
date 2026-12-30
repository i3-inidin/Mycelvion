//! Public keys as JSON Web Keys (RFC 7517; RFC 9964 for ML-DSA).

use aws_lc_rs::digest::{SHA256, digest};
use aws_lc_rs::signature::ParsedPublicKey;
use base64::Engine;
use base64::engine::general_purpose::URL_SAFE_NO_PAD;
use serde::de::IgnoredAny;
use serde::{Deserialize, Deserializer, Serialize};

use crate::{Algorithm, Refusal};

/// The state of a key version that the key service no longer signs with.
const VERIFY_ONLY: &str = "verify_only";

/// The first octet of an uncompressed point on an elliptic curve.
const UNCOMPRESSED: u8 = 4;

/// A verification key with its identifier and its one algorithm.
#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(try_from = "Jwk", into = "Jwk")]
pub struct PublicKey {
    key_id: String,
    algorithm: Algorithm,
    active: bool,
    key: ParsedPublicKey,
}

impl PublicKey {
    /// Takes a raw key: for ML-DSA and Ed25519 the key itself, for elliptic curves the uncompressed
    /// point. Without an identifier the key gets its thumbprint.
    ///
    /// # Errors
    ///
    /// Returns [`Refusal::Key`] when the bytes are no key of the algorithm.
    pub fn new(algorithm: Algorithm, key_id: Option<&str>, raw: &[u8]) -> Result<Self, Refusal> {
        // `aws-lc-rs` would also take a key in DER form; a JWK never carries one.
        if raw.len() != algorithm.key_bytes() {
            return Err(Refusal::Key("another length than its algorithm has"));
        }
        let key = ParsedPublicKey::new(algorithm.verification(), raw)
            .map_err(|_| Refusal::Key("not a key of its algorithm"))?;
        let mut result = Self {
            key_id: String::new(),
            algorithm,
            active: true,
            key,
        };
        result.key_id = key_id.map_or_else(|| result.thumbprint(), str::to_owned);
        Ok(result)
    }

    /// Marks a version that the key service no longer signs with.
    #[must_use]
    pub fn verify_only(mut self) -> Self {
        self.active = false;
        self
    }

    /// Returns the identifier, for keys of the key service `<purpose>/<key>@<version>`.
    #[must_use]
    pub fn key_id(&self) -> &str {
        &self.key_id
    }

    /// Returns the algorithm.
    #[must_use]
    pub fn algorithm(&self) -> Algorithm {
        self.algorithm
    }

    /// Reports whether the key service signs with this version.
    #[must_use]
    pub fn is_active(&self) -> bool {
        self.active
    }

    /// Returns the raw key as [`PublicKey::new`] takes it.
    #[must_use]
    pub fn raw(&self) -> &[u8] {
        self.key.as_ref()
    }

    /// Checks a signature over a message.
    ///
    /// # Errors
    ///
    /// Returns [`Refusal::Signature`] when it does not fit.
    pub fn verify(&self, message: &[u8], signature: &[u8]) -> Result<(), Refusal> {
        self.key
            .verify_sig(message, signature)
            .map_err(|_| Refusal::Signature)
    }

    /// Returns the SHA-256 thumbprint (RFC 7638; RFC 9964, 6) in base64url, the form of the token
    /// claim `cnf.jkt`.
    #[must_use]
    pub fn thumbprint(&self) -> String {
        let form = Jwk::from(self.clone());
        let part = |value: &Option<String>| value.clone().unwrap_or_default();
        let (curve, x, y) = (part(&form.crv), part(&form.x), part(&form.y));
        // The required members in the order of their names; no value needs an escape.
        let members = match self.algorithm {
            Algorithm::MlDsa65 | Algorithm::MlDsa87 => format!(
                r#"{{"alg":"{}","kty":"AKP","pub":"{}"}}"#,
                self.algorithm.name(),
                part(&form.public)
            ),
            Algorithm::EdDsa => format!(r#"{{"crv":"{curve}","kty":"OKP","x":"{x}"}}"#),
            Algorithm::Es256 | Algorithm::Es384 => {
                format!(r#"{{"crv":"{curve}","kty":"EC","x":"{x}","y":"{y}"}}"#)
            }
        };
        URL_SAFE_NO_PAD.encode(digest(&SHA256, members.as_bytes()))
    }
}

/// The JSON form. Private members are read only to refuse them.
#[derive(Default, Serialize, Deserialize)]
struct Jwk {
    kty: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    kid: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    alg: Option<Algorithm>,
    #[serde(rename = "use", skip_serializing_if = "Option::is_none")]
    usage: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    crv: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    x: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    y: Option<String>,
    #[serde(rename = "pub", skip_serializing_if = "Option::is_none")]
    public: Option<String>,
    #[serde(rename = "x-mycelvion-state", skip_serializing_if = "Option::is_none")]
    state: Option<String>,
    #[serde(
        rename = "d",
        default,
        skip_serializing,
        deserialize_with = "is_present"
    )]
    has_scalar: bool,
    #[serde(
        rename = "priv",
        default,
        skip_serializing,
        deserialize_with = "is_present"
    )]
    has_seed: bool,
}

/// Notes that a member exists, whatever its value is.
fn is_present<'de, D: Deserializer<'de>>(deserializer: D) -> Result<bool, D::Error> {
    IgnoredAny::deserialize(deserializer).map(|_| true)
}

impl Jwk {
    /// Returns the algorithm that key type and curve allow, if the key names no other one.
    fn algorithm(&self) -> Result<Algorithm, Refusal> {
        let fitting = match (self.kty.as_str(), self.crv.as_deref()) {
            ("AKP", None) => self.alg.filter(|named| named.is_post_quantum()),
            ("OKP", Some("Ed25519")) => Some(Algorithm::EdDsa),
            ("EC", Some("P-256")) => Some(Algorithm::Es256),
            ("EC", Some("P-384")) => Some(Algorithm::Es384),
            _ => None,
        };
        fitting
            .filter(|fitting| self.alg.is_none_or(|named| named == *fitting))
            .ok_or(Refusal::Key("type, curve and algorithm do not fit"))
    }

    /// Returns the raw key.
    fn raw(&self, algorithm: Algorithm) -> Result<Vec<u8>, Refusal> {
        match algorithm {
            Algorithm::MlDsa65 | Algorithm::MlDsa87 => decode(self.public.as_deref()),
            Algorithm::EdDsa => decode(self.x.as_deref()),
            Algorithm::Es256 | Algorithm::Es384 => {
                let (x, y) = (decode(self.x.as_deref())?, decode(self.y.as_deref())?);
                if x.len() != y.len() {
                    return Err(Refusal::Key("coordinates of different length"));
                }
                Ok([[UNCOMPRESSED].as_slice(), &x, &y].concat())
            }
        }
    }
}

/// Reads one member. The engine refuses padding and non-zero trailing bits, so every value has one
/// form.
fn decode(member: Option<&str>) -> Result<Vec<u8>, Refusal> {
    let text = member.ok_or(Refusal::Key("a part of the key is missing"))?;
    URL_SAFE_NO_PAD
        .decode(text)
        .map_err(|_| Refusal::Key("not base64url"))
}

impl From<PublicKey> for Jwk {
    fn from(key: PublicKey) -> Self {
        let raw = key.raw();
        let encode = |part: &[u8]| Some(URL_SAFE_NO_PAD.encode(part));
        let form = Self {
            kid: Some(key.key_id.clone()),
            alg: Some(key.algorithm),
            usage: Some("sig".to_owned()),
            state: Some(if key.active { "active" } else { VERIFY_ONLY }.to_owned()),
            ..Self::default()
        };
        let curve = match key.algorithm {
            Algorithm::MlDsa65 | Algorithm::MlDsa87 => {
                return Self {
                    kty: "AKP".to_owned(),
                    public: encode(raw),
                    ..form
                };
            }
            Algorithm::EdDsa => {
                return Self {
                    kty: "OKP".to_owned(),
                    crv: Some("Ed25519".to_owned()),
                    x: encode(raw),
                    ..form
                };
            }
            Algorithm::Es256 => "P-256",
            Algorithm::Es384 => "P-384",
        };
        // The point is 0x04 || x || y, each coordinate as wide as the curve.
        let (x, y) = raw[1..].split_at(raw.len() / 2);
        Self {
            kty: "EC".to_owned(),
            crv: Some(curve.to_owned()),
            x: encode(x),
            y: encode(y),
            ..form
        }
    }
}

impl TryFrom<Jwk> for PublicKey {
    type Error = Refusal;

    fn try_from(form: Jwk) -> Result<Self, Refusal> {
        if form.has_scalar || form.has_seed {
            return Err(Refusal::Key("private key where a public one belongs"));
        }
        if form.usage.as_deref().is_some_and(|usage| usage != "sig") {
            return Err(Refusal::Key("key for another use"));
        }
        let algorithm = form.algorithm()?;
        let key = Self::new(algorithm, form.kid.as_deref(), &form.raw(algorithm)?)?;
        if form.state.as_deref() == Some(VERIFY_ONLY) {
            return Ok(key.verify_only());
        }
        Ok(key)
    }
}

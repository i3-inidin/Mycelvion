//! `OpenBao` as key store, with its Transit engine (K18 LLD 4.4). Every version of a key is a key
//! of its own there, so that one version can be destroyed alone.

mod connection;

use std::collections::BTreeMap;
use std::path::PathBuf;

use base64::prelude::{BASE64_STANDARD, BASE64_URL_SAFE_NO_PAD, Engine as _};
use http::{Method, StatusCode};
use mycelvion_callctx::Pending;
use mycelvion_contract::Cause;
use mycelvion_identity::Transport;
use mycelvion_jose_pq::Algorithm;
use mycelvion_wire::KeyRef;
use serde::Deserialize;
use serde_json::{Value, json};
use zeroize::Zeroizing;

use self::connection::{Connection, Fault};
use crate::domain::Refusal;
use crate::domain::keys::{KeyVersion, Kind};
use crate::domain::store::{Created, DOES_NOT_OPEN, Input, KeyStore};

/// The name in the certificate of the key store.
pub const WORKLOAD: &str = "k18-store";

/// The version of every Transit key that K18 uses. Whoever rotates one there changes nothing here.
const VERSION: u32 = 1;

/// What Transit puts before signatures and wrapped data keys of this version.
const PREFIX: &str = "vault:v1:";

/// The public half of a P-256 key in DER, as far as it is the same for all. The point follows.
const P256: [u8; 26] = [
    0x30, 0x59, 0x30, 0x13, 0x06, 0x07, 0x2a, 0x86, 0x48, 0xce, 0x3d, 0x02, 0x01, 0x06, 0x08, 0x2a,
    0x86, 0x48, 0xce, 0x3d, 0x03, 0x01, 0x07, 0x03, 0x42, 0x00,
];

/// Where the keys are.
pub struct Place {
    /// The address of `OpenBao`.
    pub address: String,
    /// The path of the Transit engine.
    pub mount: String,
    /// The file with the token of the unit.
    pub token: PathBuf,
}

/// Keeps keys in the Transit engine of an `OpenBao`.
pub struct OpenBao {
    mount: String,
    connection: Connection,
}

/// A key as Transit describes it.
#[derive(Deserialize)]
struct Described {
    #[serde(rename = "type")]
    kind: String,
    exportable: bool,
    allow_plaintext_backup: bool,
    keys: BTreeMap<String, Value>,
}

#[derive(Deserialize)]
struct Signature {
    signature: String,
}

#[derive(Deserialize)]
struct Sealed {
    ciphertext: String,
}

#[derive(Deserialize)]
struct Opened {
    plaintext: String,
}

impl OpenBao {
    /// Prepares the way to `OpenBao`. The transport checks that the certificate of the other side
    /// carries [`WORKLOAD`].
    #[must_use]
    pub fn new(place: Place, transport: Transport) -> Self {
        Self {
            mount: place.mount,
            connection: Connection::new(place.address, place.token, transport),
        }
    }

    /// Returns the path of something that Transit does with a key.
    fn path(&self, operation: &str, id: &str) -> String {
        format!("{}/{operation}/{id}", self.mount)
    }

    async fn created(&self, version: &KeyRef, kind: Kind) -> Result<Created, Cause> {
        let wanted = transit_type(kind);
        let wanted = wanted.ok_or_else(|| format!("no keys for {}", kind.algorithm()))?;
        let id = name(version);
        let order = json!({"type": wanted, "exportable": false});
        let path = self.path("keys", &id);
        let key = self.connection.ask(Method::POST, &path, Some(&order));
        let key: Described = key.await?;
        // Transit returns a key that is there already as it is, whoever has created it.
        if key.kind != wanted || key.exportable || key.allow_plaintext_backup {
            return Err(format!("{id} is there and is not the key that K18 needs").into());
        }
        let public_key = match kind {
            Kind::Signing(algorithm) => Some(public_key(algorithm, &key)?),
            Kind::Wrapping => None,
        };
        Ok(Created { id, public_key })
    }

    async fn exists(&self, id: &str) -> Result<bool, Fault> {
        let path = self.path("keys", id);
        match self.connection.send(Method::GET, &path, None).await {
            Ok(_) => Ok(true),
            Err(Fault::Missing) => Ok(false),
            Err(fault) => Err(fault),
        }
    }

    async fn signature(&self, key: &KeyVersion, input: &Input) -> Result<Vec<u8>, Cause> {
        if !matches!(key.kind, Kind::Signing(algorithm) if input.is_for(algorithm)) {
            return Err(format!("{} does not sign this", key.reference).into());
        }
        // What Transit gets is hashed already. Only Ed25519 hashes by itself.
        let (content, hash) = match input {
            Input::Hash(hash) => (BASE64_STANDARD.encode(hash.octets()), "sha2-256"),
            Input::Mu(mu) => (BASE64_STANDARD.encode(mu), "mldsa-mu"),
            Input::Statement(statement) => (BASE64_STANDARD.encode(statement), ""),
        };
        let order = json!({
            "input": content,
            "key_version": VERSION,
            "prehashed": !hash.is_empty(),
            "hash_algorithm": hash,
            "marshaling_algorithm": "jws",
        });
        let path = self.path("sign", &key.store_id);
        let signed = self.connection.ask(Method::POST, &path, Some(&order));
        let signed: Signature = signed.await?;
        let text = without_prefix(&signed.signature)?;
        Ok(BASE64_URL_SAFE_NO_PAD.decode(text)?)
    }

    async fn sealed(&self, id: &str, data_key: &[u8], context: &[u8]) -> Result<Vec<u8>, Cause> {
        let order = json!({
            "plaintext": BASE64_STANDARD.encode(data_key),
            "associated_data": BASE64_STANDARD.encode(context),
            "key_version": VERSION,
        });
        let path = self.path("encrypt", id);
        let sealed = self.connection.ask(Method::POST, &path, Some(&order));
        let sealed: Sealed = sealed.await?;
        let text = without_prefix(&sealed.ciphertext)?;
        Ok(BASE64_STANDARD.decode(text)?)
    }

    /// Opens a wrapped data key, or returns nothing when it does not open.
    async fn opened(
        &self,
        id: &str,
        wrapped: &[u8],
        context: &[u8],
    ) -> Result<Option<Zeroizing<Vec<u8>>>, Cause> {
        let order = json!({
            "ciphertext": format!("{PREFIX}{}", BASE64_STANDARD.encode(wrapped)),
            "associated_data": BASE64_STANDARD.encode(context),
        });
        let path = self.path("decrypt", id);
        let opened = self.connection.ask(Method::POST, &path, Some(&order));
        let fault = match opened.await {
            Ok(Opened { plaintext }) => {
                let text = Zeroizing::new(plaintext);
                return Ok(Some(BASE64_STANDARD.decode(text.as_bytes())?.into()));
            }
            Err(fault) => fault,
        };
        // Transit says the same when there is no such key, which is no mistake of the caller.
        if fault.is(StatusCode::BAD_REQUEST) && self.exists(id).await? {
            Ok(None)
        } else {
            Err(fault.into())
        }
    }

    async fn remove(&self, id: &str) -> Result<(), Fault> {
        if !self.exists(id).await? {
            return Ok(());
        }
        let path = self.path("keys", id);
        let settings = format!("{path}/config");
        let order = json!({"deletion_allowed": true});
        let allowed = self.connection.send(Method::POST, &settings, Some(&order));
        allowed.await?;
        self.connection.send(Method::DELETE, &path, None).await?;
        Ok(())
    }
}

/// Returns the name of a version in Transit, which allows neither `/` nor `@` there. No two
/// versions get the same one, because a purpose has no `_` and a version only digits.
fn name(version: &KeyRef) -> String {
    version.as_str().replace(['/', '@'], "_")
}

/// Returns what Transit calls the keys of a kind.
const fn transit_type(kind: Kind) -> Option<&'static str> {
    match kind {
        Kind::Signing(Algorithm::Es256) => Some("ecdsa-p256"),
        Kind::Signing(Algorithm::EdDsa) => Some("ed25519"),
        Kind::Signing(Algorithm::MlDsa65) => Some("mldsa-65"),
        Kind::Wrapping => Some("aes256-gcm96"),
        Kind::Signing(_) => None,
    }
}

/// Reads the public half of a key: PEM for P-256, otherwise the key itself.
fn public_key(algorithm: Algorithm, key: &Described) -> Result<Vec<u8>, Cause> {
    let version = key.keys.get(&VERSION.to_string());
    let text = version.and_then(|version| version["public_key"].as_str());
    let text = text.ok_or("a key without a public half")?;
    if algorithm != Algorithm::Es256 {
        return Ok(BASE64_STANDARD.decode(text)?);
    }
    let lines = text.lines().filter(|line| !line.starts_with("-----"));
    let der = BASE64_STANDARD.decode(lines.collect::<String>())?;
    let point = der.strip_prefix(&P256);
    let point = point.ok_or("the public half is not one of P-256")?;
    Ok(point.to_vec())
}

fn without_prefix(text: &str) -> Result<&str, Cause> {
    let rest = text.strip_prefix(PREFIX);
    rest.ok_or_else(|| "the answer is not of the first version of the key".into())
}

/// The refusal when there is no result.
fn failed(fault: impl Into<Cause>) -> Refusal {
    Refusal::Store(fault.into())
}

impl KeyStore for OpenBao {
    fn name(&self) -> &'static str {
        "openbao"
    }

    fn check(&self) -> Pending<'_, Result<(), Refusal>> {
        Box::pin(async { self.connection.check().await.map_err(failed) })
    }

    fn has<'a>(&'a self, version: &'a KeyRef) -> Pending<'a, Result<bool, Refusal>> {
        Box::pin(async move { self.exists(&name(version)).await.map_err(failed) })
    }

    fn create<'a>(
        &'a self,
        version: &'a KeyRef,
        kind: Kind,
    ) -> Pending<'a, Result<Created, Refusal>> {
        Box::pin(async move { self.created(version, kind).await.map_err(failed) })
    }

    fn sign<'a>(
        &'a self,
        key: &'a KeyVersion,
        input: &'a Input,
    ) -> Pending<'a, Result<Vec<u8>, Refusal>> {
        Box::pin(async move { self.signature(key, input).await.map_err(failed) })
    }

    fn wrap<'a>(
        &'a self,
        key: &'a KeyVersion,
        data_key: &'a [u8],
        context: &'a [u8],
    ) -> Pending<'a, Result<Vec<u8>, Refusal>> {
        Box::pin(async move {
            let sealed = self.sealed(&key.store_id, data_key, context).await;
            sealed.map_err(failed)
        })
    }

    fn open<'a>(
        &'a self,
        key: &'a KeyVersion,
        wrapped: &'a [u8],
        context: &'a [u8],
    ) -> Pending<'a, Result<Zeroizing<Vec<u8>>, Refusal>> {
        Box::pin(async move {
            let opened = self.opened(&key.store_id, wrapped, context).await;
            opened.map_err(failed)?.ok_or(DOES_NOT_OPEN)
        })
    }

    fn destroy<'a>(&'a self, key: &'a KeyVersion) -> Pending<'a, Result<(), Refusal>> {
        Box::pin(async move { self.remove(&key.store_id).await.map_err(failed) })
    }
}

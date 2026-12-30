//! A key store for development and tests (K18 LLD 4.4). The keys are in memory, and in a file of
//! the unit's state directory so that a restart finds them. Whoever reads that file has them, so
//! only the profile `development` works with this store.

use std::collections::BTreeMap;
use std::fs::{self, OpenOptions};
use std::io::{ErrorKind, Write as _};
#[cfg(unix)]
use std::os::unix::fs::OpenOptionsExt as _;
use std::path::PathBuf;
use std::sync::{Mutex, MutexGuard, PoisonError};

use aws_lc_rs::aead::{AES_256_GCM, Aad, NONCE_LEN, Nonce, RandomizedNonceKey};
use aws_lc_rs::digest::{Digest, SHA256};
use aws_lc_rs::rand;
use aws_lc_rs::signature::{
    ECDSA_P256_SHA256_FIXED_SIGNING, EcdsaKeyPair, Ed25519KeyPair, KeyPair, ML_DSA_65_SIGNING,
    PqdsaKeyPair,
};
use base64::prelude::{BASE64_STANDARD, Engine as _};
use mycelvion_callctx::Pending;
use mycelvion_contract::Cause;
use mycelvion_jose_pq::Algorithm;
use mycelvion_wire::{KeyRef, canonical, read};
use zeroize::Zeroizing;

use crate::domain::Refusal;
use crate::domain::keys::{KeyVersion, Kind};
use crate::domain::store::{Created, Input, KeyStore};

/// The length of a wrapping key.
const WRAPPING_KEY: usize = 32;

/// The keys by their reference: signing keys in PKCS#8, wrapping keys as they are, in Base64.
type Keys = BTreeMap<String, Zeroizing<String>>;

/// Keeps keys in memory and in a file.
pub struct TestStore {
    file: PathBuf,
    keys: Mutex<Keys>,
}

impl TestStore {
    /// Opens the store with the keys of the file, or an empty one when there is no file.
    ///
    /// # Errors
    ///
    /// Returns why the file cannot be read.
    pub fn open(file: PathBuf) -> Result<Self, Cause> {
        let text = match fs::read(&file) {
            Ok(text) => Zeroizing::new(text),
            Err(error) if error.kind() == ErrorKind::NotFound => Zeroizing::new(b"{}".to_vec()),
            Err(error) => return Err(error.into()),
        };
        let keys: BTreeMap<String, String> = read(&text)?;
        let keys = keys.into_iter();
        let keys = keys.map(|(name, key)| (name, Zeroizing::new(key)));
        Ok(Self {
            file,
            keys: Mutex::new(keys.collect()),
        })
    }

    fn keys(&self) -> MutexGuard<'_, Keys> {
        self.keys.lock().unwrap_or_else(PoisonError::into_inner)
    }

    /// Returns the material of a key.
    fn material(&self, id: &str) -> Result<Zeroizing<Vec<u8>>, Cause> {
        let keys = self.keys();
        let text = keys.get(id).ok_or_else(|| format!("there is no {id}"))?;
        Ok(Zeroizing::new(BASE64_STANDARD.decode(text.as_bytes())?))
    }

    /// Adds a key when it is not there yet, and returns its public half. It counts only when it is
    /// in the file.
    fn add(&self, id: &str, kind: Kind) -> Result<Option<Vec<u8>>, Cause> {
        let mut keys = self.keys();
        if let Some(text) = keys.get(id) {
            let material = Zeroizing::new(BASE64_STANDARD.decode(text.as_bytes())?);
            return public_key(kind, &material);
        }
        let material = material(kind)?;
        let text = Zeroizing::new(BASE64_STANDARD.encode(&material));
        keys.insert(id.to_owned(), text);
        let kept = self.keep(&keys);
        if kept.is_err() {
            keys.remove(id);
        }
        kept?;
        public_key(kind, &material)
    }

    /// Removes a key, if it is there. It is gone only when it is no longer in the file.
    fn remove(&self, id: &str) -> Result<(), Cause> {
        let mut keys = self.keys();
        let Some(text) = keys.remove(id) else {
            return Ok(());
        };
        let kept = self.keep(&keys);
        if kept.is_err() {
            keys.insert(id.to_owned(), text);
        }
        kept
    }

    /// Replaces the file as a whole, so that a crash leaves either the old or the new one.
    fn keep(&self, keys: &Keys) -> Result<(), Cause> {
        let texts: BTreeMap<&str, &str> = keys
            .iter()
            .map(|(name, key)| (name.as_str(), key.as_str()))
            .collect();
        let text = Zeroizing::new(canonical(&texts)?);
        let draft = self.file.with_extension("draft");
        let mut options = OpenOptions::new();
        options.write(true).create(true).truncate(true);
        #[cfg(unix)]
        options.mode(0o600);
        options.open(&draft)?.write_all(&text)?;
        fs::rename(&draft, &self.file)?;
        Ok(())
    }

    fn signature(&self, key: &KeyVersion, input: &Input) -> Result<Vec<u8>, Cause> {
        let material = self.material(&key.store_id)?;
        match (key.kind, input) {
            (Kind::Signing(Algorithm::Es256), Input::Hash(hash)) => {
                let pair = EcdsaKeyPair::from_pkcs8(&ECDSA_P256_SHA256_FIXED_SIGNING, &material)?;
                let hash = Digest::import_less_safe(&hash.octets(), &SHA256)?;
                Ok(pair.sign_digest(&hash)?.as_ref().to_vec())
            }
            (Kind::Signing(Algorithm::EdDsa), Input::Statement(statement)) => {
                let pair = Ed25519KeyPair::from_pkcs8(&material)?;
                Ok(pair.try_sign(statement)?.as_ref().to_vec())
            }
            (Kind::Signing(Algorithm::MlDsa65), Input::Mu(mu)) => {
                let pair = PqdsaKeyPair::from_pkcs8(&ML_DSA_65_SIGNING, &material)?;
                let seed = pair.seed()?;
                let seed: &[u8] = seed.as_ref();
                Ok(mycelvion_mldsa_mu::sign(seed.try_into()?, mu)?)
            }
            _ => Err(format!("{} does not sign this", key.reference).into()),
        }
    }

    fn sealed(&self, id: &str, data_key: &[u8], context: &[u8]) -> Result<Vec<u8>, Cause> {
        let key = RandomizedNonceKey::new(&AES_256_GCM, &self.material(id)?)?;
        let mut sealed = data_key.to_vec();
        let nonce = key.seal_in_place_append_tag(Aad::from(context), &mut sealed)?;
        let nonce: &[u8; NONCE_LEN] = nonce.as_ref();
        Ok([nonce.as_slice(), &sealed].concat())
    }

    /// Opens a wrapped data key, or returns nothing when it does not open.
    fn opened(
        &self,
        id: &str,
        wrapped: &[u8],
        context: &[u8],
    ) -> Result<Option<Zeroizing<Vec<u8>>>, Cause> {
        let key = RandomizedNonceKey::new(&AES_256_GCM, &self.material(id)?)?;
        let Some((nonce, sealed)) = wrapped.split_at_checked(NONCE_LEN) else {
            return Ok(None);
        };
        let nonce = Nonce::try_assume_unique_for_key(nonce)?;
        let mut data_key = Zeroizing::new(sealed.to_vec());
        let opened = key.open_in_place(nonce, Aad::from(context), &mut data_key);
        let Ok(length) = opened.map(|opened| opened.len()) else {
            return Ok(None);
        };
        data_key.truncate(length);
        Ok(Some(data_key))
    }
}

/// Creates the material of a key.
fn material(kind: Kind) -> Result<Zeroizing<Vec<u8>>, Cause> {
    let material = match kind {
        Kind::Signing(Algorithm::Es256) => {
            let pair = EcdsaKeyPair::generate(&ECDSA_P256_SHA256_FIXED_SIGNING)?;
            pair.to_pkcs8v1()?.as_ref().to_vec()
        }
        Kind::Signing(Algorithm::EdDsa) => {
            let pair = Ed25519KeyPair::generate()?;
            pair.to_pkcs8v1()?.as_ref().to_vec()
        }
        Kind::Signing(Algorithm::MlDsa65) => {
            let pair = PqdsaKeyPair::generate(&ML_DSA_65_SIGNING)?;
            pair.to_pkcs8v1()?.as_ref().to_vec()
        }
        Kind::Wrapping => {
            let mut key = vec![0; WRAPPING_KEY];
            rand::fill(&mut key)?;
            key
        }
        Kind::Signing(other) => return Err(format!("no keys for {}", other.name()).into()),
    };
    Ok(Zeroizing::new(material))
}

/// Returns the public half of a signing key.
fn public_key(kind: Kind, material: &[u8]) -> Result<Option<Vec<u8>>, Cause> {
    let public_key = match kind {
        Kind::Signing(Algorithm::Es256) => {
            let pair = EcdsaKeyPair::from_pkcs8(&ECDSA_P256_SHA256_FIXED_SIGNING, material)?;
            pair.public_key().as_ref().to_vec()
        }
        Kind::Signing(Algorithm::EdDsa) => {
            let pair = Ed25519KeyPair::from_pkcs8(material)?;
            pair.public_key().as_ref().to_vec()
        }
        Kind::Signing(Algorithm::MlDsa65) => {
            let pair = PqdsaKeyPair::from_pkcs8(&ML_DSA_65_SIGNING, material)?;
            pair.public_key().as_ref().to_vec()
        }
        Kind::Signing(_) | Kind::Wrapping => return Ok(None),
    };
    Ok(Some(public_key))
}

impl KeyStore for TestStore {
    fn name(&self) -> &'static str {
        "test"
    }

    fn check(&self) -> Pending<'_, Result<(), Refusal>> {
        Box::pin(async { Ok(()) })
    }

    fn create<'a>(
        &'a self,
        version: &'a KeyRef,
        kind: Kind,
    ) -> Pending<'a, Result<Created, Refusal>> {
        Box::pin(async move {
            let id = version.as_str();
            let public_key = self.add(id, kind).map_err(Refusal::Store)?;
            Ok(Created {
                id: id.to_owned(),
                public_key,
            })
        })
    }

    fn sign<'a>(
        &'a self,
        key: &'a KeyVersion,
        input: &'a Input,
    ) -> Pending<'a, Result<Vec<u8>, Refusal>> {
        Box::pin(async move { self.signature(key, input).map_err(Refusal::Store) })
    }

    fn wrap<'a>(
        &'a self,
        key: &'a KeyVersion,
        data_key: &'a [u8],
        context: &'a [u8],
    ) -> Pending<'a, Result<Vec<u8>, Refusal>> {
        Box::pin(async move {
            let sealed = self.sealed(&key.store_id, data_key, context);
            sealed.map_err(Refusal::Store)
        })
    }

    fn open<'a>(
        &'a self,
        key: &'a KeyVersion,
        wrapped: &'a [u8],
        context: &'a [u8],
    ) -> Pending<'a, Result<Zeroizing<Vec<u8>>, Refusal>> {
        Box::pin(async move {
            let opened = self.opened(&key.store_id, wrapped, context);
            opened.map_err(Refusal::Store)?.ok_or(DOES_NOT_OPEN)
        })
    }

    fn destroy<'a>(&'a self, key: &'a KeyVersion) -> Pending<'a, Result<(), Refusal>> {
        Box::pin(async move { self.remove(&key.store_id).map_err(Refusal::Store) })
    }
}

/// The answer to a wrapped data key that somebody has changed, or that belongs elsewhere.
const DOES_NOT_OPEN: Refusal =
    Refusal::Invalid("the wrapped data key does not belong to this key and this context");

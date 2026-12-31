//! Keys that live as long as one test, with the names and forms of those of K18 (K18 LLD 4.7 and
//! 4.11). They sign what a component gets from others, so that it can check real signatures.

use std::collections::BTreeMap;
use std::sync::{Mutex, MutexGuard, PoisonError};

use aws_lc_rs::rand::SystemRandom;
use aws_lc_rs::signature::{
    ECDSA_P256_SHA256_FIXED_SIGNING, EcdsaKeyPair, Ed25519KeyPair, KeyPair, ML_DSA_65_SIGNING,
    PqdsaKeyPair,
};
use mycelvion_contract::Cause;
use mycelvion_jose_pq::{
    Algorithm, Draft, Header, KeyName, KeySet, PublicKey, SetDraft, SignatureSet,
};
use serde_json::Value;

/// The keys of several purposes.
#[derive(Default)]
pub struct LocalKeys {
    purposes: Mutex<BTreeMap<String, Purpose>>,
}

/// The keys of one purpose.
struct Purpose {
    version: u32,
    post_quantum: Signer,
    /// Only for signatures that are checked for years.
    classical: Option<Signer>,
}

struct Signer {
    name: KeyName,
    pair: Pair,
}

enum Pair {
    Elliptic(EcdsaKeyPair),
    Edwards(Ed25519KeyPair),
    Lattice(PqdsaKeyPair),
}

impl LocalKeys {
    /// Gives a purpose new keys in place of those it has: ML-DSA-65 and, when its signatures are
    /// checked for years, a classical one, `Es256` or `EdDsa`.
    ///
    /// # Errors
    ///
    /// Returns why there are no such keys.
    pub fn renew(&self, purpose: &str, classical: Option<Algorithm>) -> Result<(), Cause> {
        let mut purposes = self.purposes();
        let version = purposes.get(purpose).map_or(1, |old| old.version + 1);
        let signer = |kind: &str, algorithm| -> Result<Signer, Cause> {
            let key_id = format!("{purpose}/{kind}@{version}");
            let name = KeyName { key_id, algorithm };
            let pair = Pair::new(algorithm)?;
            Ok(Signer { name, pair })
        };
        let classical = classical.map(|algorithm| signer("classical", algorithm));
        let new = Purpose {
            version,
            post_quantum: signer("post-quantum", Algorithm::MlDsa65)?,
            classical: classical.transpose()?,
        };
        purposes.insert(purpose.to_owned(), new);
        Ok(())
    }

    /// Returns the public keys of a purpose, or `None` when it has no keys.
    ///
    /// # Errors
    ///
    /// Returns why the keys have no public form.
    pub fn published(&self, purpose: &str) -> Result<Option<KeySet>, Cause> {
        let purposes = self.purposes();
        let Some(found) = purposes.get(purpose) else {
            return Ok(None);
        };
        let signers = found.classical.iter().chain([&found.post_quantum]);
        let keys: Vec<PublicKey> = signers.map(Signer::public).collect::<Result<_, _>>()?;
        Ok(Some(KeySet::new(keys)?))
    }

    /// Returns a compact message of a kind that is signed for a purpose.
    ///
    /// # Errors
    ///
    /// Returns why it cannot be signed.
    pub fn token(&self, purpose: &str, kind: &str, payload: &Value) -> Result<String, Cause> {
        let purposes = self.purposes();
        let signer = &find(&purposes, purpose)?.post_quantum;
        let header = Header {
            algorithm: signer.name.algorithm,
            key_id: Some(signer.name.key_id.clone()),
            kind: Some(kind.to_owned()),
            key: None,
        };
        let draft = Draft::new(&header, payload.to_string().as_bytes())?;
        let signature = signer.pair.sign(draft.input())?;
        Ok(draft.finish(&signature))
    }

    /// Returns both signatures of a purpose over a payload, which the set carries.
    ///
    /// # Errors
    ///
    /// Returns why it cannot be signed.
    pub fn sign(&self, purpose: &str, payload: &[u8]) -> Result<SignatureSet, Cause> {
        let purposes = self.purposes();
        let found = find(&purposes, purpose)?;
        let classical = found.classical.as_ref();
        let classical = classical.ok_or("the purpose has no classical key")?;
        let post_quantum = &found.post_quantum;
        let draft = SetDraft::new(payload, &classical.name, &post_quantum.name)?;
        let first = classical.pair.sign(&draft.classical_input())?;
        let second = post_quantum.pair.sign(&draft.post_quantum_input())?;
        Ok(draft.finish(&first, &second))
    }

    fn purposes(&self) -> MutexGuard<'_, BTreeMap<String, Purpose>> {
        self.purposes.lock().unwrap_or_else(PoisonError::into_inner)
    }
}

fn find<'a>(purposes: &'a BTreeMap<String, Purpose>, name: &str) -> Result<&'a Purpose, Cause> {
    let found = purposes.get(name);
    found.ok_or_else(|| format!("{name} has no keys").into())
}

impl Signer {
    fn public(&self) -> Result<PublicKey, Cause> {
        let raw = match &self.pair {
            Pair::Elliptic(pair) => pair.public_key().as_ref(),
            Pair::Edwards(pair) => pair.public_key().as_ref(),
            Pair::Lattice(pair) => pair.public_key().as_ref(),
        };
        let key = PublicKey::new(self.name.algorithm, Some(&self.name.key_id), raw);
        Ok(key?)
    }
}

impl Pair {
    fn new(algorithm: Algorithm) -> Result<Self, Cause> {
        Ok(match algorithm {
            Algorithm::Es256 => {
                Self::Elliptic(EcdsaKeyPair::generate(&ECDSA_P256_SHA256_FIXED_SIGNING)?)
            }
            Algorithm::EdDsa => Self::Edwards(Ed25519KeyPair::generate()?),
            Algorithm::MlDsa65 => Self::Lattice(PqdsaKeyPair::generate(&ML_DSA_65_SIGNING)?),
            other => return Err(format!("no keys for {} here", other.name()).into()),
        })
    }

    fn sign(&self, message: &[u8]) -> Result<Vec<u8>, Cause> {
        Ok(match self {
            Self::Elliptic(pair) => pair.sign(&SystemRandom::new(), message)?.as_ref().to_vec(),
            Self::Edwards(pair) => pair.sign(message).as_ref().to_vec(),
            Self::Lattice(pair) => {
                let mut signature = vec![0; pair.algorithm().signature_len()];
                let length = pair.sign(message, &mut signature)?;
                signature.truncate(length);
                signature
            }
        })
    }
}

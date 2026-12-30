//! Plays K18 as far as components check signatures: it makes keys for purposes, publishes them and
//! signs with them, with the names and forms of the real one (K18 LLD 4.7 and 4.11).

use std::collections::BTreeMap;
use std::future::ready;
use std::sync::{Arc, Mutex, MutexGuard, PoisonError};

use aws_lc_rs::rand::SystemRandom;
use aws_lc_rs::signature::{
    ECDSA_P256_SHA256_FIXED_SIGNING, EcdsaKeyPair, Ed25519KeyPair, KeyPair, ML_DSA_65_SIGNING,
    PqdsaKeyPair,
};
use http::StatusCode;
use mycelvion_contract::{Catalogue, Cause};
use mycelvion_jose_pq::{Algorithm, Draft, Header, KeyName, KeySet, PublicKey, SetDraft, SignatureSet};
use mycelvion_service::local_installation::{Installation, catalogue};
use mycelvion_service::{Answer, Outcome, Provided, Request, Server};
use serde_json::Value;

use super::parts;
use crate::keys::CONTRACT;

/// A key service whose keys live as long as one test.
pub struct KeyService {
    address: String,
    kept: Arc<Kept>,
}

struct Kept {
    catalogue: Arc<Catalogue>,
    book: Mutex<Book>,
}

#[derive(Default)]
struct Book {
    purposes: BTreeMap<String, Purpose>,
    failure: Option<&'static str>,
}

/// The keys of a purpose.
struct Purpose {
    version: u32,
    post_quantum: Signer,
    /// Only for signatures that are checked for more than a year.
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

impl KeyService {
    /// Starts without any keys.
    ///
    /// # Errors
    ///
    /// Returns why it cannot start.
    pub async fn start(installation: &Installation) -> Result<Self, Cause> {
        let kept = Arc::new(Kept {
            catalogue: catalogue("k18")?,
            book: Mutex::default(),
        });
        let publish = |kept: Arc<Kept>, request: Request| ready(kept.publish(&request));
        let provided = Provided::new(CONTRACT)?.handle("jwksForPurpose", &kept, publish);
        let server = Server::new(parts("k18", provided)?)?;
        let address = installation.serve("k18", server).await?;
        Ok(Self { address, kept })
    }

    /// Returns where the key service listens.
    #[must_use]
    pub fn address(&self) -> &str {
        &self.address
    }

    /// Lets every question fail with a reason such as `halted.provider`, until `None` ends that.
    pub fn fail(&self, reason: Option<&'static str>) {
        self.kept.book().failure = reason;
    }

    /// Gives a purpose new keys in place of those it has: ML-DSA-65 and, when its signatures are
    /// checked for years, a classical one, `Es256` or `EdDsa`.
    ///
    /// # Errors
    ///
    /// Returns why there are no such keys.
    pub fn renew(&self, purpose: &str, classical: Option<Algorithm>) -> Result<(), Cause> {
        let mut book = self.kept.book();
        let version = book.purposes.get(purpose).map_or(1, |old| old.version + 1);
        let signer = |kind: &str, algorithm: Algorithm| -> Result<Signer, Cause> {
            Ok(Signer {
                pair: Pair::new(algorithm)?,
                name: KeyName {
                    key_id: format!("{purpose}/{kind}@{version}"),
                    algorithm,
                },
            })
        };
        let new = Purpose {
            version,
            post_quantum: signer("post-quantum", Algorithm::MlDsa65)?,
            classical: classical.map(|algorithm| signer("classical", algorithm)).transpose()?,
        };
        book.purposes.insert(purpose.to_owned(), new);
        Ok(())
    }

    /// Returns a compact message of a kind that is signed for a purpose.
    ///
    /// # Errors
    ///
    /// Returns why it cannot be signed.
    pub fn token(&self, purpose: &str, kind: &str, payload: &Value) -> Result<String, Cause> {
        let book = self.kept.book();
        let signer = &book.find(purpose)?.post_quantum;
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
        let book = self.kept.book();
        let found = book.find(purpose)?;
        let post_quantum = &found.post_quantum;
        let classical = found.classical.as_ref().ok_or("the purpose has no classical key")?;
        let draft = SetDraft::new(payload, &classical.name, &post_quantum.name)?;
        let first = classical.pair.sign(&draft.classical_input())?;
        let second = post_quantum.pair.sign(&draft.post_quantum_input())?;
        Ok(draft.finish(&first, &second))
    }
}

impl Kept {
    fn book(&self) -> MutexGuard<'_, Book> {
        self.book.lock().unwrap_or_else(PoisonError::into_inner)
    }

    fn publish(&self, request: &Request) -> Outcome {
        let book = self.book();
        if let Some(reason) = book.failure {
            return Err(self.catalogue.problem(reason));
        }
        let purpose = request.path("purpose").unwrap_or_default();
        let found = book.purposes.get(purpose);
        let found = found.ok_or_else(|| self.catalogue.problem("invalid.not_found"))?;
        let keys = found.published();
        let keys = keys.map_err(|error| self.catalogue.unexpected(error))?;
        Ok(Answer::of(StatusCode::OK, "application/jwk-set+json", &keys))
    }
}

impl Book {
    fn find(&self, purpose: &str) -> Result<&Purpose, Cause> {
        let found = self.purposes.get(purpose);
        found.ok_or_else(|| format!("{purpose} has no keys").into())
    }
}

impl Purpose {
    fn published(&self) -> Result<KeySet, Cause> {
        let signers = self.classical.iter().chain([&self.post_quantum]);
        let keys: Vec<PublicKey> = signers.map(Signer::public).collect::<Result<_, _>>()?;
        Ok(KeySet::new(keys)?)
    }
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

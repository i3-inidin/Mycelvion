//! Keys that live as long as one test.

use aws_lc_rs::signature::{
    Ed25519KeyPair, KeyPair, ML_DSA_65_SIGNING, PqdsaKeyPair, UnparsedPublicKey,
};
use mycelvion_jose_pq::{Algorithm, Draft, Header, KeyName, PublicKey};

/// An ML-DSA-65 key with an identifier.
pub struct Signer {
    pair: PqdsaKeyPair,
    key_id: String,
}

impl Signer {
    pub fn new(key_id: &str) -> Self {
        Self {
            pair: PqdsaKeyPair::generate(&ML_DSA_65_SIGNING).unwrap(),
            key_id: key_id.to_owned(),
        }
    }

    pub fn public(&self) -> PublicKey {
        let raw = self.pair.public_key().as_ref();
        PublicKey::new(Algorithm::MlDsa65, Some(&self.key_id), raw).unwrap()
    }

    pub fn name(&self) -> KeyName {
        KeyName {
            key_id: self.key_id.clone(),
            algorithm: Algorithm::MlDsa65,
        }
    }

    pub fn sign(&self, message: &[u8]) -> Vec<u8> {
        let mut signature = vec![0; self.pair.algorithm().signature_len()];
        let length = self.pair.sign(message, &mut signature).unwrap();
        signature.truncate(length);
        signature
    }

    pub fn header(&self, kind: &str) -> Header {
        Header {
            algorithm: Algorithm::MlDsa65,
            key_id: Some(self.key_id.clone()),
            kind: Some(kind.to_owned()),
            key: None,
        }
    }

    pub fn token(&self, kind: &str, payload: &[u8]) -> String {
        let draft = Draft::new(&self.header(kind), payload).unwrap();
        let signature = self.sign(draft.input());
        draft.finish(&signature)
    }
}

/// An Ed25519 key with an identifier.
pub struct ClassicalSigner {
    pair: Ed25519KeyPair,
    key_id: String,
}

impl ClassicalSigner {
    pub fn new(key_id: &str) -> Self {
        Self {
            pair: Ed25519KeyPair::generate().unwrap(),
            key_id: key_id.to_owned(),
        }
    }

    pub fn public(&self) -> PublicKey {
        let raw = self.pair.public_key().as_ref();
        PublicKey::new(Algorithm::EdDsa, Some(&self.key_id), raw).unwrap()
    }

    pub fn name(&self) -> KeyName {
        KeyName {
            key_id: self.key_id.clone(),
            algorithm: Algorithm::EdDsa,
        }
    }

    pub fn sign(&self, message: &[u8]) -> Vec<u8> {
        self.pair.sign(message).as_ref().to_vec()
    }
}

/// Reports whether a signature fits a raw ML-DSA-65 key, without the crate under test.
pub fn fits(raw: &[u8], message: &[u8], signature: &[u8]) -> bool {
    UnparsedPublicKey::new(&aws_lc_rs::signature::ML_DSA_65, raw)
        .verify(message, signature)
        .is_ok()
}

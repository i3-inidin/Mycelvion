//! A signature over μ must be the same thing as a signature over the message: `aws-lc-rs` verifies
//! it against the message, without knowing about μ.

use aws_lc_rs::signature::{
    KeyPair, ML_DSA_65, ML_DSA_65_SIGNING, PqdsaKeyPair, UnparsedPublicKey,
};
use mycelvion_mldsa_mu::{MU_BYTES, SEED_BYTES, SIGNATURE_BYTES, representative, sign};

/// Creates a key pair and returns it with its seed.
fn new_key() -> (PqdsaKeyPair, [u8; SEED_BYTES]) {
    let pair = PqdsaKeyPair::generate(&ML_DSA_65_SIGNING).expect("a new key pair");
    let seed = pair.seed().expect("a generated key has a seed");
    let seed = seed.as_ref().try_into().expect("a seed of 32 bytes");
    (pair, seed)
}

#[test]
fn signature_over_mu_verifies_against_the_message() {
    let (pair, seed) = new_key();
    let public = UnparsedPublicKey::new(&ML_DSA_65, pair.public_key().as_ref());
    for message in [&b""[..], b"evidence", &[7_u8; 10_000]] {
        let mu = representative(pair.public_key().as_ref(), message).expect("a hash");
        let signature = sign(&seed, &mu).expect("a signature");
        assert_eq!(signature.len(), SIGNATURE_BYTES);
        public
            .verify(message, &signature)
            .expect("the message was signed");
        assert!(public.verify(b"another message", &signature).is_err());
    }
}

#[test]
fn signature_over_the_mu_of_another_key_is_worthless() {
    let (pair, seed) = new_key();
    let (other, _) = new_key();
    let mu = representative(other.public_key().as_ref(), b"evidence").expect("a hash");
    let signature = sign(&seed, &mu).expect("a signature");
    let public = UnparsedPublicKey::new(&ML_DSA_65, pair.public_key().as_ref());
    assert!(public.verify(b"evidence", &signature).is_err());
}

#[test]
fn signatures_are_randomised() {
    let (_, seed) = new_key();
    let mu = [1_u8; MU_BYTES];
    assert_ne!(
        sign(&seed, &mu).expect("a signature"),
        sign(&seed, &mu).expect("a signature")
    );
}

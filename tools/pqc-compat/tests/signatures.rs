//! ML-DSA-65 over an external μ: both languages compute the same μ, and each verifies what the
//! other signed (K18 LLD 4.2 and 4.11).

use std::fs;
use std::path::Path;

use aws_lc_rs::encoding::{AsDer, PublicKeyX509Der};
use aws_lc_rs::signature::{
    KeyPair, ML_DSA_65, ML_DSA_65_SIGNING, PqdsaKeyPair, UnparsedPublicKey,
};
use base64::Engine;
use base64::engine::general_purpose::{STANDARD, URL_SAFE_NO_PAD};
use mycelvion_mldsa_mu::{representative, sign};
use mycelvion_pqc_compat::settings::Failure;
use mycelvion_pqc_compat::stack::{Stack, directory};
use serde_json::Value;

/// Where the Go program and the files for it lie.
const BASE: &str = env!("CARGO_TARGET_TMPDIR");

/// The example of RFC 9964, appendix A.1. Its private key is the seed of 32 zero bytes.
const EXAMPLE: &str = include_str!("../../../libs/go-jose-pq/testdata/rfc9964-ml-dsa-65.json");

/// Lets the Go program do a task with the files in a directory.
fn go(task: &str, files: &Path) -> Result<String, Failure> {
    Stack::Go.run(BASE, &[task, files.to_str().unwrap()])
}

/// Returns the PEM form of a DER value.
fn pem(kind: &str, der: &[u8]) -> String {
    let encoded = STANDARD.encode(der);
    let lines: Vec<&str> = encoded
        .as_bytes()
        .chunks(64)
        .map(|line| std::str::from_utf8(line).unwrap())
        .collect();
    format!(
        "-----BEGIN {kind}-----\n{}\n-----END {kind}-----\n",
        lines.join("\n")
    )
}

#[test]
fn go_verifies_what_rust_signed_over_mu() {
    let pair = PqdsaKeyPair::generate(&ML_DSA_65_SIGNING).unwrap();
    let seed = pair.seed().unwrap();
    let files = directory(BASE, "rust-signs").unwrap();
    let message = b"signed in rust";
    let mu = representative(pair.public_key().as_ref(), message).unwrap();
    let signature = sign(seed.as_ref().try_into().unwrap(), &mu).unwrap();
    let public: PublicKeyX509Der = pair.public_key().as_der().unwrap();
    fs::write(
        files.join("signing.pub"),
        pem("PUBLIC KEY", public.as_ref()),
    )
    .unwrap();
    fs::write(files.join("message"), message).unwrap();
    fs::write(files.join("signature"), &signature).unwrap();
    go("verify", &files).unwrap();
    fs::write(files.join("message"), b"changed").unwrap();
    assert!(go("verify", &files).is_err());
}

#[test]
fn rust_verifies_what_go_signed_over_mu() {
    let pair = PqdsaKeyPair::generate(&ML_DSA_65_SIGNING).unwrap();
    let files = directory(BASE, "go-signs").unwrap();
    let message = b"signed in go";
    let private = pair.to_pkcs8v1().unwrap();
    fs::write(
        files.join("signing.key"),
        pem("PRIVATE KEY", private.as_ref()),
    )
    .unwrap();
    fs::write(files.join("message"), message).unwrap();
    go("sign", &files).unwrap();
    let signature = fs::read(files.join("signature")).unwrap();
    let public = UnparsedPublicKey::new(&ML_DSA_65, pair.public_key().as_ref());
    public.verify(message, &signature).unwrap();
    let mu = representative(pair.public_key().as_ref(), message).unwrap();
    assert_eq!(fs::read(files.join("mu")).unwrap(), mu);
}

#[test]
fn example_of_the_standard_verifies_and_can_be_signed_over_mu() {
    let example: Value = serde_json::from_str(EXAMPLE).unwrap();
    let public = URL_SAFE_NO_PAD
        .decode(example["jwk"]["pub"].as_str().unwrap())
        .unwrap();
    let pair = PqdsaKeyPair::from_seed(&ML_DSA_65_SIGNING, &[0; 32]).unwrap();
    assert_eq!(pair.public_key().as_ref(), public);
    let (input, signature) = example["jws"].as_str().unwrap().rsplit_once('.').unwrap();
    let key = UnparsedPublicKey::new(&ML_DSA_65, &public);
    key.verify(
        input.as_bytes(),
        &URL_SAFE_NO_PAD.decode(signature).unwrap(),
    )
    .unwrap();
    let mu = representative(&public, input.as_bytes()).unwrap();
    key.verify(input.as_bytes(), &sign(&[0; 32], &mu).unwrap())
        .unwrap();
}

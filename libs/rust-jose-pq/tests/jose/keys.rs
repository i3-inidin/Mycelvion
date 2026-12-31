//! JSON Web Keys and key sets.

use aws_lc_rs::rand::SystemRandom;
use aws_lc_rs::signature::{ECDSA_P256_SHA256_FIXED_SIGNING, EcdsaKeyPair, KeyPair};
use mycelvion_jose_pq::{Algorithm, KeySet, PublicKey, Refusal};
use serde_json::{Value, json};

use crate::signers::{ClassicalSigner, Signer};

/// 32 zero bytes in base64url.
const ZEROS: &str = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA";

#[test]
fn every_kind_of_key_survives_its_json_form() {
    let pair = EcdsaKeyPair::generate(&ECDSA_P256_SHA256_FIXED_SIGNING).unwrap();
    let raw = pair.public_key().as_ref();
    let elliptic = PublicKey::new(Algorithm::Es256, Some("k11.receipt/classical@1"), raw).unwrap();
    let signature = pair.sign(&SystemRandom::new(), b"message").unwrap();
    elliptic.verify(b"message", signature.as_ref()).unwrap();
    for key in [
        elliptic,
        Signer::new("k11.receipt/post-quantum@1").public(),
        ClassicalSigner::new("k13.checkpoint/classical@1").public(),
    ] {
        let form = serde_json::to_value(&key).unwrap();
        assert_eq!(form["use"], "sig");
        assert_eq!(form["x-mycelvion-state"], "active");
        let read: PublicKey = serde_json::from_value(form).unwrap();
        assert_eq!(read.raw(), key.raw());
        assert_eq!(read.key_id(), key.key_id());
        assert_eq!(read.algorithm(), key.algorithm());
        assert_eq!(read.thumbprint(), key.thumbprint());
        assert!(read.is_active());
    }
}

#[test]
fn a_key_without_an_identifier_gets_its_thumbprint() {
    let signer = ClassicalSigner::new("a/b@1");
    let key = PublicKey::new(Algorithm::EdDsa, None, signer.public().raw()).unwrap();
    assert_eq!(key.key_id(), key.thumbprint());
    assert_eq!(key.key_id().len(), 43);
}

#[test]
fn private_and_unfitting_parts_are_refused() {
    let valid = serde_json::to_value(Signer::new("a/b@1").public()).unwrap();
    let changed = |member: &str, value: Value| {
        let mut form = valid.clone();
        form[member] = value;
        form
    };
    for (name, form) in [
        ("private seed", changed("priv", json!("AAAA"))),
        ("private scalar", changed("d", Value::Null)),
        ("another use", changed("use", json!("enc"))),
        ("another algorithm", changed("alg", json!("ML-DSA-87"))),
        ("unknown algorithm", changed("alg", json!("RS256"))),
        ("a curve", changed("crv", json!("P-256"))),
        ("padding", changed("pub", json!("AAAA="))),
        ("symmetric key", json!({"kty": "oct", "k": "AAAA"})),
        (
            "point not on the curve",
            json!({"kty": "EC", "crv": "P-256", "x": ZEROS, "y": ZEROS}),
        ),
        (
            "half a point",
            json!({"kty": "EC", "crv": "P-256", "x": ZEROS}),
        ),
        (
            "short key",
            json!({"kty": "OKP", "crv": "Ed25519", "x": "AAAA"}),
        ),
        (
            "unknown curve",
            json!({"kty": "EC", "crv": "secp256k1", "x": "AAAA", "y": "AAAA"}),
        ),
    ] {
        let result: Result<PublicKey, _> = serde_json::from_value(form);
        assert!(result.is_err(), "{name} was accepted");
    }
}

#[test]
fn a_set_keeps_old_versions_for_verification() {
    let old = Signer::new("k11.receipt/post-quantum@1").public();
    let new = Signer::new("k11.receipt/post-quantum@2").public();
    let set = KeySet::new([old.verify_only(), new]).unwrap();
    let text = serde_json::to_vec(&set).unwrap();
    let read = KeySet::parse(&text).unwrap();
    assert_eq!(read.iter().count(), 2);
    assert!(!read.find("k11.receipt/post-quantum@1").unwrap().is_active());
    let active = read.active(Algorithm::MlDsa65).unwrap();
    assert_eq!(active.key_id(), "k11.receipt/post-quantum@2");
    assert!(read.active(Algorithm::Es256).is_none());
    assert!(read.find_for("k11.receipt", active.key_id()).is_some());
    assert!(read.find_for("k11", active.key_id()).is_none());
}

#[test]
fn a_newer_set_can_have_only_newer_keys() {
    let key = |name| Signer::new(name).public();
    let set = KeySet::new([key("k11.receipt/post-quantum@2")]).unwrap();
    let nothing = KeySet::default();
    for (name, with, without) in [
        ("k11.receipt/post-quantum@3", true, true),
        ("k11.receipt/classical@1", true, true),
        ("k11.receipt/post-quantum@1", false, true),
        ("k11.receipt/post-quantum@2", false, true),
        ("k11.receipt/post-quantum@03", false, false),
        ("k11.receipt/post-quantum", false, false),
        ("k11.receipt@3", false, false),
        ("k19.action-token/post-quantum@3", false, false),
        ("", false, false),
    ] {
        assert_eq!(set.may_lack("k11.receipt", name), with, "{name}");
        assert_eq!(nothing.may_lack("k11.receipt", name), without, "{name}");
    }
}

#[test]
fn a_set_with_one_unusable_key_is_unusable() {
    let good = serde_json::to_value(Signer::new("a/b@1").public()).unwrap();
    let mut bad = good.clone();
    bad["kid"] = json!("a/b@2");
    bad["pub"] = json!("AAAA");
    for keys in [json!([good, bad]), json!([good, good]), json!("none")] {
        let text = json!({ "keys": keys }).to_string();
        assert_eq!(
            KeySet::parse(text.as_bytes()).unwrap_err(),
            Refusal::Malformed("key set")
        );
    }
}

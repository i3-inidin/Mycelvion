//! Compact JWS: round trip, the example of the standard and refusals.

use base64::Engine;
use base64::engine::general_purpose::URL_SAFE_NO_PAD;
use mycelvion_jose_pq::{Algorithm, KeySet, Message, PublicKey, Refusal, verify};
use serde_json::Value;

use crate::signers::{Signer, fits};

/// The example of RFC 9964, appendix A.1.
const EXAMPLE: &str = include_str!("../../../go-jose-pq/testdata/rfc9964-ml-dsa-65.json");

const ALLOWED: &[Algorithm] = &[Algorithm::MlDsa65];

/// Verifies a token of the type `at+jwt` with the key of one signer.
fn check(token: &str, signer: &Signer) -> Result<Message, Refusal> {
    let keys = KeySet::new([signer.public()]).unwrap();
    verify(token, "at+jwt", ALLOWED, |header| {
        keys.find(header.key_id.as_deref()?).cloned()
    })
}

/// Replaces the header of a token.
fn with_header(token: &str, header: &str) -> String {
    let (_, rest) = token.split_once('.').unwrap();
    format!("{}.{rest}", URL_SAFE_NO_PAD.encode(header))
}

#[test]
fn a_signed_message_is_read_back() {
    let signer = Signer::new("k02.access-token/main@1");
    let token = signer.token("at+jwt", br#"{"a":1}"#);
    let message = check(&token, &signer).unwrap();
    assert_eq!(message.payload, br#"{"a":1}"#);
    assert_eq!(message.key.key_id(), "k02.access-token/main@1");
    assert_eq!(message.header.kind.as_deref(), Some("at+jwt"));
    let (input, signature) = token.rsplit_once('.').unwrap();
    let signature = URL_SAFE_NO_PAD.decode(signature).unwrap();
    assert!(fits(signer.public().raw(), input.as_bytes(), &signature));
}

#[test]
fn the_example_of_the_standard_has_a_valid_signature() {
    let example: Value = serde_json::from_str(EXAMPLE).unwrap();
    let key: PublicKey = serde_json::from_value(example["jwk"].clone()).unwrap();
    assert_eq!(key.thumbprint(), example["jwk"]["kid"].as_str().unwrap());
    let token = example["jws"].as_str().unwrap();
    let (input, signature) = token.rsplit_once('.').unwrap();
    key.verify(
        input.as_bytes(),
        &URL_SAFE_NO_PAD.decode(signature).unwrap(),
    )
    .unwrap();
    // It names no type, so a verifier that expects one refuses it.
    let result = verify(token, "at+jwt", ALLOWED, |_| Some(key));
    assert_eq!(result.unwrap_err(), Refusal::Unexpected("another type"));
}

#[test]
fn a_verifier_refuses_what_it_did_not_expect() {
    let (signer, stranger) = (Signer::new("a/b@1"), Signer::new("a/b@1"));
    let token = signer.token("at+jwt", b"payload");
    let parts: Vec<&str> = token.split('.').collect();
    let changed = format!("{}.{}.{}", parts[0], "cGF5bG9hRA", parts[2]);
    assert_eq!(check(&token, &stranger).unwrap_err(), Refusal::Signature);
    assert_eq!(check(&changed, &signer).unwrap_err(), Refusal::Signature);
    for (name, bad) in [
        ("another type", signer.token("dpop+jwt", b"payload")),
        (
            "no algorithm",
            with_header(&token, r#"{"alg":"none","typ":"at+jwt","kid":"a/b@1"}"#),
        ),
        (
            "algorithm not allowed",
            with_header(&token, r#"{"alg":"EdDSA","typ":"at+jwt","kid":"a/b@1"}"#),
        ),
        (
            "critical extension",
            with_header(
                &token,
                r#"{"alg":"ML-DSA-65","typ":"at+jwt","kid":"a/b@1","crit":["exp"]}"#,
            ),
        ),
    ] {
        let error = check(&bad, &signer).unwrap_err();
        assert!(matches!(error, Refusal::Unexpected(_)), "{name}: {error}");
    }
    let another = r#"{"alg":"ML-DSA-65","typ":"at+jwt","kid":"a/c@1"}"#;
    let error = check(&with_header(&token, another), &signer).unwrap_err();
    assert_eq!(error, Refusal::UnknownKey("a/c@1".to_owned()));
    for (name, bad) in [
        (
            "member twice",
            with_header(
                &token,
                r#"{"alg":"ML-DSA-65","alg":"ES256","typ":"at+jwt","kid":"a/b@1"}"#,
            ),
        ),
        ("two parts", format!("{}.x", parts[0])),
        ("four parts", format!("{token}.x")),
        ("padding", format!("{token}=")),
        ("too long", "a".repeat((16 << 10) + 1)),
        ("nothing", String::new()),
    ] {
        let error = check(&bad, &signer).unwrap_err();
        assert!(matches!(error, Refusal::Malformed(_)), "{name}: {error}");
    }
}

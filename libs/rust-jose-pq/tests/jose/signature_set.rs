//! Dual signatures: both halves are needed, and both must fit payload and purpose.

use mycelvion_jose_pq::{Header, KeySet, PublicKey, Refusal, SetDraft, SignatureSet};
use serde_json::{Value, json};

use crate::signers::{ClassicalSigner, Signer};

/// The two keys of one purpose.
struct Pair {
    classical: ClassicalSigner,
    post_quantum: Signer,
}

impl Pair {
    fn new(purpose: &str) -> Self {
        Self {
            classical: ClassicalSigner::new(&format!("{purpose}/classical@1")),
            post_quantum: Signer::new(&format!("{purpose}/post-quantum@1")),
        }
    }

    fn sign(&self, payload: &[u8]) -> SignatureSet {
        let names = (self.classical.name(), self.post_quantum.name());
        let draft = SetDraft::new(payload, &names.0, &names.1).unwrap();
        let first = self.classical.sign(&draft.classical_input());
        let second = self.post_quantum.sign(&draft.post_quantum_input());
        draft.finish(&first, &second)
    }

    /// Returns the lookup of a verifier that accepts only keys of one purpose.
    fn keys_for(&self, purpose: &str) -> impl Fn(&Header) -> Option<PublicKey> {
        let keys = KeySet::new([self.classical.public(), self.post_quantum.public()]).unwrap();
        let purpose = purpose.to_owned();
        move |header| keys.find_for(&purpose, header.key_id.as_deref()?).cloned()
    }
}

#[test]
fn a_set_is_verified_with_and_without_its_payload() {
    let pair = Pair::new("k13.checkpoint");
    let keys = pair.keys_for("k13.checkpoint");
    let set = pair.sign(b"tree");
    assert_eq!(set.verify(None, &keys).unwrap(), b"tree");
    assert_eq!(set.verify(Some(b"tree"), &keys).unwrap(), b"tree");
    let text = serde_json::to_vec(&set.clone().detach()).unwrap();
    let detached = SignatureSet::parse(&text).unwrap();
    assert_eq!(detached.verify(Some(b"tree"), &keys).unwrap(), b"tree");
    assert_eq!(
        detached.verify(Some(b"other"), &keys).unwrap_err(),
        Refusal::Signature
    );
    assert!(matches!(
        detached.verify(None, &keys).unwrap_err(),
        Refusal::Malformed(_)
    ));
    assert!(matches!(
        set.verify(Some(b"other"), &keys).unwrap_err(),
        Refusal::Unexpected(_)
    ));
}

/// The answer is the same as in go-jose-pq (`TestASetByAKeyOfAnotherPurposeIsRefused`).
#[test]
fn a_set_by_a_key_of_another_purpose_is_refused() {
    let pair = Pair::new("k13.checkpoint");
    let set = pair.sign(b"tree");
    let error = set.verify(None, pair.keys_for("k14.release")).unwrap_err();
    // The set of signatures knows no purposes, only that the verifier does not accept this key. That
    // it is of another purpose says `may_lack`: not even for an empty set is it worth another look.
    let name = "k13.checkpoint/classical@1";
    assert_eq!(error, Refusal::UnknownKey(name.to_owned()));
    let nothing = KeySet::default();
    assert!(!nothing.may_lack("k14.release", name));
    assert!(nothing.may_lack("k13.checkpoint", name));
}

#[test]
fn both_halves_are_needed() {
    let pair = Pair::new("k13.checkpoint");
    let keys = pair.keys_for("k13.checkpoint");
    let valid = serde_json::to_value(pair.sign(b"tree")).unwrap();
    let (classical, post_quantum) = (&valid["signatures"][0], &valid["signatures"][1]);
    let mut broken = post_quantum.clone();
    broken["signature"] = classical["signature"].clone();
    let check = |signatures: Value| {
        let text = json!({"payload": valid["payload"], "signatures": signatures}).to_string();
        let set = SignatureSet::parse(text.as_bytes()).unwrap();
        set.verify(None, &keys)
    };
    check(json!([classical, post_quantum])).unwrap();
    check(json!([post_quantum, classical])).unwrap();
    for signatures in [
        json!([classical]),
        json!([post_quantum]),
        json!([classical, classical]),
        json!([post_quantum, post_quantum]),
        json!([classical, post_quantum, classical]),
        json!([]),
    ] {
        let error = check(signatures).unwrap_err();
        assert!(matches!(error, Refusal::Unexpected(_)), "{error}");
    }
    let error = check(json!([classical, broken])).unwrap_err();
    assert_eq!(error, Refusal::Signature);
}

#[test]
fn a_set_is_made_with_one_key_of_each_kind() {
    let pair = Pair::new("k13.checkpoint");
    let (classical, post_quantum) = (pair.classical.name(), pair.post_quantum.name());
    assert!(SetDraft::new(b"", &classical, &classical).is_err());
    assert!(SetDraft::new(b"", &post_quantum, &post_quantum).is_err());
    assert!(SetDraft::new(b"", &post_quantum, &classical).is_err());
}

#[test]
fn reading_a_set_is_strict() {
    for text in [
        r#"{"signatures":[],"extra":1}"#,
        r#"{"signatures":[{"protected":"","signature":"","header":{}}]}"#,
        r#"{"signatures":[],"signatures":[]}"#,
        "[]",
        "{",
        "",
    ] {
        let error = SignatureSet::parse(text.as_bytes()).unwrap_err();
        assert!(matches!(error, Refusal::Malformed(_)), "{text}: {error}");
    }
}

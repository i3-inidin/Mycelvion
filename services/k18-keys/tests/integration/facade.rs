//! What the facade does when the database or the key store does not do its part.

use k18_keys::domain::Refusal;
use k18_keys::domain::facade::SignOrder;
use k18_keys::domain::keys::Kind;
use k18_keys::domain::store::Input;
use mycelvion_jose_pq::Algorithm;
use mycelvion_wire::KeyRef;
use serde_json::json;

use crate::bench::{Bench, call, code};

const TOKEN: &str = "k19.action-token/post-quantum@1";

#[tokio::test]
async fn nothing_leaves_without_its_entries() {
    let bench = Bench::new(None).await;
    bench.uses();
    // The first entry is that of the request, the second that of the result.
    for (entries, uses, expected) in [
        (0, 0, Some("halted.journal")),
        (1, 1, Some("halted.journal")),
        (2, 1, None),
    ] {
        *bench.journal.left.lock().unwrap() = entries;
        let signed = bench.sign("k19", TOKEN).await.err();
        assert_eq!(signed.as_ref().map(Refusal::code), expected);
        assert_eq!(bench.uses(), uses);
        *bench.journal.left.lock().unwrap() = entries;
        let wrapped = bench.wrap().await.err();
        assert_eq!(wrapped.as_ref().map(Refusal::code), expected);
        assert_eq!(bench.uses(), uses);
    }
}

#[tokio::test]
async fn a_refusal_that_nobody_can_write_down_is_a_failure() {
    let bench = Bench::new(None).await;
    let refused = bench.sign("k02", TOKEN).await.unwrap_err();
    assert_eq!(refused.code(), "forbidden.rule");
    *bench.journal.left.lock().unwrap() = 0;
    let refused = bench.sign("k02", TOKEN).await.unwrap_err();
    assert_eq!(refused.code(), "halted.journal");
}

#[tokio::test]
async fn a_store_that_cannot_have_the_keys_of_the_journal_gets_no_others() {
    let bench = Bench::new(Some(Kind::Signing(Algorithm::EdDsa))).await;
    assert_eq!(json!(bench.facade.health())["state"], "halted");
    let session = bench.database.open().await;
    let keys = session.query_typed("SELECT key FROM keys", &[]).await;
    assert!(keys.unwrap().is_empty());
}

#[tokio::test]
async fn a_purpose_is_served_only_with_all_its_algorithms() {
    let bench = Bench::new(None).await;
    // As after an update that brings a purpose with it, when the store makes no such keys any more.
    let forget = "DELETE FROM keys WHERE purpose = 'k03.policy'";
    bench.change(forget).await;
    let (keys, lacks) = (bench.database.keys(), Kind::Signing(Algorithm::EdDsa));
    let bench = Bench::start(bench.database, bench.evidence, Some(lacks), keys).await;
    let health = json!(bench.facade.health());
    assert_eq!(health["state"], "degraded");
    let reason = health["reason"].as_str().unwrap();
    assert!(
        reason.contains("k03.policy") && !reason.contains("k19"),
        "{reason}"
    );
    let capabilities = &health["adapters"][0]["capabilities"];
    let all = json!(["A256GCM", "ES256", "EdDSA", "ML-DSA-65"]);
    assert_eq!(capabilities, &all, "the other keys work");
    bench.sign("k19", TOKEN).await.unwrap();
    let one_of_two = bench
        .sign("k03", "k03.policy/post-quantum@1")
        .await
        .unwrap_err();
    assert_eq!(one_of_two.code(), "invalid.request");
    let key = KeyRef::parse("k03.policy/post-quantum@1").unwrap();
    let both = SignOrder {
        purpose: "k03.policy".to_owned(),
        keys: vec![(Algorithm::EdDsa, None), (Algorithm::MlDsa65, Some(key))],
        inputs: vec![Input::Statement(b"policy".to_vec()), Input::Mu([7; 64])],
    };
    let refused = bench.facade.sign(&call("k03"), both).await.unwrap_err();
    assert_eq!(refused.code(), "halted.store");
}

#[tokio::test]
async fn a_key_that_is_not_made_yet_is_worth_another_question() {
    let bench = Bench::new(None).await;
    // K11 cannot start without this one, and asks for it as soon as it can.
    let forget = "DELETE FROM keys WHERE purpose = 'k11.rule-document'";
    bench.change(forget).await;
    let (keys, lacks) = (bench.database.keys(), Kind::Signing(Algorithm::EdDsa));
    let bench = Bench::start(bench.database, bench.evidence, Some(lacks), keys).await;
    for (purpose, expected) in [
        ("k11.rule-document", "halted.store"),
        ("k11.nothing", "invalid.not_found"),
    ] {
        let refused = code(bench.facade.verification_keys(purpose, None).await);
        assert_eq!(refused.as_deref(), Some(expected), "{purpose}");
    }
    let bench = bench.restart().await;
    let keys = bench.facade.verification_keys("k11.rule-document", None);
    let keys = keys.await.unwrap();
    assert!(keys.find("k11.rule-document/classical@1").is_some());
}

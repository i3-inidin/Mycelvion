//! What an instance does when a restore has brought keys back that it may not simply destroy, and
//! when the evidence chain says something that it cannot use (K18 LLD 4.8 and 6.2).

use k18_keys::domain::destruction::Reason;
use mycelvion_wire::Id;
use serde_json::json;

use crate::bench::{Bench, code};
use crate::destruction::{
    FIRST, RING, SECOND, check_proof, compromised, create, destroy, erasure, wrap,
};
use crate::restore::{finish, last};
use crate::running::until;

const TOKENS: &str = "k02.access-token";
const TOKEN: &str = "k02.access-token/post-quantum@1";
const CHECKPOINT: &str = "k13.checkpoint";

/// Returns how many verification keys a purpose has.
async fn published(bench: &Bench, purpose: &str) -> usize {
    let keys = bench.facade.verification_keys(purpose, None).await;
    keys.unwrap().iter().count()
}

/// Lets K13 be away or be there again.
fn set_away(bench: &Bench, is_away: bool) {
    *bench.evidence.is_away.lock().unwrap() = is_away;
}

#[tokio::test]
async fn a_key_that_opens_data_waits_for_a_person() {
    let bench = Bench::new(None).await;
    create(&bench).await.unwrap();
    let wrapped = wrap(&bench).await.unwrap();
    bench.back_up().await;
    let first = destroy(&bench, compromised(FIRST)).await.unwrap();

    let bench = bench.put_back().await;
    let refused = code(bench.open(&wrapped).await);
    assert_eq!(refused.as_deref(), Some("forbidden.state"));
    let waiting = bench.facade.undecided().unwrap();
    assert!(waiting.ends_with(first.content.id.as_str()), "{waiting}");
    // Nothing is destroyed without the person, and new data gets a new key.
    finish(&bench).await;
    assert_eq!(bench.evidence.destroyed.lock().unwrap().len(), 1);
    assert_eq!(wrap(&bench).await.unwrap().key.as_str(), SECOND);
    let bench = bench.restart().await;
    assert!(bench.facade.undecided().is_some());

    let again = destroy(&bench, compromised(FIRST)).await.unwrap();
    check_proof(&bench, &again).await;
    bench.facade.compare().await.unwrap();
    assert_eq!(bench.facade.undecided(), None);
    assert_eq!(wrap(&bench).await.unwrap().key.as_str(), SECOND);
}

#[tokio::test]
async fn the_end_of_a_ring_holds_for_its_earlier_versions() {
    let bench = Bench::new(None).await;
    create(&bench).await.unwrap();
    bench.back_up().await;
    destroy(&bench, compromised(FIRST)).await.unwrap();
    assert_eq!(create(&bench).await.unwrap(), SECOND);
    let erased = destroy(&bench, erasure()).await.unwrap();
    assert_eq!(erased.content.versions, [2]);

    // The copy has only the first version, and its data was to end as well.
    let bench = bench.put_back().await;
    assert_eq!(bench.facade.undecided(), None);
    finish(&bench).await;
    let again = last(&bench);
    assert_eq!(again.content.subject.to_string(), RING);
    assert_eq!(again.content.versions, [1]);
    assert_eq!(again.content.reason, Reason::DataSubjectErasure);
    assert_eq!(again.content.request, erased.content.id);
}

#[tokio::test]
async fn keys_that_never_end_are_rotated_before_the_comparison() {
    let bench = Bench::new(None).await;
    assert_eq!(published(&bench, CHECKPOINT).await, 2);
    for purpose in [CHECKPOINT, TOKENS] {
        bench.pass(purpose, "100 days").await;
    }
    bench.rest("6 minutes").await;
    set_away(&bench, true);
    let bench = bench.restart().await;
    // The instance before this one has just kept house.
    until(async || {
        bench.facade.keep_house().await.unwrap();
        published(&bench, CHECKPOINT).await == 4
    })
    .await;

    set_away(&bench, false);
    bench.facade.compare().await.unwrap();
    assert_eq!(published(&bench, TOKENS).await, 1);
    bench.facade.keep_house().await.unwrap();
    assert_eq!(published(&bench, TOKENS).await, 2);
}

#[tokio::test]
async fn an_answer_that_cannot_be_used_is_not_silence() {
    let bench = Bench::new(None).await;
    set_away(&bench, true);
    let bench = bench.restart().await;
    bench.sign("k02", TOKEN).await.unwrap();

    set_away(&bench, false);
    *bench.evidence.nameless.lock().unwrap() = vec![Id::generate()];
    for is_away in [false, true] {
        set_away(&bench, is_away);
        assert!(bench.facade.compare().await.is_err());
        let refused = code(bench.sign("k02", TOKEN).await);
        assert_eq!(refused.as_deref(), Some("halted.evidence"), "{is_away}");
    }
    let health = json!(bench.facade.health());
    assert_eq!(health["state"], "degraded");

    set_away(&bench, false);
    bench.evidence.nameless.lock().unwrap().clear();
    bench.facade.compare().await.unwrap();
    bench.sign("k02", TOKEN).await.unwrap();
}

#[tokio::test]
async fn an_administrator_can_say_what_an_old_entry_means() {
    let bench = Bench::new(None).await;
    let certificate = Id::generate();
    *bench.evidence.nameless.lock().unwrap() = vec![certificate.clone()];
    let unknown = code(bench.facade.compare().await);
    assert_eq!(unknown.as_deref(), Some("halted.evidence"));

    // The README has this statement.
    let named = format!(
        "INSERT INTO destruction_list (reference_hash, certificate, subject, reason) VALUES
            ('sha256:' || encode(sha256('{FIRST}'::bytea), 'hex'), '{certificate}', 'ring',
                'data_subject_erasure')"
    );
    bench.change(&named).await;
    bench.facade.compare().await.unwrap();
    assert_eq!(create(&bench).await.unwrap(), SECOND);
}

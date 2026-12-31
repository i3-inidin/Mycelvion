//! A key store that answers but does not have the keys of this database, such as a new one, or one
//! whose storage has not been put back yet. It says of every key that there is none.

use std::fs;

use k18_keys::domain::Refusal;
use mycelvion_contract::with_causes;
use mycelvion_jose_pq::PublicKey;
use mycelvion_wire::Timestamp;

use crate::bench::{Bench, call, code};
use crate::destruction::{FIRST, check_proof, create, destroy, erasure, wrap};

const JOURNAL: &str = "k18.journal";

/// Checks that the housekeeping says what is wrong with the key store.
fn check_reason(done: Result<(), Refusal>) {
    let refused = done.unwrap_err();
    assert_eq!(refused.code(), "halted.store");
    let reason = with_causes(&refused);
    assert!(
        reason.contains("the keys of this database") && reason.contains(JOURNAL),
        "{reason}"
    );
}

/// Returns the names of the keys of the journal that others can verify with.
async fn journal_keys(bench: &Bench) -> Vec<String> {
    let keys = bench.facade.verification_keys(JOURNAL, None).await;
    let keys = keys.unwrap();
    let names = keys.iter().map(PublicKey::key_id);
    names.map(str::to_owned).collect()
}

#[tokio::test]
async fn nothing_counts_as_destroyed_in_a_store_without_the_keys() {
    let bench = Bench::new(None).await;
    create(&bench).await.unwrap();
    let wrapped = wrap(&bench).await.unwrap();
    let is_kept = || {
        let keys = fs::read_to_string(bench.database.keys());
        keys.unwrap().contains(FIRST)
    };

    *bench.store.is_other.lock().unwrap() = true;
    let begun = destroy(&bench, erasure()).await.unwrap();
    assert_eq!(begun.content.state(Timestamp::now()), "requested");
    let later = "UPDATE destructions SET requested = requested - interval '2 minutes'";
    bench.change(later).await;
    for _ in 0..2 {
        check_reason(bench.facade.keep_house().await);
    }
    let k17 = call("k17");
    let known = bench.facade.certificate(&k17, &begun.content.id).await;
    assert_eq!(known.unwrap(), begun);
    let locked = code(bench.open(&wrapped).await);
    assert_eq!(locked.as_deref(), Some("forbidden.state"));

    // The right one is back, with the key that has to go.
    *bench.store.is_other.lock().unwrap() = false;
    assert!(is_kept());
    bench.facade.keep_house().await.unwrap();
    assert!(!is_kept());
    let known = bench.facade.certificate(&k17, &begun.content.id).await;
    check_proof(&bench, &known.unwrap()).await;
    let gone = code(bench.open(&wrapped).await);
    assert_eq!(gone.as_deref(), Some("forbidden.destroyed"));
}

#[tokio::test]
async fn a_store_without_the_keys_gets_no_new_ones() {
    let bench = Bench::new(None).await;
    let before = journal_keys(&bench).await;
    bench.pass(JOURNAL, "91 days").await;
    *bench.store.is_other.lock().unwrap() = true;
    check_reason(bench.facade.keep_house().await);
    assert_eq!(journal_keys(&bench).await, before);

    *bench.store.is_other.lock().unwrap() = false;
    bench.facade.keep_house().await.unwrap();
    assert_eq!(journal_keys(&bench).await.len(), 2 * before.len());
}

#[tokio::test]
async fn a_halted_key_of_the_journal_still_shows_the_right_store() {
    let bench = Bench::new(None).await;
    create(&bench).await.unwrap();
    bench.halts.set(&["k18.journal/classical@1", "k18.journal/post-quantum@1"]);
    bench.facade.keep_house().await.unwrap();
    let expected = ["k18.journal/classical@2", "k18.journal/post-quantum@2"];
    assert_eq!(journal_keys(&bench).await, expected);
    let erased = destroy(&bench, erasure()).await.unwrap();
    check_proof(&bench, &erased).await;
}

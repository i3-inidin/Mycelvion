//! A key store that answers but does not have the keys of this database, such as a new one, or one
//! whose storage has not been put back yet. It says of every key that there is none.

use std::fs;
use std::sync::Arc;

use k18_keys::domain::Refusal;
use k18_keys::domain::facade::CreateOrder;
use mycelvion_contract::with_causes;
use mycelvion_jose_pq::PublicKey;
use mycelvion_wire::Timestamp;

use crate::bench::{Bench, call, code};
use crate::destruction::{FIRST, check_proof, create, destroy, erasure, wrap};
use crate::postgres::TestDatabase;
use crate::stores::file;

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
    let known = known.unwrap();
    assert_eq!(known.content.state(Timestamp::now()), "requested");
    assert_eq!((known.signature, known.evidence), (None, None));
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
async fn nobody_gets_a_key_from_a_store_without_the_keys() {
    let bench = Bench::new(None).await;
    let k01 = call("k01");
    let order = CreateOrder {
        purpose: "k01.edge-tls".to_owned(),
        ring: None,
    };
    let edge = bench.facade.create(&k01, order).await.unwrap();
    let edge = edge.version.reference;
    *bench.store.is_other.lock().unwrap() = true;
    for refused in [
        code(create(&bench).await),
        code(bench.facade.rotate(&k01, &edge).await),
    ] {
        assert_eq!(refused.as_deref(), Some("halted.store"));
    }

    // Nothing of that is in the way when the right one is back.
    *bench.store.is_other.lock().unwrap() = false;
    assert_eq!(create(&bench).await.unwrap(), FIRST);
    let next = bench.facade.rotate(&k01, &edge).await.unwrap();
    assert_eq!(next.version.reference.version(), Some(2));
}

#[tokio::test]
async fn a_new_purpose_gets_no_key_in_a_store_without_the_keys() {
    let bench = Bench::new(None).await;
    // As after an update that brings a purpose with it.
    let forget = "DELETE FROM keys WHERE purpose = 'k18.secret'";
    bench.change(forget).await;
    let keys = bench.database.keys();
    fs::remove_file(&keys).unwrap();
    let bench = bench.restart().await;
    assert!(bench.facade.outage().is_some());
    assert!(!keys.exists());
}

#[tokio::test]
async fn two_stores_do_not_both_serve_after_the_first_start() {
    let database = Arc::new(TestDatabase::new().await);
    let start = |keys| Bench::start(Arc::clone(&database), Arc::default(), None, keys);
    let (one, other) = tokio::join!(start(database.keys()), start(file()));
    let mut serving = 0;
    for bench in [one, other] {
        let refused = code(bench.wrap().await);
        if bench.facade.outage().is_none() {
            assert_eq!(refused, None);
            serving += 1;
        } else {
            assert_eq!(refused.as_deref(), Some("halted.store"));
        }
    }
    assert_eq!(serving, 1);
}

#[tokio::test]
async fn a_new_database_does_not_take_over_the_keys_of_another() {
    let keys = Bench::new(None).await.database.keys();
    let database = Arc::new(TestDatabase::new().await);
    for _ in 0..2 {
        let database = Arc::clone(&database);
        let bench = Bench::start(database, Arc::default(), None, keys.clone()).await;
        let unserved = bench.facade.unserved().unwrap();
        assert!(unserved.contains("not from this database"), "{unserved}");
        let session = bench.database.open().await;
        let known = session.query_typed("SELECT key FROM keys", &[]).await;
        assert!(known.unwrap().is_empty());
    }
}

#[tokio::test]
async fn a_first_start_that_was_interrupted_goes_on() {
    let bench = Bench::new(None).await;
    let before = fs::read(bench.database.keys()).unwrap();
    // The store had the keys, and the instance ended before they were in the table.
    bench.change("DELETE FROM keys").await;
    let bench = bench.restart().await;
    assert_eq!(bench.facade.outage(), None);
    bench.wrap().await.unwrap();
    assert_eq!(fs::read(bench.database.keys()).unwrap(), before);
}

#[tokio::test]
async fn a_halted_key_of_the_journal_still_shows_the_right_store() {
    let bench = Bench::new(None).await;
    create(&bench).await.unwrap();
    let halted = ["k18.journal/classical@1", "k18.journal/post-quantum@1"];
    bench.halts.set(&halted);
    bench.facade.keep_house().await.unwrap();
    let expected = ["k18.journal/classical@2", "k18.journal/post-quantum@2"];
    assert_eq!(journal_keys(&bench).await, expected);
    let erased = destroy(&bench, erasure()).await.unwrap();
    check_proof(&bench, &erased).await;
}

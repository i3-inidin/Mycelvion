//! A signing key that was halted once never signs again, also with an older database (K18 LLD 4.7
//! and 6.2).

use std::sync::Arc;
use std::time::Duration;

use k18_keys::adapters::database::STEPS;
use k18_keys::adapters::evidence::EvidenceChain;
use k18_keys::domain::destruction_list::hash;
use k18_keys::domain::evidence::Evidence;
use k18_keys::domain::facade::{CreateOrder, SignOrder};
use k18_keys::domain::lock_list::Lock;
use k18_keys::domain::store::Input;
use mycelvion_jose_pq::Algorithm;
use mycelvion_store::Database;
use mycelvion_trust::local_kernel::LocalKernel;
use mycelvion_wire::{Hash, KeyRef, Timestamp};

use crate::bench::{Bench, call, code};
use crate::chain::writer;
use crate::postgres::TestDatabase;

const TOKENS: &str = "k19.action-token";
const FIRST: &str = "k19.action-token/post-quantum@1";
const SECOND: &str = "k19.action-token/post-quantum@2";
const THIRD: &str = "k19.action-token/post-quantum@3";

/// Returns the versions of whose locks the evidence chain knows.
fn told(bench: &Bench) -> Vec<String> {
    let locked = bench.evidence.locked.lock().unwrap();
    let versions = locked.iter().map(|lock| lock.version.to_string());
    versions.collect()
}

/// Lets K14 halt a key, and K18 deal with it, until the halt has ended.
async fn halt(bench: &Bench, version: &str) {
    bench.halts.set(&[version]);
    bench.facade.keep_house().await.unwrap();
    bench.halts.set(&[]);
}

/// Checks which version signs and is published, and that the others do neither.
async fn only(bench: &Bench, signs: &str, others: &[&str]) {
    bench.sign("k19", signs).await.unwrap();
    let keys = bench.facade.verification_keys(TOKENS, None).await.unwrap();
    assert!(keys.find(signs).is_some());
    for other in others {
        let refused = code(bench.sign("k19", other).await);
        assert_eq!(refused.as_deref(), Some("forbidden.state"), "{other}");
        assert!(keys.find(other).is_none(), "{other} is published");
    }
}

#[tokio::test]
async fn a_halted_key_stays_locked_after_a_restore() {
    let bench = Bench::new(None).await;
    bench.back_up().await;
    halt(&bench, FIRST).await;
    halt(&bench, SECOND).await;
    only(&bench, THIRD, &[FIRST, SECOND]).await;
    bench.facade.keep_house().await.unwrap();
    assert_eq!(told(&bench), [FIRST, SECOND]);

    // In the copy the first version works, and nobody has heard of another one.
    let bench = bench.put_back().await;
    let refused = code(bench.sign("k19", FIRST).await);
    assert_eq!(refused.as_deref(), Some("forbidden.state"));
    bench.facade.keep_house().await.unwrap();
    // The new key works as soon as the unit looks at the store the next time.
    bench.facade.look_after_store().await;
    only(&bench, THIRD, &[FIRST]).await;
    let unknown = code(bench.sign("k19", SECOND).await);
    assert_eq!(unknown.as_deref(), Some("invalid.not_found"));
    assert_eq!(told(&bench), [FIRST, SECOND]);
}

#[tokio::test]
async fn a_lock_does_not_wait_for_the_evidence_chain() {
    let bench = Bench::new(None).await;
    *bench.evidence.is_away.lock().unwrap() = true;
    bench.halts.set(&[FIRST]);
    let failed = code(bench.facade.keep_house().await);
    assert_eq!(failed.as_deref(), Some("halted.evidence"));
    bench.halts.set(&[]);
    only(&bench, SECOND, &[FIRST]).await;
    assert_eq!(told(&bench), [""; 0]);

    *bench.evidence.is_away.lock().unwrap() = false;
    for _ in 0..2 {
        bench.facade.keep_house().await.unwrap();
        assert_eq!(told(&bench), [FIRST]);
    }
}

#[tokio::test]
async fn no_signature_before_the_chain_was_read() {
    let bench = Bench::new(None).await;
    bench.rest("6 minutes").await;
    bench.back_up().await;
    halt(&bench, FIRST).await;
    *bench.evidence.is_away.lock().unwrap() = true;
    let bench = bench.put_back().await;
    for refused in [
        code(bench.sign("k19", FIRST).await),
        code(bench.facade.verification_keys(TOKENS, None).await),
    ] {
        assert_eq!(refused.as_deref(), Some("halted.evidence"));
    }
    bench.wrap().await.unwrap();
}

#[tokio::test]
async fn the_entrance_signs_before_the_chain_was_read() {
    let bench = Bench::new(None).await;
    let k01 = call("k01");
    let purpose = "k01.edge-tls".to_owned();
    let order = CreateOrder {
        purpose: purpose.clone(),
        ring: None,
    };
    let key = bench.facade.create(&k01, order).await.unwrap();
    bench.rest("6 minutes").await;
    *bench.evidence.is_away.lock().unwrap() = true;
    let bench = bench.restart().await;
    // Whatever else signs with this algorithm waits.
    let receipts = bench.facade.verification_keys("k11.receipt", None).await;
    assert_eq!(code(receipts).as_deref(), Some("halted.evidence"));
    let order = SignOrder {
        purpose,
        keys: vec![(Algorithm::Es256, Some(key.version.reference))],
        inputs: vec![Input::Hash(Hash::sha256(b"handshake"))],
    };
    bench.facade.sign(&k01, order).await.unwrap();
}

#[tokio::test]
async fn the_chain_cannot_lock_a_key_that_opens_data() {
    let bench = Bench::new(None).await;
    let wrapped = bench.wrap().await.unwrap();
    let version = wrapped.key.clone();
    let at = Timestamp::now();
    *bench.evidence.locked.lock().unwrap() = vec![Lock { version, at }];
    let refused = code(bench.facade.compare().await);
    assert_eq!(refused.as_deref(), Some("halted.evidence"));
    bench.open(&wrapped).await.unwrap();

    // Nothing of it stays here when a new version of the program knows the entry.
    bench.evidence.locked.lock().unwrap().clear();
    bench.facade.compare().await.unwrap();
}

#[tokio::test]
async fn a_program_that_knows_no_locks_leaves_them_to_the_next_one() {
    let database = TestDatabase::new().await;
    let access = database.access(database.sign_in()).await;
    Database::open(access, &STEPS[..5]).await.unwrap();
    let compared = "INSERT INTO comparison (until, running) VALUES (now(), now())";
    let session = database.open().await;
    session.batch_execute(compared).await.unwrap();
    let evidence = Bench::new(None).await.evidence;
    *evidence.locked.lock().unwrap() = vec![Lock {
        version: KeyRef::parse(FIRST).unwrap(),
        at: Timestamp::now().before(Duration::from_hours(2)),
    }];
    let keys = database.keys();
    let bench = Bench::start(Arc::new(database), evidence, None, keys).await;
    let unknown = code(bench.sign("k19", FIRST).await);
    assert_eq!(unknown.as_deref(), Some("invalid.not_found"));
    bench.sign("k19", SECOND).await.unwrap();
}

#[tokio::test]
async fn a_start_without_k13_waits_when_something_is_left_to_lock() {
    let bench = Bench::new(None).await;
    let listed = format!(
        "INSERT INTO lock_list SELECT reference_hash FROM keys
            WHERE key || '@' || version = '{FIRST}'"
    );
    bench.change(&listed).await;
    *bench.evidence.is_away.lock().unwrap() = true;
    let bench = bench.restart().await;
    let refused = code(bench.sign("k19", FIRST).await);
    assert_eq!(refused.as_deref(), Some("halted.evidence"));
}

#[tokio::test]
async fn the_chain_gives_a_lock_back_in_every_epoch() {
    let kernel = LocalKernel::start().await.unwrap();
    let chain = EvidenceChain::new(writer(&kernel, "k18").await);
    let lock = Lock {
        version: KeyRef::parse(FIRST).unwrap(),
        at: Timestamp::now(),
    };
    chain.locked(&lock).await.unwrap();
    kernel.chain.begin_epoch();
    let found = chain.locks(None).await.unwrap();
    assert_eq!(found, [hash(&lock.version)]);
}

//! A database that was put back does not bring keys back that are destroyed (K18 LLD 6.2).

use std::sync::atomic::Ordering;
use std::time::Duration;

use k18_keys::adapters::evidence::EvidenceChain;
use k18_keys::domain::destruction::{Destruction, Reason, Subject};
use k18_keys::domain::evidence::Evidence;
use k18_keys::domain::facade::DestroyOrder;
use mycelvion_trust::local_kernel::LocalKernel;
use mycelvion_wire::{Id, KeyRef, Timestamp};
use serde_json::json;

use crate::bench::{Bench, call, code};
use crate::chain::writer;
use crate::destruction::{FIRST, SECOND, check_proof, compromised, create, destroy, erasure, wrap};
use crate::running::until;
use crate::sections::checkpoint;

const TOKENS: &str = "k02.access-token";
const OLD_TOKEN: &str = "k02.access-token/post-quantum@1";
const NEW_TOKEN: &str = "k02.access-token/post-quantum@2";

/// Lets K18 finish what it has begun.
pub async fn finish(bench: &Bench) {
    let later = "UPDATE destructions SET requested = requested - interval '2 minutes'";
    bench.change(later).await;
    bench.facade.keep_house().await.unwrap();
}

/// Returns the name of the third version of the ring.
fn third() -> String {
    FIRST.replace("@1", "@3")
}

/// Returns the last destruction that the evidence chain has.
pub fn last(bench: &Bench) -> Destruction {
    let destroyed = bench.evidence.destroyed.lock().unwrap();
    destroyed.last().unwrap().clone()
}

/// Returns the certificate of the last destruction as it is now. The chain has got it without its
/// place there.
pub async fn certified(bench: &Bench) -> Destruction {
    let id = last(bench).content.id;
    let certificate = bench.facade.certificate(&call("k17"), &id).await;
    certificate.unwrap()
}

#[tokio::test]
async fn an_erased_ring_stays_erased() {
    let bench = Bench::new(None).await;
    create(&bench).await.unwrap();
    let wrapped = wrap(&bench).await.unwrap();
    bench.back_up().await;
    let first = destroy(&bench, erasure()).await.unwrap();

    let bench = bench.put_back().await;
    for refused in [
        code(bench.open(&wrapped).await),
        code(wrap(&bench).await),
        code(create(&bench).await),
    ] {
        assert_eq!(refused.as_deref(), Some("forbidden.state"));
    }
    // A ring that is about to end gets no successor.
    bench.facade.keep_house().await.unwrap();
    finish(&bench).await;
    let refused = code(bench.open(&wrapped).await);
    assert_eq!(refused.as_deref(), Some("forbidden.destroyed"));
    let again = certified(&bench).await;
    assert_ne!(again.content.id, first.content.id);
    assert_eq!(again.content.subject, first.content.subject);
    assert_eq!(again.content.versions, [1]);
    assert_eq!(again.content.reason, Reason::DataSubjectErasure);
    assert_eq!(again.content.request, first.content.id);
    assert!(again.content.backup_free_from >= first.content.backup_free_from);
    check_proof(&bench, &again).await;
    let gone = code(wrap(&bench).await);
    assert_eq!(gone.as_deref(), Some("invalid.not_found"));

    bench.facade.compare().await.unwrap();
    assert_eq!(bench.evidence.destroyed.lock().unwrap().len(), 2);
    assert_eq!(create(&bench).await.unwrap(), SECOND);
    wrap(&bench).await.unwrap();
}

#[tokio::test]
async fn the_number_of_a_destroyed_version_is_not_used_again() {
    let bench = Bench::new(None).await;
    // The copy has never heard of the ring.
    bench.back_up().await;
    for version in [FIRST, SECOND] {
        assert_eq!(create(&bench).await.unwrap(), version);
        destroy(&bench, erasure()).await.unwrap();
    }
    let bench = bench.put_back().await;
    assert_eq!(create(&bench).await.unwrap(), third());
}

#[tokio::test]
async fn the_number_of_a_lost_version_is_not_used_again() {
    let bench = Bench::new(None).await;
    bench.back_up().await;
    let numbers = |bench: &Bench, now| bench.numbers.store(now, Ordering::Relaxed);
    numbers(&bench, 100);
    let lost = create(&bench).await.unwrap();
    assert_eq!(lost, FIRST.replace("@1", "@100"));

    // Neither the database nor the evidence chain can say that there was such a version.
    let bench = bench.put_back().await;
    numbers(&bench, 101);
    assert_eq!(create(&bench).await.unwrap(), FIRST.replace("@1", "@101"));
    // A clock that is behind does not matter as long as the table knows the last one.
    numbers(&bench, 50);
    bench.halts.set(&[&FIRST.replace("@1", "@101")]);
    bench.facade.keep_house().await.unwrap();
    let next = wrap(&bench).await.unwrap().key;
    assert_eq!(next.as_str(), FIRST.replace("@1", "@102"));
}

#[tokio::test]
async fn the_next_version_leaves_out_a_destroyed_one() {
    let bench = Bench::new(None).await;
    create(&bench).await.unwrap();
    bench.back_up().await;
    bench.halts.set(&[FIRST]);
    bench.facade.keep_house().await.unwrap();
    assert_eq!(wrap(&bench).await.unwrap().key.as_str(), SECOND);
    destroy(&bench, compromised(SECOND)).await.unwrap();

    // The copy has only the first version, which gets its successor again.
    let bench = bench.put_back().await;
    wrap(&bench).await.unwrap();
    bench.halts.set(&[FIRST]);
    bench.facade.keep_house().await.unwrap();
    assert_eq!(wrap(&bench).await.unwrap().key.as_str(), third());
}

#[tokio::test]
async fn a_replaced_key_leaves_its_place_to_the_next_one() {
    let bench = Bench::new(None).await;
    bench.back_up().await;
    bench.pass(TOKENS, "30 days").await;
    bench.facade.keep_house().await.unwrap();
    bench.pass(TOKENS, "49 hours 1 minute").await;
    bench.facade.keep_house().await.unwrap();
    assert_eq!(last(&bench).content.subject.to_string(), OLD_TOKEN);

    // In the copy the first version is the active one.
    let bench = bench.put_back().await;
    let refused = code(bench.sign("k02", OLD_TOKEN).await);
    assert_eq!(refused.as_deref(), Some("forbidden.state"));
    let keys = bench.facade.verification_keys(TOKENS, None).await;
    assert_eq!(keys.unwrap().iter().count(), 0);
    bench.facade.keep_house().await.unwrap();
    let keys = bench.facade.verification_keys(TOKENS, None).await;
    let keys = keys.unwrap();
    assert!(keys.find(NEW_TOKEN).unwrap().is_active());
    assert_eq!(keys.iter().count(), 1);
    finish(&bench).await;
    let again = last(&bench);
    assert_eq!(again.content.subject, Subject::parse(OLD_TOKEN).unwrap());
    assert_eq!(again.content.reason, Reason::Replacement);
}

#[tokio::test]
async fn what_can_end_waits_until_the_chain_was_read() {
    let bench = Bench::new(None).await;
    create(&bench).await.unwrap();
    let wrapped = wrap(&bench).await.unwrap();
    bench.rest("6 minutes").await;
    bench.back_up().await;
    destroy(&bench, erasure()).await.unwrap();
    *bench.evidence.is_away.lock().unwrap() = true;

    let bench = bench.put_back().await;
    // K13 needs its key to answer at all.
    checkpoint(&bench).await;
    bench.wrap().await.unwrap();
    let k13 = call("k13");
    let first = KeyRef::parse(FIRST).unwrap();
    for refused in [
        code(bench.open(&wrapped).await),
        code(wrap(&bench).await),
        code(create(&bench).await),
        code(destroy(&bench, erasure()).await),
        code(bench.sign("k02", OLD_TOKEN).await),
        code(bench.facade.describe(&k13, &first).await),
        code(bench.facade.verification_keys(TOKENS, None).await),
        code(bench.facade.all_verification_keys().await),
    ] {
        assert_eq!(refused.as_deref(), Some("halted.evidence"));
    }
    let health = json!(bench.facade.health());
    assert_eq!(health["state"], "degraded");
    // The key store has no part in it.
    assert_eq!(health["adapters"][0]["state"], "ready");
    assert_eq!(bench.facade.unserved(), None);

    *bench.evidence.is_away.lock().unwrap() = false;
    bench.facade.compare().await.unwrap();
    bench.facade.look_after_store().await;
    assert_eq!(json!(bench.facade.health())["state"], "ready");
    bench.sign("k02", OLD_TOKEN).await.unwrap();
    let refused = code(bench.open(&wrapped).await);
    assert_eq!(refused.as_deref(), Some("forbidden.state"));
}

#[tokio::test]
async fn a_restart_without_k13_stops_nobody() {
    let bench = Bench::new(None).await;
    // K13 may have been away for a while already.
    let away = "UPDATE comparison SET until = until - interval '10 minutes'";
    bench.change(away).await;
    *bench.evidence.is_away.lock().unwrap() = true;

    let mut bench = bench.restart().await;
    bench.sign("k02", OLD_TOKEN).await.unwrap();
    create(&bench).await.unwrap();
    let wrapped = wrap(&bench).await.unwrap();
    let health = json!(bench.facade.health());
    assert_eq!(health["state"], "degraded");
    let reason = health["reason"].as_str().unwrap();
    assert!(reason.starts_with("not compared yet"), "{reason}");

    // The database is in use as long as an instance works with it.
    let later = "UPDATE comparison SET running = running - interval '3 minutes'";
    for _ in 0..2 {
        bench.change(later).await;
        bench = bench.restart().await;
    }
    bench.open(&wrapped).await.unwrap();

    *bench.evidence.is_away.lock().unwrap() = false;
    bench.facade.compare().await.unwrap();
    bench.open(&wrapped).await.unwrap();
    assert_eq!(json!(bench.facade.health())["state"], "ready");
}

#[tokio::test]
async fn a_start_without_k13_waits_when_the_database_was_not_in_use() {
    let mut bench = Bench::new(None).await;
    *bench.evidence.is_away.lock().unwrap() = true;
    // An older time can be that of a backup, and one that has not come yet says nothing.
    for (column, change) in [
        ("running", "-6 minutes"),
        ("running", "1 hour"),
        ("until", "1 hour"),
    ] {
        let clock = "clock_timestamp()";
        let change = format!(
            "UPDATE comparison SET running = {clock}, until = {clock} - interval '1 minute';
            UPDATE comparison SET {column} = {clock} + interval '{change}'"
        );
        bench.change(&change).await;
        bench = bench.restart().await;
        let refused = code(bench.sign("k02", OLD_TOKEN).await);
        assert_eq!(refused.as_deref(), Some("halted.evidence"), "{change}");
    }

    // Nobody knows what is missing since a time that has not come, so everything is read.
    *bench.evidence.is_away.lock().unwrap() = false;
    bench.facade.compare().await.unwrap();
    assert_eq!(*bench.evidence.since.lock().unwrap(), None);
    bench.facade.compare().await.unwrap();
    assert!(bench.evidence.since.lock().unwrap().is_some());
    bench.sign("k02", OLD_TOKEN).await.unwrap();
}

#[tokio::test]
async fn a_start_without_k13_waits_when_something_is_left_to_destroy() {
    let bench = Bench::new(None).await;
    let listed = format!(
        "INSERT INTO destruction_list
            SELECT reference_hash, '{}', 'key', 'replacement' FROM keys
            WHERE key || '@' || version = '{OLD_TOKEN}'",
        Id::generate()
    );
    bench.change(&listed).await;
    *bench.evidence.is_away.lock().unwrap() = true;
    let bench = bench.restart().await;
    let refused = code(bench.sign("k02", OLD_TOKEN).await);
    assert_eq!(refused.as_deref(), Some("halted.evidence"));
}

#[tokio::test]
async fn during_a_halt_a_key_is_locked_and_not_destroyed() {
    let bench = Bench::new(None).await;
    create(&bench).await.unwrap();
    bench.back_up().await;
    destroy(&bench, erasure()).await.unwrap();

    *bench.halts.is_everything.lock().unwrap() = true;
    bench.database.put_back().await;
    until(async || bench.facade.compare().await.is_ok()).await;
    let refused = code(wrap(&bench).await);
    assert_eq!(refused.as_deref(), Some("forbidden.state"));
    finish(&bench).await;
    assert_eq!(bench.evidence.destroyed.lock().unwrap().len(), 1);
    *bench.halts.is_everything.lock().unwrap() = false;
    bench.facade.keep_house().await.unwrap();
    assert_eq!(bench.evidence.destroyed.lock().unwrap().len(), 2);
}

#[tokio::test]
async fn a_database_that_is_put_back_under_the_unit_is_noticed() {
    let bench = Bench::new(None).await;
    create(&bench).await.unwrap();
    let wrapped = wrap(&bench).await.unwrap();
    let before = Timestamp::now();
    bench.back_up().await;
    // As long as nothing was put back, K13 may be away for a while.
    *bench.evidence.is_away.lock().unwrap() = true;
    assert!(bench.facade.compare().await.is_err());
    bench.open(&wrapped).await.unwrap();
    *bench.evidence.is_away.lock().unwrap() = false;
    destroy(&bench, erasure()).await.unwrap();

    bench.database.put_back().await;
    *bench.evidence.is_away.lock().unwrap() = true;
    // The first questions can still find an old connection.
    until(async || {
        let compared = code(bench.facade.compare().await);
        let opened = code(bench.open(&wrapped).await);
        compared.as_deref() == Some("halted.provider")
            && opened.as_deref() == Some("halted.evidence")
    })
    .await;
    *bench.evidence.is_away.lock().unwrap() = false;
    bench.facade.compare().await.unwrap();
    // The comparison begins where the copy ends, and an hour before.
    let asked = bench.evidence.since.lock().unwrap().unwrap();
    assert!(asked.after(Duration::from_hours(1)) <= before, "{asked}");
    let refused = code(bench.open(&wrapped).await);
    assert_eq!(refused.as_deref(), Some("forbidden.state"));
}

#[tokio::test]
async fn a_restore_is_noticed_although_the_numbers_cannot_be_read() {
    let bench = Bench::new(None).await;
    create(&bench).await.unwrap();
    let wrapped = wrap(&bench).await.unwrap();
    bench.back_up().await;
    destroy(&bench, erasure()).await.unwrap();

    bench.database.put_back().await;
    // The highest number belongs to something that is no key.
    let broken = "INSERT INTO keys (key, version, purpose, algorithm, store, store_id, created,
            active_from, follows)
        VALUES ('no key', 2000000000, 'none', 'A256GCM', 'none', 'none', now(), now(), 0)";
    bench.change(broken).await;
    *bench.evidence.is_away.lock().unwrap() = true;
    until(async || {
        let compared = code(bench.facade.compare().await);
        let opened = code(bench.open(&wrapped).await);
        compared.as_deref() == Some("halted.provider")
            && opened.as_deref() == Some("halted.evidence")
    })
    .await;

    // The comparison goes on without it, and nothing is said that nobody knows.
    *bench.evidence.is_away.lock().unwrap() = false;
    bench.facade.compare().await.unwrap();
    assert_eq!(bench.facade.early_number(), None);
    let refused = code(bench.open(&wrapped).await);
    assert_eq!(refused.as_deref(), Some("forbidden.state"));
}

#[tokio::test]
async fn an_old_entry_counts_when_the_database_has_its_certificate() {
    let bench = Bench::new(None).await;
    create(&bench).await.unwrap();
    let erased = destroy(&bench, erasure()).await.unwrap();
    *bench.evidence.nameless.lock().unwrap() = vec![erased.content.id];
    bench.facade.compare().await.unwrap();
    bench.evidence.nameless.lock().unwrap().push(Id::generate());
    let unknown = code(bench.facade.compare().await);
    assert_eq!(unknown.as_deref(), Some("halted.evidence"));
}

#[tokio::test]
async fn a_destruction_that_was_only_begun_ends_with_its_proof_again() {
    let bench = Bench::new(None).await;
    create(&bench).await.unwrap();
    *bench.store.is_stuck.lock().unwrap() = true;
    let request = Id::generate();
    let order = || DestroyOrder {
        request: request.clone(),
        ..erasure()
    };
    let begun = destroy(&bench, order()).await.unwrap();
    assert!(begun.content.executed.is_none());
    bench.back_up().await;
    *bench.store.is_stuck.lock().unwrap() = false;
    finish(&bench).await;
    let first = last(&bench);

    let bench = bench.put_back().await;
    finish(&bench).await;
    let second = last(&bench);
    assert_eq!(first.content.id, second.content.id);
    assert!(first.content.executed < second.content.executed);
    assert!(first.content.backup_free_from < second.content.backup_free_from);
    // Whoever has asked for it gets the certificate that holds now.
    let answer = destroy(&bench, order()).await.unwrap();
    assert_eq!(answer.content, second.content);
    check_proof(&bench, &answer).await;

    // The evidence chain takes both, and each of them only once.
    let kernel = LocalKernel::start().await.unwrap();
    let chain = EvidenceChain::new(writer(&kernel, "k18").await);
    let versions = first.content.keys().unwrap();
    let places = [&first, &second, &second].map(|each| chain.destroyed(each, &versions));
    let [first, second, repeated] = places;
    let first = first.await.unwrap();
    let second = second.await.unwrap();
    assert_ne!(first, second);
    assert_eq!(second, repeated.await.unwrap());
}

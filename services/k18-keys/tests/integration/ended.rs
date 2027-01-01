//! The end of a ring holds for versions that K18 does not know, and for none that is made later
//! (K18 LLD 4.8).

use std::sync::atomic::Ordering;

use k18_keys::domain::destruction::{Destruction, Reason};
use k18_keys::domain::destruction_list::{End, Extent, Proven};
use k18_keys::domain::facade::Wrapped;
use mycelvion_wire::{Hash, Id, KeyRef};

use crate::bench::{Bench, code};
use crate::destruction::{
    FIRST, RING, check_proof, compromised, create, destroy, erasure, told, wrap,
};
use crate::restore::{finish, last};
use crate::returned::set_away;

/// Lets the database lose a version of the ring, as a restore of an older backup does.
const LOSE: &str = "DELETE FROM keys WHERE purpose = 'k13.person' AND version = ";

/// Returns the reference of a version of the ring.
fn version(number: u32) -> String {
    FIRST.replace("@1", &format!("@{number}"))
}

/// Lets K13 create the ring in a minute, and wrap a data key with it.
async fn create_at(bench: &Bench, minute: u32) -> Wrapped {
    bench.numbers.store(minute, Ordering::Relaxed);
    assert_eq!(create(bench).await.unwrap(), version(minute));
    wrap(bench).await.unwrap()
}

/// Lets K17 end the ring in a minute.
async fn end_at(bench: &Bench, minute: u32) -> Destruction {
    bench.numbers.store(minute, Ordering::Relaxed);
    destroy(bench, erasure()).await.unwrap()
}

#[tokio::test]
async fn a_ring_that_k18_does_not_know_ends_and_can_be_created_later() {
    let bench = Bench::new(None).await;
    let unknown = code(destroy(&bench, compromised(RING)).await);
    assert_eq!(unknown.as_deref(), Some("invalid.not_found"));
    bench.holds.set(&["k13"]);
    let held = code(destroy(&bench, erasure()).await);
    assert_eq!(held.as_deref(), Some("conflict.legal_hold"));
    bench.holds.set(&[]);

    let ended = end_at(&bench, 100).await;
    assert_eq!(ended.content.versions, [] as [u32; 0]);
    assert_eq!(ended.content.until, Some(98));
    check_proof(&bench, &ended).await;
    assert_eq!(told(&bench), [RING]);

    // It is made in the same minute, and the end does not hold for it, also after a restore.
    let wrapped = create_at(&bench, 100).await;
    bench.facade.compare().await.unwrap();
    bench.back_up().await;
    let bench = bench.put_back().await;
    finish(&bench).await;
    bench.open(&wrapped).await.unwrap();
    assert_eq!(told(&bench), [RING]);
}

#[tokio::test]
async fn a_ring_that_was_lost_stays_ended_when_it_comes_back() {
    let bench = Bench::new(None).await;
    let wrapped = create_at(&bench, 100).await;
    bench.back_up().await;
    // An older backup does not have the ring.
    bench.change(&format!("{LOSE} 100")).await;
    let missing = code(bench.open(&wrapped).await);
    assert_eq!(missing.as_deref(), Some("invalid.not_found"));
    let ended = end_at(&bench, 200).await;
    assert_eq!(ended.content.versions, [] as [u32; 0]);
    assert_eq!(ended.content.until, Some(198));
    // Its owner can give up what it has sealed.
    let gone = code(bench.open(&wrapped).await);
    assert_eq!(gone.as_deref(), Some("forbidden.destroyed"));

    let bench = bench.put_back().await;
    bench.numbers.store(300, Ordering::Relaxed);
    let refused = code(bench.open(&wrapped).await);
    assert_eq!(refused.as_deref(), Some("forbidden.state"));
    finish(&bench).await;
    let again = last(&bench);
    assert_eq!(again.content.versions, [100]);
    // The end is that of the first time, and not one of the repeat.
    assert_eq!(again.content.until, Some(198));
    assert_eq!(again.content.request, ended.content.id);
    let gone = code(bench.open(&wrapped).await);
    assert_eq!(gone.as_deref(), Some("forbidden.destroyed"));
}

#[tokio::test]
async fn an_end_also_holds_for_a_newer_version_that_was_lost() {
    let bench = Bench::new(None).await;
    create_at(&bench, 10).await;
    let first = end_at(&bench, 20).await;
    let wrapped = create_at(&bench, 100).await;
    bench.back_up().await;
    bench.change(&format!("{LOSE} 100")).await;
    // What is left is destroyed already, but its certificate says nothing about the lost version.
    let ended = end_at(&bench, 200).await;
    assert_ne!(ended.content.id, first.content.id);
    assert_eq!(ended.content.versions, [10]);
    assert_eq!(ended.content.until, Some(198));

    let bench = bench.put_back().await;
    finish(&bench).await;
    assert_eq!(last(&bench).content.versions, [100]);
    let gone = code(bench.open(&wrapped).await);
    assert_eq!(gone.as_deref(), Some("forbidden.destroyed"));
}

#[tokio::test]
async fn a_later_version_lives_beside_one_that_ends_again() {
    let bench = Bench::new(None).await;
    let old = create_at(&bench, 10).await;
    let replaced = version(10);
    bench.halts.set(&[&replaced]);
    bench.numbers.store(100, Ordering::Relaxed);
    bench.facade.keep_house().await.unwrap();
    bench.halts.set(&[]);
    let new = wrap(&bench).await.unwrap();
    assert_eq!(new.key.as_str(), version(100));

    let key = KeyRef::parse(FIRST).unwrap().key().to_owned();
    let end = End {
        ring: Hash::sha256(key.as_bytes()),
        until: 98,
    };
    let certificate = Id::generate();
    bench.evidence.proven.lock().unwrap().push(Proven {
        certificate: certificate.clone(),
        subject: Extent::Ring,
        keys: Vec::new(),
        end: Some(end),
        reason: Reason::DataSubjectErasure,
    });
    bench.facade.compare().await.unwrap();
    finish(&bench).await;
    let again = last(&bench).content;
    assert_eq!((again.versions, again.until), (vec![10], Some(98)));
    assert_eq!(again.request, certificate);
    let gone = code(bench.open(&old).await);
    assert_eq!(gone.as_deref(), Some("forbidden.destroyed"));
    bench.open(&new).await.unwrap();
}

#[tokio::test]
async fn a_new_ring_gets_a_number_after_the_end_whatever_the_clock_says() {
    let bench = Bench::new(None).await;
    bench.back_up().await;
    end_at(&bench, 100).await;
    // The bound is known by the certificate, and after the restore only by the chain.
    bench.numbers.store(50, Ordering::Relaxed);
    assert_eq!(create(&bench).await.unwrap(), version(99));
    let bench = bench.put_back().await;
    bench.numbers.store(50, Ordering::Relaxed);
    assert_eq!(create(&bench).await.unwrap(), version(99));
}

#[tokio::test]
async fn no_ring_is_created_before_the_comparison() {
    let bench = Bench::new(None).await;
    let before = create_at(&bench, 10).await;
    destroy(&bench, erasure()).await.unwrap();
    set_away(&bench, true);
    let bench = bench.restart().await;
    // The database was just in use, which is enough for everything else.
    let gone = code(bench.open(&before).await);
    assert_eq!(gone.as_deref(), Some("forbidden.destroyed"));
    let refused = code(create(&bench).await);
    assert_eq!(refused.as_deref(), Some("halted.evidence"));

    set_away(&bench, false);
    bench.facade.compare().await.unwrap();
    create(&bench).await.unwrap();
}

//! The end of keys: by an erasure, after a compromise, and when nobody needs them any more.

use k18_keys::domain::Refusal;
use k18_keys::domain::destruction::{Destruction, Reason, Subject};
use k18_keys::domain::facade::{CreateOrder, DestroyOrder, WrapOrder, Wrapped};
use k18_keys::domain::rings::Ring;
use mycelvion_jose_pq::PublicKey;
use mycelvion_wire::{Hash, Id, Timestamp};
use serde_json::json;

use crate::bench::{BACKUPS, Bench, call, code};
use crate::postgres::TestDatabase;
use crate::running::watch;

pub const PERSON: &str = "p-01h2xcejqtf2nbrexx3vqjhp41";
const EXTERNAL: &str = "x-01h2xcejqtf2nbrexx3vqjhp41";
pub const RING: &str = "k13.person/p-01h2xcejqtf2nbrexx3vqjhp41/2026/standard";
pub const FIRST: &str = "k13.person/p-01h2xcejqtf2nbrexx3vqjhp41-2026-standard@1";
pub const SECOND: &str = "k13.person/p-01h2xcejqtf2nbrexx3vqjhp41-2026-standard@2";

/// Lets K13 create the ring.
pub async fn create(bench: &Bench) -> Result<String, Refusal> {
    let order = CreateOrder {
        purpose: "k13.person".to_owned(),
        ring: Some(Ring::parse(RING).unwrap()),
    };
    let created = bench.facade.create(&call("k13"), order).await?;
    Ok(created.version.reference.to_string())
}

/// Lets K13 wrap a new data key with the ring.
pub async fn wrap(bench: &Bench) -> Result<Wrapped, Refusal> {
    let order = WrapOrder {
        purpose: "k13.person".to_owned(),
        ring: Some(Ring::parse(RING).unwrap()),
        data_key: None,
        context: String::new(),
    };
    bench.facade.wrap(&call("k13"), order).await
}

/// Returns the order to erase the ring.
pub fn erasure() -> DestroyOrder {
    DestroyOrder {
        subject: Subject::parse(RING).unwrap(),
        reason: Reason::DataSubjectErasure,
        request: Id::generate(),
        hold_checked: Some(Timestamp::now()),
    }
}

/// Returns the order to destroy something that somebody else may know.
pub fn compromised(subject: &str) -> DestroyOrder {
    DestroyOrder {
        subject: Subject::parse(subject).unwrap(),
        reason: Reason::Compromise,
        hold_checked: None,
        ..erasure()
    }
}

/// Lets K17 have something destroyed.
pub async fn destroy(bench: &Bench, order: DestroyOrder) -> Result<Destruction, Refusal> {
    bench.facade.destroy(&call("k17"), order).await
}

/// Returns the name that the references of a ring have before the version.
fn ring_key(version: &str) -> &str {
    let (key, _) = version.split_once('@').unwrap();
    key
}

/// Checks that a destruction is done and proven.
pub async fn check_proof(bench: &Bench, destruction: &Destruction) {
    let content = &destruction.content;
    assert_eq!(content.state(Timestamp::now()), "executed");
    let end = content.executed.map(|time| time.after(BACKUPS));
    assert_eq!(content.backup_free_from, end);
    let statement = content.statement().unwrap();
    let signature = destruction.signature.as_ref().unwrap();
    bench.verifies(&statement, signature).await;
    assert!(destruction.evidence.is_some());
}

/// Returns what the evidence chain has heard of.
pub fn told(bench: &Bench) -> Vec<String> {
    let destroyed = bench.evidence.destroyed.lock().unwrap();
    let subjects = destroyed
        .iter()
        .map(|each| each.content.subject.to_string());
    subjects.collect()
}

#[tokio::test]
async fn an_erased_ring_opens_nothing_and_can_be_created_again() {
    let bench = Bench::new(None).await;
    let mut lost = Vec::new();
    for (number, version) in [(1_u32, FIRST), (2, SECOND)] {
        assert_eq!(create(&bench).await.unwrap(), version);
        let wrapped = wrap(&bench).await.unwrap();
        bench.open(&wrapped).await.unwrap();
        lost.push(wrapped);
        let erased = destroy(&bench, erasure()).await.unwrap();
        // The end of its data holds for all versions of the ring.
        let versions: Vec<u32> = (1..=number).collect();
        assert_eq!(erased.content.versions, versions);
        check_proof(&bench, &erased).await;
        for wrapped in &lost {
            let gone = code(bench.open(wrapped).await);
            assert_eq!(gone.as_deref(), Some("forbidden.destroyed"));
        }
        let missing = code(wrap(&bench).await);
        assert_eq!(missing.as_deref(), Some("invalid.not_found"));
    }
    assert_eq!(told(&bench), [RING; 2]);
    assert_eq!(*bench.holds.asked.lock().unwrap(), [PERSON; 2]);
}

#[tokio::test]
async fn a_repeat_destroys_nothing_more() {
    let bench = Bench::new(None).await;
    create(&bench).await.unwrap();
    let request = Id::generate();
    let order = || DestroyOrder {
        request: request.clone(),
        ..erasure()
    };
    let first = destroy(&bench, order()).await.unwrap();
    create(&bench).await.unwrap();
    assert_eq!(destroy(&bench, order()).await.unwrap(), first);
    wrap(&bench).await.unwrap();
    assert_eq!(told(&bench), [RING]);

    let next = destroy(&bench, erasure()).await.unwrap();
    assert_eq!(next.content.versions, [1, 2]);
    assert_eq!(destroy(&bench, order()).await.unwrap(), first);
}

#[tokio::test]
async fn what_is_destroyed_already_has_the_certificate_of_the_last_time() {
    let bench = Bench::new(None).await;
    let never = code(destroy(&bench, compromised(RING)).await);
    assert_eq!(never.as_deref(), Some("invalid.not_found"));
    for version in [FIRST, SECOND] {
        assert_eq!(create(&bench).await.unwrap(), version);
        let last = destroy(&bench, erasure()).await.unwrap();
        // The end of the ring is also the end of its version, whoever asks for it.
        for subject in [RING, version] {
            let known = destroy(&bench, compromised(subject)).await.unwrap();
            assert_eq!(known, last);
        }
        // But a restore can have lost a later version since, so the next end of data is a new one.
        let next = destroy(&bench, erasure()).await.unwrap();
        assert_ne!(next.content.id, last.content.id);
        assert_eq!(next.content.versions, last.content.versions);
        check_proof(&bench, &next).await;
    }
    assert_eq!(told(&bench), [RING; 4]);
}

#[tokio::test]
async fn a_ring_whose_versions_went_one_by_one_gets_its_certificate() {
    let bench = Bench::new(None).await;
    create(&bench).await.unwrap();
    bench.halts.set(&[FIRST]);
    bench.facade.keep_house().await.unwrap();
    bench.halts.set(&[]);
    for version in [FIRST, SECOND] {
        destroy(&bench, compromised(version)).await.unwrap();
    }

    // Both are gone, but only the end of the ring says that its data ends.
    let ended = destroy(&bench, erasure()).await.unwrap();
    assert_eq!(ended.content.subject, Subject::parse(RING).unwrap());
    assert_eq!(ended.content.reason, Reason::DataSubjectErasure);
    assert_eq!(ended.content.versions, [1, 2]);
    check_proof(&bench, &ended).await;
    assert_eq!(told(&bench), [FIRST, SECOND, RING]);

    // It says nothing about a version that came after it.
    create(&bench).await.unwrap();
    let third = FIRST.replace("@1", "@3");
    destroy(&bench, compromised(&third)).await.unwrap();
    let ended = destroy(&bench, erasure()).await.unwrap();
    assert_eq!(ended.content.versions, [1, 2, 3]);
}

#[tokio::test]
async fn a_legal_hold_also_counts_for_a_ring_whose_versions_are_gone() {
    let bench = Bench::new(None).await;
    create(&bench).await.unwrap();
    destroy(&bench, compromised(FIRST)).await.unwrap();
    bench.holds.set(&["k13"]);
    // A backup can still have the key. After the end of the ring a restore would end its data, too.
    let held = code(destroy(&bench, erasure()).await);
    assert_eq!(held.as_deref(), Some("conflict.legal_hold"));
}

#[tokio::test]
async fn an_order_that_does_not_fit_destroys_nothing() {
    let bench = Bench::new(None).await;
    create(&bench).await.unwrap();
    let without_question = DestroyOrder {
        hold_checked: None,
        ..erasure()
    };
    let part_of_a_ring = DestroyOrder {
        subject: Subject::parse(FIRST).unwrap(),
        ..erasure()
    };
    for (caller, order, expected) in [
        ("k12", erasure(), "forbidden.rule"),
        ("k17", without_question, "invalid.request"),
        ("k17", part_of_a_ring, "invalid.request"),
        ("k17", compromised("k02.data/main@1"), "forbidden.rule"),
        ("k17", compromised(SECOND), "invalid.not_found"),
    ] {
        let refused = bench.facade.destroy(&call(caller), order).await;
        assert_eq!(code(refused).as_deref(), Some(expected), "{caller}");
    }
    wrap(&bench).await.unwrap();
}

#[tokio::test]
async fn a_legal_hold_keeps_the_ring_of_its_holder() {
    let bench = Bench::new(None).await;
    create(&bench).await.unwrap();
    bench.holds.set(&["k02", "k13"]);
    let held = code(destroy(&bench, erasure()).await);
    assert_eq!(held.as_deref(), Some("conflict.legal_hold"));
    wrap(&bench).await.unwrap();
    bench.holds.set(&["k02", "k12"]);
    destroy(&bench, erasure()).await.unwrap();
}

#[tokio::test]
async fn without_an_answer_of_k17_no_data_ends() {
    let bench = Bench::new(None).await;
    create(&bench).await.unwrap();
    *bench.holds.is_away.lock().unwrap() = true;
    let unknown = code(destroy(&bench, erasure()).await);
    assert_eq!(unknown.as_deref(), Some("halted.provider"));
    wrap(&bench).await.unwrap();
    // A key that somebody else may know protects nothing, so no hold can keep it.
    destroy(&bench, compromised(RING)).await.unwrap();
}

#[tokio::test]
async fn nothing_is_destroyed_without_an_entry_in_the_journal() {
    let bench = Bench::new(None).await;
    create(&bench).await.unwrap();
    *bench.journal.left.lock().unwrap() = 0;
    let refused = code(destroy(&bench, erasure()).await);
    assert_eq!(refused.as_deref(), Some("halted.journal"));
    *bench.journal.left.lock().unwrap() = u32::MAX;
    wrap(&bench).await.unwrap();
}

#[tokio::test]
async fn what_does_not_work_at_once_is_done_later() {
    let bench = Bench::new(None).await;
    create(&bench).await.unwrap();
    let old = wrap(&bench).await.unwrap();
    *bench.store.is_stuck.lock().unwrap() = true;
    let begun = destroy(&bench, erasure()).await.unwrap();
    assert_eq!(begun.content.state(Timestamp::now()), "requested");
    assert_eq!((&begun.signature, &begun.evidence), (&None, &None));
    for refused in [code(bench.open(&old).await), code(create(&bench).await)] {
        assert_eq!(refused.as_deref(), Some("forbidden.state"));
    }

    *bench.store.is_stuck.lock().unwrap() = false;
    *bench.evidence.is_away.lock().unwrap() = true;
    let k17 = call("k17");
    let known = async || {
        let known = bench.facade.certificate(&k17, &begun.content.id);
        known.await.unwrap()
    };
    bench.facade.keep_house().await.unwrap();
    assert_eq!(known().await, begun, "its own instance may still be at it");
    let later = "UPDATE destructions SET requested = requested - interval '2 minutes'";
    bench.change(later).await;
    let away = code(bench.facade.keep_house().await);
    assert_eq!(away.as_deref(), Some("halted.evidence"));
    let executed = known().await;
    assert_eq!(executed.content.state(Timestamp::now()), "executed");
    assert_eq!(executed.evidence, None);

    *bench.evidence.is_away.lock().unwrap() = false;
    bench.facade.keep_house().await.unwrap();
    let done = known().await;
    assert_eq!(done.content, executed.content);
    check_proof(&bench, &done).await;
    assert_eq!(told(&bench), [RING]);
}

#[tokio::test]
async fn one_version_goes_after_a_compromise() {
    let bench = Bench::new(None).await;
    create(&bench).await.unwrap();
    let old = wrap(&bench).await.unwrap();
    bench.halts.set(&[FIRST]);
    bench.facade.keep_house().await.unwrap();
    let new = wrap(&bench).await.unwrap();
    assert_eq!(new.key.as_str(), SECOND);
    let gone = destroy(&bench, compromised(FIRST)).await.unwrap();
    assert_eq!(gone.content.versions, [1]);
    check_proof(&bench, &gone).await;
    bench.halts.set(&[]);
    bench.open(&new).await.unwrap();
    let opened = code(bench.open(&old).await);
    assert_eq!(opened.as_deref(), Some("forbidden.destroyed"));
}

#[tokio::test]
async fn a_version_that_nobody_needs_goes_but_not_during_a_halt() {
    const TOKENS: &str = "k02.access-token";
    let bench = Bench::new(None).await;
    bench.pass(TOKENS, "30 days").await;
    bench.facade.keep_house().await.unwrap();
    bench.pass(TOKENS, "48 hours").await;
    bench.facade.keep_house().await.unwrap();
    assert_eq!(told(&bench), [""; 0]);

    bench.pass(TOKENS, "1 hour 1 minute").await;
    *bench.halts.is_everything.lock().unwrap() = true;
    bench.facade.keep_house().await.unwrap();
    assert_eq!(told(&bench), [""; 0]);
    *bench.halts.is_everything.lock().unwrap() = false;
    for _ in 0..2 {
        bench.facade.keep_house().await.unwrap();
        assert_eq!(told(&bench), ["k02.access-token/post-quantum@1"]);
    }
    let gone = bench.evidence.destroyed.lock().unwrap()[0].clone();
    assert_eq!(gone.content.reason, Reason::Replacement);
    let keys = bench.facade.verification_keys(TOKENS, None).await;
    let left: Vec<_> = keys.unwrap().iter().map(PublicKey::is_active).collect();
    assert_eq!(left, [true]);
}

#[tokio::test]
async fn k17_has_a_ring_destroyed() {
    let database = TestDatabase::new().await;
    let test = watch(&database, async |unit| {
        unit.is_whole().await;
        let (k13, k17) = (unit.caller("k13").await, unit.caller("k17").await);
        let holder = json!({"holder": PERSON, "year": 2026, "retention": "standard"});
        let ring = json!({"purpose": "k13.person", "ring": holder});
        let created = k13.post("/v1/keys", &ring).await.unwrap();
        let version = created["ref"].as_str().unwrap();
        let order = json!({"ring": RING, "reason": "data_subject_erasure",
            "request": Id::generate(), "hold_checked": Timestamp::now()});
        unit.privacy.holds(&["k13"]);
        let held = k17.post("/v1/destructions", &order).await;
        assert_eq!(held.unwrap_err(), "k18.conflict.legal_hold");

        unit.privacy.holds(&[]);
        let accepted = k17.accepted("/v1/destructions", &order).await;
        let (place, certificate) = accepted.unwrap();
        assert_eq!(certificate["state"], "executed");
        assert_eq!(k17.get(&place).await.unwrap(), certificate);
        let k09 = unit.caller("k09").await;
        let refused = k09.get(&place).await.unwrap_err();
        assert_eq!(refused, "k18.forbidden.rule");
        let fields = json!({"certificate": certificate["id"], "subject": "ring",
            "keys": [Hash::sha256(version.as_bytes())], "reason": "data_subject_erasure",
            "ring": Hash::sha256(ring_key(version).as_bytes()), "until": certificate["until"],
            "grade": "N2", "backup_free_from": certificate["backup_free_from"]});
        let entries = unit.kernel.chain.entries("k18.key.destroyed");
        let entries: Vec<_> = entries.iter().map(|one| (&one.run, &one.fields)).collect();
        assert_eq!(entries, [(&k17.run.to_string(), &fields)]);

        // The release before needs the list of keys, also when there are none.
        let never = json!({"ring": RING.replace("2026", "2027"), "reason": "data_subject_erasure",
            "request": Id::generate(), "hold_checked": Timestamp::now()});
        let accepted = k17.accepted("/v1/destructions", &never).await;
        let (_, certificate) = accepted.unwrap();
        assert_eq!(certificate["versions"], json!([]));
        let entries = unit.kernel.chain.entries("k18.key.destroyed");
        assert_eq!(entries[1].fields["keys"], json!([]));
        assert_eq!(entries[1].fields["until"], certificate["until"]);
    });
    test.await;
}

/// No legal hold can name an external party (K17 LLD 3.1). K18 asks all the same.
#[tokio::test]
async fn the_ring_of_an_external_party_ends_too() {
    let database = TestDatabase::new().await;
    let test = watch(&database, async |unit| {
        unit.is_whole().await;
        let k13 = unit.caller("k13").await;
        let holder = json!({"holder": EXTERNAL, "year": 2026, "retention": "short"});
        let ring = json!({"purpose": "k13.person", "ring": holder});
        let created = k13.post("/v1/keys", &ring).await.unwrap();
        let order = json!({"ring": created["ring"], "reason": "retention_end",
            "request": Id::generate(), "hold_checked": Timestamp::now()});
        let accepted = k13.accepted("/v1/destructions", &order).await;
        assert_eq!(accepted.unwrap().1["state"], "executed");
    });
    test.await;
}

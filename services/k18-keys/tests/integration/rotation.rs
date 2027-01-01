//! New versions of keys: by age, by a halt and on request.

use std::sync::Arc;
use std::sync::atomic::Ordering;

use k18_keys::domain::facade::CreateOrder;
use mycelvion_wire::KeyRef;
use tokio::join;
use tokio::sync::Barrier;

use crate::bench::{Bench, call, code};

const TOKENS: &str = "k02.access-token";
const FIRST: &str = "k02.access-token/post-quantum@1";
const SECOND: &str = "k02.access-token/post-quantum@2";

/// Returns the verification keys of a purpose, each with its state.
async fn published(bench: &Bench, purpose: &str) -> Vec<(String, bool)> {
    let keys = bench.facade.verification_keys(purpose, None).await.unwrap();
    let keys = keys
        .iter()
        .map(|key| (key.key_id().to_owned(), key.is_active()));
    keys.collect()
}

#[tokio::test]
async fn the_next_version_is_published_before_it_signs() {
    let bench = Bench::new(None).await;
    let shown = |name: &str, is_active| (name.to_owned(), is_active);
    bench.pass(TOKENS, "29 days 22 hours").await;
    bench.facade.keep_house().await.unwrap();
    assert_eq!(published(&bench, TOKENS).await, [shown(FIRST, true)]);

    bench.pass(TOKENS, "1 hour 5 minutes").await;
    for _ in 0..2 {
        bench.facade.keep_house().await.unwrap();
        let expected = [shown(FIRST, true), shown(SECOND, false)];
        assert_eq!(published(&bench, TOKENS).await, expected);
    }
    bench.sign("k02", FIRST).await.unwrap();
    let too_early = bench.sign("k02", SECOND).await;
    assert_eq!(code(too_early).as_deref(), Some("forbidden.state"));

    bench.pass(TOKENS, "1 hour 1 minute").await;
    let expected = [shown(FIRST, false), shown(SECOND, true)];
    assert_eq!(published(&bench, TOKENS).await, expected);
    for version in [FIRST, SECOND] {
        bench.sign("k02", version).await.unwrap();
    }
    bench.pass(TOKENS, "5 minutes").await;
    let too_late = bench.sign("k02", FIRST).await;
    assert_eq!(code(too_late).as_deref(), Some("forbidden.state"));
}

#[tokio::test]
async fn a_new_wrapping_key_works_at_once_and_the_old_one_still_opens() {
    let bench = Bench::new(None).await;
    let old = bench.wrap().await.unwrap();
    bench.pass("k02.data", "366 days").await;
    bench.facade.keep_house().await.unwrap();
    let new = bench.wrap().await.unwrap();
    let used = [&old, &new].map(|wrapped| wrapped.key.version());
    assert_eq!(used, [Some(1), Some(2)]);
    bench.open(&old).await.unwrap();
    bench.open(&new).await.unwrap();
}

#[tokio::test]
async fn a_halted_signing_key_never_comes_back() {
    let bench = Bench::new(None).await;
    bench.halts.set(&[FIRST]);
    let halted = bench.sign("k02", FIRST).await;
    assert_eq!(code(halted).as_deref(), Some("halted.halt"));
    bench.facade.keep_house().await.unwrap();
    bench.sign("k02", SECOND).await.unwrap();
    bench.halts.set(&[]);
    let locked = bench.sign("k02", FIRST).await;
    assert_eq!(code(locked).as_deref(), Some("forbidden.state"));
    let expected = [(SECOND.to_owned(), true)];
    assert_eq!(published(&bench, TOKENS).await, expected);
}

#[tokio::test]
async fn a_halted_wrapping_key_opens_again_after_the_halt() {
    let bench = Bench::new(None).await;
    let old = bench.wrap().await.unwrap();
    bench.halts.set(&["k02.data/main@1"]);
    assert_eq!(code(bench.wrap().await).as_deref(), Some("halted.halt"));
    bench.facade.keep_house().await.unwrap();
    let new = bench.wrap().await.unwrap();
    assert_eq!(new.key.version(), Some(2));
    assert_eq!(code(bench.open(&old).await).as_deref(), Some("halted.halt"));
    let shown = bench.facade.describe(&call("k02"), &old.key).await.unwrap();
    assert!(shown.version.locked_at.is_some());
    bench.halts.set(&[]);
    bench.open(&old).await.unwrap();
}

#[tokio::test]
async fn a_locked_version_leaves_its_time_to_the_next_one() {
    let bench = Bench::new(None).await;
    bench.pass(TOKENS, "30 days").await;
    bench.facade.keep_house().await.unwrap();
    bench.halts.set(&[SECOND]);
    bench.facade.keep_house().await.unwrap();
    let third = "k02.access-token/post-quantum@3";
    let expected = [(FIRST.to_owned(), true), (third.to_owned(), false)];
    assert_eq!(published(&bench, TOKENS).await, expected);
    bench.pass(TOKENS, "1 hour").await;
    let expected = [(FIRST.to_owned(), false), (third.to_owned(), true)];
    assert_eq!(published(&bench, TOKENS).await, expected);
}

#[tokio::test]
async fn whoever_rotates_a_key_changes_over_when_they_are_ready() {
    let bench = Bench::new(None).await;
    let (k01, purpose) = (call("k01"), "k01.edge-tls".to_owned());
    let order = CreateOrder {
        purpose,
        ring: None,
    };
    let first = bench.facade.create(&k01, order).await.unwrap();
    let first = first.version.reference;
    let mut next = Vec::new();
    for _ in 0..2 {
        let created = bench.facade.rotate(&k01, &first).await.unwrap();
        next.push(created.version.reference.to_string());
    }
    let second = "k01.edge-tls/classical@2";
    assert_eq!(next, [second; 2], "a repeat creates nothing");
    let expected = [(first.to_string(), false), (second.to_owned(), true)];
    assert_eq!(published(&bench, "k01.edge-tls").await, expected);

    bench.pass("k01.edge-tls", "1000 days").await;
    bench.halts.set(&[second]);
    bench.facade.keep_house().await.unwrap();
    let keys = published(&bench, "k01.edge-tls").await;
    assert_eq!(keys, expected[..1], "K18 does not create the next one");
    let third = bench.facade.rotate(&k01, &first).await.unwrap();
    assert_eq!(third.version.reference.version(), Some(3));
    let fourth = KeyRef::parse("k01.edge-tls/classical@4").unwrap();
    let missing = bench.facade.rotate(&k01, &fourth).await;
    assert_eq!(code(missing).as_deref(), Some("invalid.not_found"));
    let denied = bench.facade.rotate(&call("k02"), &first).await;
    assert_eq!(code(denied).as_deref(), Some("forbidden.rule"));
}

#[tokio::test]
async fn whoever_comes_second_has_the_version_of_the_first() {
    let bench = Bench::new(None).await;
    let (database, evidence) = (Arc::clone(&bench.database), Arc::clone(&bench.evidence));
    let k01 = call("k01");
    let order = CreateOrder {
        purpose: "k01.edge-tls".to_owned(),
        ring: None,
    };
    let first = bench.facade.create(&k01, order).await.unwrap();
    let first = first.version.reference;
    let keys = database.keys();
    let other = Bench::start(database, evidence, None, keys).await;
    // Its clock is some minutes ahead, and both have seen the same last version.
    other.numbers.store(9, Ordering::Relaxed);
    let gate = Arc::new(Barrier::new(2));
    for each in [&bench, &other] {
        *each.store.gate.lock().unwrap() = Some(Arc::clone(&gate));
    }
    let done = join!(
        bench.facade.rotate(&k01, &first),
        other.facade.rotate(&k01, &first)
    );
    let versions = [done.0, done.1].map(|done| done.unwrap().version.reference);
    assert_eq!(versions[0], versions[1]);

    // The journal names what each of them has given back, and not what nobody uses.
    let session = bench.database.open().await;
    let entries = "SELECT entry::jsonb -> 'keys' ->> 1 FROM journal
        WHERE entry::jsonb @> '{\"operation\": \"rotateKey\", \"result\": \"ok\"}'";
    let entries = session.query_typed(entries, &[]).await.unwrap();
    let named: Vec<String> = entries.iter().map(|row| row.get(0)).collect();
    assert_eq!(named, [versions[0].as_str(); 2]);
}

#[tokio::test]
async fn a_number_ahead_of_the_clock_is_said_openly() {
    let bench = Bench::new(None).await;
    bench.numbers.store(200, Ordering::Relaxed);
    let order = CreateOrder {
        purpose: "k01.edge-tls".to_owned(),
        ring: None,
    };
    bench.facade.create(&call("k01"), order).await.unwrap();
    for (now, is_ahead) in [(200, false), (139, true), (140, false)] {
        bench.numbers.store(now, Ordering::Relaxed);
        bench.facade.compare().await.unwrap();
        let notice = bench.facade.early_number();
        let version = "k01.edge-tls/classical@200";
        let is_named = notice.is_some_and(|notice| notice.starts_with(version));
        assert_eq!(is_named, is_ahead, "{now}");
    }
}

//! The limits for recipients: how many requests get through together, and what counts for how long.

use std::sync::Arc;
use std::time::Duration;

use k20_guardian::domain::limits::{Count, Counts, Kind};
use mycelvion_store::local_database::LocalDatabase;
use mycelvion_wire::Hash;
use tokio::task::JoinSet;
use tokio::time::sleep;

use super::memory::{counted, instance, instance_for, issued, older, refused, run};

/// What the memory says when a limit is reached, when a token was used, and when the key is wrong.
const DOMAIN: Option<&str> = Some("limit: external_domain");
const ADDRESS: Option<&str> = Some("limit: internal_address");
const USED: Option<&str> = Some("token_invalid: used");
const OTHER_KEY: Option<&str> = Some("k20.halted.keys");

/// Returns a database with a key, which only has to be there, that has begun before every token.
async fn database() -> LocalDatabase {
    let local = older().await;
    let key = "INSERT INTO index_key (key, wrapped) VALUES ('k20.data/sample@1', '\\x01')";
    run(&local, key).await;
    local
}

/// Counts with the key of the database.
fn with_key<const N: usize>(each: [Count; N]) -> Counts {
    Counts {
        key: Hash::sha256(&[1]).to_string(),
        each: each.into(),
    }
}

/// Returns what stands for a domain outside, of which two requests are allowed.
fn domain(number: u8) -> Count {
    Count {
        kind: Kind::ExternalDomain,
        index: [number; 32],
        most: 2,
    }
}

/// Returns what stands for an address inside, which one request may reach.
fn address(number: u8) -> Count {
    Count {
        kind: Kind::InternalAddress,
        // As with the real key, a domain and an address never have the same index.
        index: [!number; 32],
        most: 1,
    }
}

/// Returns how many sends the database knows.
async fn sends(local: &LocalDatabase) -> i64 {
    let session = local.open().await.unwrap();
    let rows = session.query_typed("SELECT count(*) FROM sends", &[]);
    rows.await.unwrap()[0].get(0)
}

#[tokio::test]
async fn several_instances_never_let_more_through_than_the_limit() {
    let local = database().await;
    let instances = [
        instance(&local).await,
        instance(&local).await,
        instance(&local).await,
    ];
    let mut requests = JoinSet::new();
    for number in 0..30 {
        let memory = Arc::clone(&instances[number % instances.len()]);
        // Every request also reaches somebody whom no other one reaches.
        let own = address(u8::try_from(number).unwrap() + 100);
        let counts = with_key([domain(1), own]);
        requests.spawn(async move { counted(&memory, &issued(), &counts).await });
    }
    let answers = requests.join_all().await;
    let through = answers.iter().filter(|answer| answer.is_none());
    assert_eq!(through.count(), 2, "{answers:?}");
    let full = answers.iter().filter(|answer| answer.as_deref() == DOMAIN);
    assert_eq!(full.count(), 28, "{answers:?}");
    assert_eq!(sends(&local).await, 4, "what was blocked counts for nobody");
}

#[tokio::test]
async fn a_request_beyond_a_limit_uses_nothing_up() {
    let local = database().await;
    let memory = instance(&local).await;
    let colleague = with_key([address(1)]);
    let outside = with_key([domain(1)]);
    let both = with_key([domain(1), address(1)]);
    assert_eq!(counted(&memory, &issued(), &colleague).await, None);

    let token = issued();
    assert_eq!(counted(&memory, &token, &both).await.as_deref(), ADDRESS);
    // The token is still good, and the domain has not counted.
    assert_eq!(counted(&memory, &token, &outside).await, None);
    assert_eq!(counted(&memory, &token, &outside).await.as_deref(), USED);
    assert_eq!(counted(&memory, &issued(), &outside).await, None);
    let full = counted(&memory, &issued(), &both).await;
    assert_eq!(full.as_deref(), DOMAIN);

    // Others are not concerned, and neither is a request that reaches nobody.
    let others = with_key([domain(2), address(2)]);
    assert_eq!(counted(&memory, &issued(), &others).await, None);
    assert_eq!(refused(&memory, &issued()).await, None);
}

#[tokio::test]
async fn a_request_counts_for_the_hours_that_somebody_has_chosen() {
    let local = database().await;
    let counts = with_key([address(1)]);
    let day = instance(&local).await;
    assert_eq!(counted(&day, &issued(), &counts).await, None);
    let lately = "UPDATE sends SET sent = sent - interval '23 hours 59 minutes'";
    run(&local, lately).await;
    let full = counted(&day, &issued(), &counts).await;
    assert_eq!(full.as_deref(), ADDRESS);
    run(&local, "UPDATE sends SET sent = sent - interval '1 minute'").await;
    // A longer time reaches back to what does not count any more for a shorter one.
    let week = instance_for(&local, 168).await;
    let full = counted(&week, &issued(), &counts).await;
    assert_eq!(full.as_deref(), ADDRESS);
    assert_eq!(counted(&day, &issued(), &counts).await, None);
}

#[tokio::test]
async fn sends_are_forgotten_after_the_longest_time_that_somebody_can_choose() {
    let local = database().await;
    let old = "INSERT INTO sends (hidden, jti, key_name, sent) SELECT '\\x01', jti, name,
        now() - age FROM index_key, (VALUES ('long ago', interval '168 hours 1 minute'),
        ('lately', interval '167 hours 59 minutes')) AS old (jti, age)";
    run(&local, old).await;
    // For this instance a request counts for one hour only.
    tokio::spawn(instance_for(&local, 1).await.forget());
    for _ in 0..100 {
        if sends(&local).await == 1 {
            let session = local.open().await.unwrap();
            let left = session.query_typed("SELECT jti FROM sends", &[]);
            let left: String = left.await.unwrap()[0].get(0);
            assert_eq!(left, "lately");
            return;
        }
        sleep(Duration::from_millis(50)).await;
    }
    panic!("what cannot count any more is still there");
}

#[tokio::test]
async fn requests_that_were_counted_with_another_key_halt_the_next_one() {
    let local = database().await;
    let memory = instance(&local).await;
    let counts = with_key([domain(1)]);
    assert_eq!(counted(&memory, &issued(), &counts).await, None);
    assert_eq!(memory.other_key(), None);

    // Somebody replaces the key by one that works as well.
    run(&local, "UPDATE index_key SET wrapped = '\\x02'").await;
    let token = issued();
    let new = Counts {
        key: Hash::sha256(&[2]).to_string(),
        ..counts.clone()
    };
    for either in [&counts, &new] {
        let halted = counted(&memory, &token, either).await;
        assert_eq!(halted.as_deref(), OTHER_KEY);
    }
    // A request that reaches nobody goes on and says nothing about the key.
    assert_eq!(refused(&memory, &issued()).await, None);
    assert!(memory.other_key().is_some(), "somebody has to know");

    // The new one counts from the beginning when nothing is left of the old one.
    run(&local, "DELETE FROM sends").await;
    let old = counted(&memory, &token, &counts).await;
    assert_eq!(old.as_deref(), OTHER_KEY);
    assert_eq!(counted(&memory, &token, &new).await, None);
    assert_eq!(memory.other_key(), None);
    run(&local, "DELETE FROM index_key").await;
    let gone = counted(&memory, &issued(), &new).await;
    assert_eq!(gone.as_deref(), OTHER_KEY);
}

#[tokio::test]
async fn a_database_that_keeps_to_an_older_state_lets_nothing_more_through() {
    let local = database().await;
    let strict = "ALTER ROLE CURRENT_USER SET default_transaction_isolation = 'repeatable read'";
    run(&local, strict).await;
    let instances = [instance(&local).await, instance(&local).await];
    let mut requests = JoinSet::new();
    for number in 0..20 {
        let memory = Arc::clone(&instances[number % instances.len()]);
        let counts = with_key([address(1)]);
        requests.spawn(async move { counted(&memory, &issued(), &counts).await });
    }
    let answers = requests.join_all().await;
    let through = answers.iter().filter(|answer| answer.is_none());
    assert_eq!(through.count(), 1, "{answers:?}");
}

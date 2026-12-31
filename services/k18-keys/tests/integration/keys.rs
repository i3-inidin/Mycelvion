//! The table of key versions.

use std::time::Duration;

use k18_keys::adapters::database::Database;
use k18_keys::domain::keys::{KeyTable, KeyVersion, Kind, Published, reference};
use mycelvion_jose_pq::Algorithm;
use mycelvion_wire::Timestamp;
use tokio::time::sleep;

use crate::postgres::TestDatabase;

const HOUR: Duration = Duration::from_hours(1);

async fn table() -> Database {
    let database = TestDatabase::new().await;
    let access = database.access(database.sign_in()).await;
    Database::open(access).await.unwrap()
}

/// Returns a version that was never used.
fn version(key: &str, number: u32, kind: Kind, active_from: Timestamp) -> KeyVersion {
    let reference = reference(key, number).unwrap();
    KeyVersion {
        store: "test".to_owned(),
        store_id: reference.to_string(),
        reference,
        kind,
        public_key: matches!(kind, Kind::Signing(_)).then(|| vec![7; 32]),
        created: active_from.before(HOUR),
        active_from,
        replaced_at: None,
        locked_at: None,
        destroyed_at: None,
    }
}

#[tokio::test]
async fn a_version_is_read_as_it_was_added() {
    let table = table().await;
    let now = Timestamp::now();
    let signing = version(
        "k03.policy/classical",
        1,
        Kind::Signing(Algorithm::EdDsa),
        now,
    );
    let wrapping = version("k02.data/main", 1, Kind::Wrapping, now);
    for added in [&signing, &wrapping] {
        assert_eq!(table.version(&added.reference).await.unwrap(), None);
        assert!(table.add(added).await.unwrap());
        assert!(!table.add(added).await.unwrap(), "there is only one");
        let read = table.version(&added.reference).await.unwrap();
        assert_eq!(read.as_ref(), Some(added));
    }
    let same_place = KeyVersion {
        reference: reference("k02.data/main", 2).unwrap(),
        ..wrapping
    };
    assert!(
        !table.add(&same_place).await.unwrap(),
        "one key of the store has one name"
    );
}

#[tokio::test]
async fn the_next_version_takes_over_at_its_time() {
    let table = table().await;
    let (now, later) = (Timestamp::now(), Timestamp::now().after(HOUR));
    let kind = Kind::Signing(Algorithm::MlDsa65);
    let key = "k02.access-token/post-quantum";
    assert_eq!(table.current(key, now).await.unwrap(), None);
    for (number, active_from) in [(1, now), (2, later)] {
        let next = version(key, number, kind, active_from);
        assert!(table.add(&next).await.unwrap());
    }
    let mut current = Vec::new();
    for time in [now, later.before(Duration::from_secs(1)), later] {
        let version = table.current(key, time).await.unwrap().unwrap();
        current.push(version.reference.version());
    }
    assert_eq!(current, [Some(1), Some(1), Some(2)]);
    let first = table.version(&reference(key, 1).unwrap()).await.unwrap();
    assert_eq!(first.unwrap().replaced_at, Some(later));
}

#[tokio::test]
async fn only_what_verifies_is_published() {
    let table = table().await;
    let now = Timestamp::now();
    let ring = "k02.order/p-01h2xcejqtf2nbrexx3vqjhp41";
    let signing = Kind::Signing(Algorithm::MlDsa65);
    for (key, number, kind) in [
        ("k03.policy/post-quantum", 1, signing),
        ("k03.policy/post-quantum", 2, signing),
        ("k14.release/post-quantum", 1, signing),
        ("k02.data/main", 1, Kind::Wrapping),
        (ring, 1, signing),
    ] {
        assert!(table.add(&version(key, number, kind, now)).await.unwrap());
    }
    let shown = async |wanted| {
        let versions = table.published(wanted).await.unwrap();
        let names = versions.iter().map(|version| version.reference.to_string());
        names.collect::<Vec<_>>()
    };
    let purposes = ["k03.policy", "k14.release", "k02.data"];
    let expected = [
        "k03.policy/post-quantum@2",
        "k03.policy/post-quantum@1",
        "k14.release/post-quantum@1",
    ];
    assert_eq!(shown(Published::Purposes(&purposes)).await, expected);
    assert_eq!(shown(Published::Key(ring)).await, [format!("{ring}@1")]);
    assert_eq!(shown(Published::Key("k02.data/main")).await, [""; 0]);
}

#[tokio::test]
async fn the_newest_versions_are_due_by_age_or_by_a_lock() {
    let table = table().await;
    let now = Timestamp::now();
    let (old, older, young) = (
        now.before(9 * HOUR),
        now.before(10 * HOUR),
        now.before(HOUR),
    );
    for (key, number, active_from) in [
        ("k02.access-token/post-quantum", 1, older),
        ("k02.access-token/post-quantum", 2, young),
        ("k03.policy/classical", 1, old),
        ("k03.policy/post-quantum", 1, older),
        ("k13.checkpoint/post-quantum", 1, young),
        ("k14.release/post-quantum", 1, older),
    ] {
        let added = version(key, number, Kind::Signing(Algorithm::MlDsa65), active_from);
        assert!(table.add(&added).await.unwrap());
    }
    let locked = reference("k13.checkpoint/post-quantum", 1).unwrap();
    table.lock(&locked, now).await.unwrap();
    table.lock(&locked, now.after(HOUR)).await.unwrap();
    let read = table.version(&locked).await.unwrap().unwrap();
    assert_eq!(read.locked_at, Some(now), "the first lock counts");

    let latest = now.before(5 * HOUR);
    let asked = ["k13.checkpoint", "k03.policy", "k02.access-token"];
    let due = table.due(&asked.map(|purpose| (purpose, latest))).await;
    let due: Vec<String> = due
        .unwrap()
        .iter()
        .map(|due| due.reference.to_string())
        .collect();
    let expected = [
        "k03.policy/post-quantum@1",
        "k03.policy/classical@1",
        "k13.checkpoint/post-quantum@1",
    ];
    assert_eq!(due, expected);
}

#[tokio::test]
async fn one_instance_keeps_house_for_all() {
    let database = TestDatabase::new().await;
    let start = async || {
        let access = database.access(database.sign_in()).await;
        Database::open(access).await.unwrap()
    };
    let (first, second) = (start().await, start().await);
    for _ in 0..2 {
        assert!(first.keeps_house().await.unwrap());
        assert!(!second.keeps_house().await.unwrap());
    }
    drop(first);
    for _ in 0..200 {
        if second.keeps_house().await.unwrap() {
            return;
        }
        sleep(Duration::from_millis(50)).await;
    }
    panic!("nobody has taken the duty over");
}

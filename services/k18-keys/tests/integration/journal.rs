//! The journal in the database: chains without gaps, whatever happens.

use std::sync::Arc;

use k18_keys::adapters::database::Entries;
use k18_keys::domain::Refusal;
use k18_keys::domain::journal::{Chain, Journal, Outcome, Record, Written};
use mycelvion_store::{Access, Session};
use mycelvion_wire::{Hash, Id, Timestamp};
use tokio::task::{JoinHandle, JoinSet};

use crate::postgres::TestDatabase;

/// The journal of one instance and the task that writes it.
struct Instance {
    entries: Arc<Entries>,
    writer: JoinHandle<()>,
}

impl Instance {
    fn start(access: &Arc<Access>) -> Self {
        let (entries, writer) = Entries::new(Arc::clone(access));
        let writer = async { drop(writer.await) };
        Self {
            entries: Arc::new(entries),
            writer: tokio::spawn(writer),
        }
    }

    /// Writes an entry and returns its chain and its place.
    async fn write(&self) -> Result<(String, u64), Refusal> {
        let place = self.entries.write(record()).await?;
        Ok((place.instance, place.sequence))
    }

    /// Ends the instance without a farewell.
    async fn end(self) {
        self.writer.abort();
        // The task was aborted, and that is what its result says.
        let _ = self.writer.await;
    }
}

fn record() -> Record {
    Record {
        caller: "k19".to_owned(),
        subject: None,
        run: Id::generate(),
        operation: "sign".to_owned(),
        keys: Vec::new(),
        inputs: vec![Hash::sha256(b"input")],
        outputs: Vec::new(),
        result: Outcome::Requested,
        reason: None,
    }
}

/// Prepares a database for journals.
async fn prepared() -> (TestDatabase, Arc<Access>) {
    let database = TestDatabase::new().await;
    let access = Arc::clone(database.tables().await.access());
    (database, access)
}

/// Follows a chain from its first entry and returns its length.
async fn length(session: &Session, instance: &str) -> usize {
    let statement = format!(
        "SELECT sequence, time, entry, hash FROM journal WHERE instance = '{instance}'
        ORDER BY sequence"
    );
    let rows = session.query_typed(&statement, &[]).await.unwrap();
    let mut chain = Chain::after(instance, None);
    for row in &rows {
        let entry = Written {
            sequence: row.get::<_, i64>(0).try_into().unwrap(),
            time: Timestamp::at(row.get(1)),
            text: row.get(2),
            hash: Hash::parse(row.get::<_, &str>(3)).unwrap(),
        };
        chain.follow(&entry).unwrap();
    }
    rows.len()
}

#[tokio::test]
async fn entries_of_many_requests_are_one_chain() {
    let (database, access) = prepared().await;
    let instance = Instance::start(&access);
    let (name, _) = instance.write().await.unwrap();
    let mut requests = JoinSet::new();
    for _ in 0..500 {
        let entries = Arc::clone(&instance.entries);
        requests.spawn(async move { entries.write(record()).await.unwrap() });
    }
    let places = requests.join_all().await;
    assert!(places.iter().all(|place| place.instance == name));
    let mut places: Vec<u64> = places.iter().map(|place| place.sequence).collect();
    places.sort_unstable();
    assert!(places.into_iter().eq(2..=501), "every entry has its place");
    assert_eq!(length(&database.open().await, &name).await, 501);
}

#[tokio::test]
async fn nobody_goes_on_with_the_chain_of_somebody_else() {
    let (database, access) = prepared().await;
    let session = database.open().await;
    let (first, second) = (Instance::start(&access), Instance::start(&access));
    let (one, _) = first.write().await.unwrap();
    let (other, _) = second.write().await.unwrap();
    first.end().await;
    let third = Instance::start(&access);
    let (next, place) = third.write().await.unwrap();
    assert_eq!(place, 1);
    assert!(one != other && other != next && next != one);
    assert_eq!(second.write().await.unwrap(), (other, 2));
    assert_eq!(length(&session, &one).await, 1);
}

#[tokio::test]
async fn nothing_is_written_during_an_outage_and_a_new_chain_begins_after_it() {
    let (database, access) = prepared().await;
    let instance = Instance::start(&access);
    let (before, place) = instance.write().await.unwrap();
    assert_eq!(place, 1);
    database.lock_out().await;
    for _ in 0..2 {
        assert_eq!(instance.write().await.unwrap_err().code(), "halted.journal");
    }
    database.let_in().await;
    let (after, place) = instance.write().await.unwrap();
    assert_eq!(place, 1);
    assert_ne!(after, before);
    assert_eq!(length(&database.open().await, &before).await, 1);
}

#[tokio::test]
async fn nobody_changes_what_was_written() {
    let (database, access) = prepared().await;
    Instance::start(&access).write().await.unwrap();
    let session = database.open().await;
    for change in [
        "UPDATE journal SET entry = ''",
        "DELETE FROM journal",
        "TRUNCATE journal",
    ] {
        let refused = session.batch_execute(change).await.unwrap_err();
        let error = refused.as_db_error().unwrap();
        assert_eq!(error.message(), "the journal only grows", "{change}");
    }
}

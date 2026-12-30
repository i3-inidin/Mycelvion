//! The journal in the database: chains without gaps, whatever happens.

use std::sync::Arc;
use std::time::Duration;

use k18_keys::adapters::database::{Access, Database, Entries, Session};
use k18_keys::domain::Refusal;
use k18_keys::domain::journal::{Chain, Journal, Outcome, Record, Written};
use mycelvion_wire::{Hash, Id, Timestamp};
use tokio::task::{JoinHandle, JoinSet};
use tokio::time::sleep;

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
    let access = database.access(database.sign_in()).await;
    Database::open(Arc::clone(&access)).await.unwrap();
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

/// Waits until so many chains are held.
async fn held(session: &Session, chains: i64) {
    let statement = "SELECT count(*) FROM pg_locks JOIN pg_database ON oid = database
        WHERE locktype = 'advisory' AND datname = current_database()";
    for _ in 0..200 {
        let row = session.query_typed_one(statement, &[]).await.unwrap();
        if row.get::<_, i64>(0) == chains {
            return;
        }
        sleep(Duration::from_millis(50)).await;
    }
    panic!("there are not {chains} chains held");
}

#[tokio::test]
async fn entries_of_many_requests_are_one_chain() {
    let (database, access) = prepared().await;
    let instance = Instance::start(&access);
    let mut requests = JoinSet::new();
    for _ in 0..500 {
        let entries = Arc::clone(&instance.entries);
        requests.spawn(async move { entries.write(record()).await.unwrap().sequence });
    }
    let mut places = requests.join_all().await;
    places.sort_unstable();
    assert!(places.into_iter().eq(1..=500), "every entry has its place");
    assert_eq!(length(&database.open().await, "k18-1").await, 500);
}

#[tokio::test]
async fn every_instance_has_its_chain_and_the_next_one_goes_on() {
    let (database, access) = prepared().await;
    let session = database.open().await;
    let (first, second) = (Instance::start(&access), Instance::start(&access));
    assert_eq!(first.write().await.unwrap(), ("k18-1".to_owned(), 1));
    assert_eq!(second.write().await.unwrap(), ("k18-2".to_owned(), 1));
    first.end().await;
    held(&session, 1).await;
    let third = Instance::start(&access);
    assert_eq!(third.write().await.unwrap(), ("k18-1".to_owned(), 2));
    assert_eq!(second.write().await.unwrap(), ("k18-2".to_owned(), 2));
    assert_eq!(length(&session, "k18-1").await, 2);
}

#[tokio::test]
async fn nothing_is_written_during_an_outage_and_the_chain_goes_on_after_it() {
    let (database, access) = prepared().await;
    let instance = Instance::start(&access);
    assert_eq!(instance.write().await.unwrap().1, 1);
    database.lock_out().await;
    for _ in 0..2 {
        assert_eq!(instance.write().await.unwrap_err().code(), "halted.journal");
    }
    database.let_in().await;
    assert_eq!(instance.write().await.unwrap(), ("k18-1".to_owned(), 2));
    assert_eq!(length(&database.open().await, "k18-1").await, 2);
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

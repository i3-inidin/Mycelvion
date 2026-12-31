//! The connection that all requests of a unit share, and what happens when it breaks.

use std::time::Duration;

use mycelvion_contract::with_causes;
use mycelvion_store::local_database::LocalDatabase;
use mycelvion_store::{Database, Fault, Parameter, Type};
use tokio::join;
use tokio::time::sleep;

/// Tells which connection a statement has used.
const OWN: &str = "SELECT pg_backend_pid()";

/// Opens a database without a schema.
async fn open(local: &LocalDatabase) -> Database {
    let access = local.access(local.sign_in()).await.unwrap();
    Database::open(access, &[]).await.unwrap()
}

/// Returns the number of the shared connection.
async fn connection(database: &Database) -> Result<i32, Fault> {
    let rows = database.query(OWN, &[]).await?;
    Ok(rows[0].get(0))
}

#[tokio::test]
async fn requests_share_one_connection() {
    let local = LocalDatabase::new("k09").await.unwrap();
    let database = open(&local).await;
    let ask = || async { connection(&database).await.unwrap() };
    let (first, second, third) = join!(ask(), ask(), ask());
    assert_eq!((first, second), (second, third));
    let own = database.access().open().await.unwrap();
    let own = own.query_typed_one(OWN, &[]).await.unwrap();
    assert_ne!(own.get::<_, i32>(0), first);
}

#[tokio::test]
async fn a_mistake_in_a_statement_changes_nothing_for_others() {
    let local = LocalDatabase::new("k09").await.unwrap();
    let database = open(&local).await;
    let before = connection(&database).await.unwrap();
    let fault = database.execute("DELETE FROM nowhere", &[]).await;
    let fault = fault.unwrap_err();
    assert!(matches!(fault, Fault::Defect(_)), "{fault:?}");
    assert_eq!(connection(&database).await.unwrap(), before);
}

#[tokio::test]
async fn nobody_waits_for_ever() {
    let local = LocalDatabase::new("k09").await.unwrap();
    let database = open(&local).await;
    let long: [Parameter<'_>; 1] = [(&20.0_f64, Type::FLOAT8)];
    let answer = database.query("SELECT pg_sleep($1)", &long).await;
    let fault = answer.unwrap_err();
    assert!(matches!(fault, Fault::Away(_)), "{fault:?}");
    assert!(with_causes(&fault).ends_with("no answer in time"));
}

#[tokio::test]
async fn a_broken_connection_is_replaced_after_the_outage() {
    let local = LocalDatabase::new("k09").await.unwrap();
    let database = open(&local).await;
    let before = connection(&database).await.unwrap();
    local.lock_out().await.unwrap();
    let mut last = String::new();
    for _ in 0..4 {
        let fault = connection(&database).await.unwrap_err();
        assert!(matches!(fault, Fault::Away(_)), "{fault:?}");
        last = with_causes(&fault);
    }
    // After a failed attempt the next ones fail at once.
    assert!(last.ends_with("it could not be reached just now"), "{last}");
    local.let_in().await.unwrap();
    for _ in 0..100 {
        if let Ok(after) = connection(&database).await {
            assert_ne!(after, before);
            return;
        }
        sleep(Duration::from_millis(100)).await;
    }
    panic!("the database does not come back");
}

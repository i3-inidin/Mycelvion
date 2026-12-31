//! What happens to the schema of a database when its unit starts.

use mycelvion_contract::with_causes;
use mycelvion_store::local_database::LocalDatabase;
use mycelvion_store::{Database, Fault, Step};
use tokio::join;

const FIRST: Step = (
    "0001_first.sql",
    "CREATE TABLE first (name text);\n-- the end",
);
const SECOND: Step = ("0002_second.sql", "CREATE TABLE second (name text);\n");

/// Opens the database as a unit with these steps does, and returns why it does not start.
async fn start(database: &LocalDatabase, steps: &[Step]) -> Option<String> {
    let access = database.access(database.sign_in()).await.unwrap();
    let fault = Database::open(access, steps).await.err()?;
    assert!(matches!(fault, Fault::Defect(_)), "{fault:?}");
    Some(with_causes(&fault))
}

/// Returns the steps that have run.
async fn done(database: &LocalDatabase) -> Vec<(i32, String, String)> {
    const DONE: &str = "SELECT number, name, hash FROM schema_version
        WHERE source = 'unit' ORDER BY number";
    let session = database.open().await.unwrap();
    let rows = session.query_typed(DONE, &[]).await.unwrap();
    let steps = rows.iter().map(|row| (row.get(0), row.get(1), row.get(2)));
    steps.collect()
}

#[tokio::test]
async fn instances_that_start_together_change_the_schema_once() {
    let database = LocalDatabase::new("k09").await.unwrap();
    let steps = [FIRST, SECOND];
    let instance = || start(&database, &steps);
    let ended = join!(instance(), instance(), instance());
    assert_eq!(ended, (None, None, None));
    assert_eq!(done(&database).await.len(), 2);
}

#[tokio::test]
async fn a_newer_program_adds_its_steps() {
    let database = LocalDatabase::new("k09").await.unwrap();
    assert_eq!(start(&database, &[FIRST]).await, None);
    assert_eq!(start(&database, &[FIRST, SECOND]).await, None);
    let steps = done(&database).await;
    let names: Vec<_> = steps.iter().map(|step| (step.0, step.1.as_str())).collect();
    assert_eq!(names, [(1, FIRST.0), (2, SECOND.0)]);
    // The hash has the form that the units in Go write.
    assert_eq!(steps[0].2.len(), 64);
}

#[tokio::test]
async fn a_schema_that_the_program_does_not_know_is_refused() {
    let database = LocalDatabase::new("k09").await.unwrap();
    assert_eq!(start(&database, &[FIRST, SECOND]).await, None);
    let changed = (FIRST.0, "CREATE TABLE other (name text)");
    for (steps, reason) in [
        (vec![FIRST], "the program is older than its database"),
        (vec![changed, SECOND], "0001_first.sql was changed"),
        (vec![FIRST, FIRST], "0001_first.sql is in the place"),
    ] {
        let refused = start(&database, &steps).await.unwrap();
        assert!(refused.contains(reason), "{refused}");
    }
}

#[tokio::test]
async fn a_step_that_fails_leaves_nothing_behind() {
    let database = LocalDatabase::new("k09").await.unwrap();
    let broken = ("0002_broken.sql", "CREATE TABLE second (); SELECT 1 / 0");
    let refused = start(&database, &[FIRST, broken]).await.unwrap();
    assert!(refused.contains("division by zero"), "{refused}");
    assert_eq!(done(&database).await.len(), 1);
    assert_eq!(start(&database, &[FIRST, SECOND]).await, None);
}

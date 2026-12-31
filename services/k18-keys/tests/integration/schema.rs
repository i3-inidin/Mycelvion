//! The schema of the unit, and what a call gets while its database is away. The library
//! `rust-store` has the other tests of the way to the database.

use k18_keys::adapters::database::STEPS;
use k18_keys::domain::Refusal;
use mycelvion_store::{Database, SignIn};
use tokio::join;

use crate::postgres::TestDatabase;

/// Opens the database as a starting unit does and returns the code of the refusal.
async fn code(database: &TestDatabase, sign_in: SignIn) -> Option<String> {
    let opened = Database::open(database.access(sign_in).await, &STEPS).await;
    let refusal = Refusal::from(opened.err()?);
    Some(refusal.code().to_owned())
}

#[tokio::test]
async fn instances_that_start_together_change_the_schema_once() {
    let database = TestDatabase::new().await;
    let start = || code(&database, database.sign_in());
    assert_eq!(join!(start(), start(), start()), (None, None, None));
    assert_eq!(start().await, None);
}

#[tokio::test]
async fn an_outage_can_pass_and_a_mistake_cannot() {
    let database = TestDatabase::new().await;
    let guessed = SignIn {
        password: b"guessed".to_vec(),
        ..database.sign_in()
    };
    let refused = code(&database, guessed).await;
    assert_eq!(refused.as_deref(), Some("internal.unexpected"));
    database.lock_out().await;
    let refused = code(&database, database.sign_in()).await;
    assert_eq!(refused.as_deref(), Some("halted.journal"));
}

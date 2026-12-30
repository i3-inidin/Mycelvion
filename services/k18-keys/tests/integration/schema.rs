//! How the unit gets into its database, and what it accepts there.

use k18_keys::adapters::database::{Database, SignIn};
use k18_keys::domain::Refusal;
use tokio::join;

use crate::postgres::TestDatabase;

/// Opens the database as a starting unit does and returns the code of the refusal.
async fn code(database: &TestDatabase, sign_in: SignIn) -> Option<String> {
    let opened = Database::open(database.access(sign_in).await).await;
    opened.err().map(|refusal| refusal.code().to_owned())
}

#[tokio::test]
async fn the_connection_is_that_of_an_installation() {
    let database = TestDatabase::new().await;
    let session = database.open().await;
    let row = session.query_typed_one(
        "SELECT version, client_serial IS NOT NULL FROM pg_stat_ssl WHERE pid = pg_backend_pid()",
        &[],
    );
    let row = row.await.unwrap();
    assert_eq!(row.get::<_, &str>(0), "TLSv1.3");
    assert!(row.get::<_, bool>(1), "the unit shows its certificate");
}

#[tokio::test]
async fn instances_that_start_together_change_the_schema_once() {
    let database = TestDatabase::new().await;
    let start = || code(&database, database.sign_in());
    assert_eq!(join!(start(), start(), start()), (None, None, None));
    assert_eq!(start().await, None);
}

#[tokio::test]
async fn an_unknown_schema_is_refused() {
    for change in [
        "INSERT INTO schema_version (source, number, name, hash) VALUES ('unit', 99, 'later', '')",
        "UPDATE schema_version SET hash = 'other'",
    ] {
        let database = TestDatabase::new().await;
        assert_eq!(code(&database, database.sign_in()).await, None);
        database.open().await.batch_execute(change).await.unwrap();
        let refused = code(&database, database.sign_in()).await;
        assert_eq!(refused.as_deref(), Some("internal.unexpected"), "{change}");
    }
}

#[tokio::test]
async fn an_outage_can_pass_and_a_mistake_cannot() {
    let database = TestDatabase::new().await;
    let stranger = SignIn {
        server: "k13-database".to_owned(),
        ..database.sign_in()
    };
    let guessed = SignIn {
        password: b"guessed".to_vec(),
        ..database.sign_in()
    };
    for sign_in in [stranger, guessed] {
        let refused = code(&database, sign_in).await;
        assert_eq!(refused.as_deref(), Some("internal.unexpected"));
    }
    let nowhere = SignIn {
        address: "127.0.0.1:1".to_owned(),
        ..database.sign_in()
    };
    assert_eq!(
        code(&database, nowhere).await.as_deref(),
        Some("halted.journal")
    );
    database.lock_out().await;
    let locked_out = Database::open(database.access(database.sign_in()).await).await;
    assert!(matches!(locked_out, Err(Refusal::Journal(_))));
}

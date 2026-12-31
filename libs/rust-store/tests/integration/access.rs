//! How a component gets into its database, and whom it takes for the server.

use mycelvion_store::local_database::LocalDatabase;
use mycelvion_store::{Fault, SignIn};

/// Tries to sign in and returns why that did not work.
async fn refused(database: &LocalDatabase, sign_in: SignIn) -> Fault {
    let access = database.access(sign_in).await.unwrap();
    access.open().await.err().unwrap()
}

#[tokio::test]
async fn the_connection_is_that_of_an_installation() {
    let database = LocalDatabase::new("k09").await.unwrap();
    let session = database.open().await.unwrap();
    let row = session.query_typed_one(
        "SELECT version, client_serial IS NOT NULL FROM pg_stat_ssl WHERE pid = pg_backend_pid()",
        &[],
    );
    let row = row.await.unwrap();
    assert_eq!(row.get::<_, &str>(0), "TLSv1.3");
    assert!(row.get::<_, bool>(1), "the component shows its certificate");
}

#[tokio::test]
async fn an_outage_can_pass_and_a_mistake_cannot() {
    let database = LocalDatabase::new("k09").await.unwrap();
    let stranger = SignIn {
        server: "k13-database".to_owned(),
        ..database.sign_in()
    };
    let guessed = SignIn {
        password: b"guessed".to_vec(),
        ..database.sign_in()
    };
    for sign_in in [stranger, guessed] {
        let fault = refused(&database, sign_in).await;
        assert!(matches!(fault, Fault::Defect(_)), "{fault:?}");
    }
    let nowhere = SignIn {
        address: "127.0.0.1:1".to_owned(),
        ..database.sign_in()
    };
    let fault = refused(&database, nowhere).await;
    assert!(matches!(fault, Fault::Away(_)), "{fault:?}");
    database.lock_out().await.unwrap();
    let fault = refused(&database, database.sign_in()).await;
    assert!(matches!(fault, Fault::Away(_)), "{fault:?}");
    database.let_in().await.unwrap();
    assert!(database.open().await.is_ok(), "the outage is over");
}

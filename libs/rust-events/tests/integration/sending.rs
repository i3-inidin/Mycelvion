//! What a unit writes into its table arrives at the event transport.

use std::time::Duration;

use mycelvion_contract::with_causes;
use mycelvion_events::local_transport::LocalTransport;
use mycelvion_service::local_installation::Reserved;
use mycelvion_store::local_database::LocalDatabase;
use mycelvion_wire::Id;
use serde_json::{Value, json};
use tokio::time::sleep;

use crate::unit::{EVENTS, watch};

const LOCKED: &str = "k18.key.locked";

/// Returns what the event says that a key was locked.
fn locked(reason: &str) -> Value {
    json!({"key": "k19.action-token/post-quantum@1", "reason": reason})
}

/// Writes events of one kind into the table, all with one statement.
async fn write(database: &LocalDatabase, name: &str, events: &[(&Id, Value)]) {
    let row = |(id, data): &(&Id, Value)| format!("('{id}', '{name}', now(), '{data}')");
    let rows: Vec<String> = events.iter().map(row).collect();
    let rows = rows.join(", ");
    let statement = format!("INSERT INTO outbox (id, name, time, data) VALUES {rows}");
    let session = database.open().await.unwrap();
    session.batch_execute(&statement).await.unwrap();
}

/// Waits until the table is empty.
async fn sent(database: &LocalDatabase) {
    let session = database.open().await.unwrap();
    for _ in 0..600 {
        let left = session.query_typed("SELECT FROM outbox", &[]).await;
        if left.unwrap().is_empty() {
            return;
        }
        sleep(Duration::from_millis(50)).await;
    }
    panic!("events are still in the table");
}

#[tokio::test]
async fn events_wait_for_the_transport_and_keep_their_order() {
    let database = LocalDatabase::new("k18").await.unwrap();
    let installation = database.installation();
    let transport = LocalTransport::start(installation.authority(), "k18", EVENTS);
    let transport = transport.await.unwrap();
    let ids = [Id::generate(), Id::generate(), Id::generate()];
    let [first, second, third] = &ids;
    let settings = [("EVENTS_ADDRESS", transport.address())];
    let ended = watch(&database, &settings, async |report| {
        report.shows(r#""ready":true"#).await;
        let events = [(first, locked("halt")), (second, locked("compromise"))];
        write(&database, LOCKED, &events).await;
        // The server is there, but nobody has created the stream.
        report.shows("events: k18.key.locked waits since 20").await;
        report.shows("nobody answers there: 503").await;
        report.shows(r#""ready":true"#).await;
        transport.prepare().await.unwrap();
        report.loses("waits since").await;
        sent(&database).await;
        // The transport keeps the first of two events with the same identifier.
        let events = [(first, locked("restore")), (third, locked("restore"))];
        write(&database, LOCKED, &events).await;
        sent(&database).await;
    });
    ended.await.unwrap();
    let stored = transport.events().await.unwrap();
    assert_eq!(stored.len(), 3);
    let reasons = ["halt", "compromise", "restore"];
    for (((subject, event), id), reason) in stored.iter().zip(&ids).zip(reasons) {
        assert_eq!(subject, "mycelvion.k18.keys");
        assert_eq!(event["specversion"], "1.0");
        assert_eq!(event["id"], id.as_str());
        assert_eq!(event["source"], "spiffe://test/k18");
        assert_eq!(event["type"], LOCKED);
        assert_eq!(event["data"], locked(reason));
    }
}

#[tokio::test]
async fn an_event_that_cannot_be_sent_says_why() {
    let database = LocalDatabase::new("k18").await.unwrap();
    let installation = database.installation();
    let start = |workload| LocalTransport::start(installation.authority(), workload, EVENTS);
    let own = start("k18").await.unwrap();
    let other = start("k18-secrets").await.unwrap();
    // Nobody listens there.
    let nowhere = Reserved::new().unwrap();
    let unknown = "k18.events.v1 has no event k18.unknown";
    let wrong_form = "event does not match the contract: /data/reason";
    let wrong_name = "k18-nats answered instead of k18-other";
    for (address, server, name, reason, error) in [
        (own.address(), "k18-nats", "k18.unknown", "halt", unknown),
        (own.address(), "k18-nats", LOCKED, "mood", wrong_form),
        (own.address(), "k18-other", LOCKED, "halt", wrong_name),
        (
            other.address(),
            "k18-nats",
            LOCKED,
            "halt",
            "refuses: Authorization Violation",
        ),
        (
            &nowhere.address,
            "k18-nats",
            LOCKED,
            "halt",
            "Connection refused",
        ),
    ] {
        let database = LocalDatabase::new("k18").await.unwrap();
        let settings = [("EVENTS_ADDRESS", address), ("EVENTS_SERVER", server)];
        let ended = watch(&database, &settings, async |report| {
            report.shows(r#""ready":true"#).await;
            write(&database, name, &[(&Id::generate(), locked(reason))]).await;
            report.shows(error).await;
        });
        ended.await.unwrap();
    }
}

#[tokio::test]
async fn a_unit_needs_the_address_of_the_transport() {
    let database = LocalDatabase::new("k18").await.unwrap();
    let ended = watch(&database, &[], async |_| {}).await;
    let reason = with_causes(ended.unwrap_err().as_ref());
    assert!(
        reason.contains("MYCELVION_K18_EVENTS_ADDRESS is not set"),
        "{reason}"
    );
}

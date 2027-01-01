//! How K13 takes over the journal, and what happens when it does not.

use std::time::Duration;

use k18_keys::domain::facade::SignOrder;
use k18_keys::domain::journal::{Chain, Record};
use k18_keys::domain::store::Input;
use mycelvion_contract::with_causes;
use mycelvion_jose_pq::{Algorithm, SignatureSet};
use mycelvion_store::Session;
use mycelvion_wire::{Id, KeyRef, Timestamp};
use serde_json::json;

use crate::bench::{Bench, call};
use crate::postgres::TestDatabase;
use crate::running::{until, watch};

const TOKEN: &str = "k19.action-token/post-quantum@1";
pub const MINUTE: Duration = Duration::from_mins(1);
const DAY: Duration = Duration::from_hours(24);

/// The chain of an instance that runs no more. Its entries can have any age.
pub fn other() -> Chain {
    Chain::after("k18-other", None)
}

/// The same from before every chain had a name of its own.
pub fn numbered() -> Chain {
    Chain::after("k18-7", None)
}

/// Goes on with a chain as if that had happened some time ago.
pub async fn append(session: &Session, chain: &mut Chain, count: usize, age: Duration) {
    let time = Timestamp::now().before(age);
    let mut statements = Vec::new();
    for _ in 0..count {
        let entry = chain.append(&Record::of(&call("k19"), "sign"), time);
        let entry = entry.unwrap();
        statements.push(format!(
            "INSERT INTO journal VALUES ('{}', {}, '{time}', '{}', '{}');",
            chain.instance(),
            entry.sequence,
            entry.text,
            entry.hash
        ));
    }
    let statements = statements.concat();
    session.batch_execute(&statements).await.unwrap();
}

/// Returns the numbers that a statement finds.
async fn numbers(session: &Session, statement: &str) -> Vec<i64> {
    let found = session.query_typed(statement, &[]).await.unwrap();
    found.iter().map(|row| row.get(0)).collect()
}

/// Returns the first and the last entry of every section that K13 has.
pub fn taken(bench: &Bench) -> Vec<(u64, u64)> {
    let sections = bench.evidence.sections.lock().unwrap();
    let ends = sections.iter().map(|section| &section.content);
    ends.map(|content| (content.from, content.to)).collect()
}

#[tokio::test]
async fn a_section_is_signed_and_handed_over_once() {
    let bench = Bench::new(None).await;
    let session = bench.database.open().await;
    let mut chain = other();
    append(&session, &mut chain, 3, 2 * MINUTE).await;
    for _ in 0..2 {
        bench.facade.hand_over().await.unwrap();
        assert_eq!(taken(&bench), [(1, 3)]);
    }
    let section = bench.evidence.sections.lock().unwrap()[0].clone();
    assert_eq!(section.content.instance, "k18-other");

    let statement = "SELECT signature, evidence FROM sections";
    let row = session.query_typed_one(statement, &[]).await.unwrap();
    let signature = SignatureSet::parse(row.get::<_, &str>(0).as_bytes()).unwrap();
    let signed = section.statement().unwrap();
    bench.verifies(&signed, &signature).await;
    let place = format!("1@{}", section.content.last_hash);
    assert_eq!(row.get::<_, &str>(1), place);

    append(&session, &mut chain, 1, 2 * MINUTE).await;
    bench.facade.hand_over().await.unwrap();
    assert_eq!(taken(&bench), [(1, 3), (4, 4)]);
}

#[tokio::test]
async fn many_entries_do_not_wait() {
    let bench = Bench::new(None).await;
    let session = bench.database.open().await;
    append(&session, &mut other(), 2001, Duration::ZERO).await;
    bench.facade.hand_over().await.unwrap();
    assert_eq!(taken(&bench), [(1, 1000), (1001, 2000)]);
}

#[tokio::test]
async fn a_section_waits_for_k13_and_keeps_its_name() {
    let bench = Bench::new(None).await;
    let session = bench.database.open().await;
    append(&session, &mut other(), 3, 2 * MINUTE).await;
    *bench.evidence.is_away.lock().unwrap() = true;
    let mut names = Vec::new();
    for _ in 0..2 {
        let refused = bench.facade.hand_over().await.unwrap_err();
        assert_eq!(refused.code(), "halted.evidence");
        let row = session.query_typed_one("SELECT id FROM sections", &[]);
        names.push(row.await.unwrap().get::<_, String>(0));
    }
    assert_eq!(names[0], names[1]);
    bench.sign("k19", TOKEN).await.unwrap();
    *bench.evidence.is_away.lock().unwrap() = false;
    bench.facade.hand_over().await.unwrap();
    let section = bench.evidence.sections.lock().unwrap()[0].clone();
    assert_eq!(section.id.as_str(), names[0]);
}

#[tokio::test]
async fn an_entry_about_a_key_does_not_stop_the_journal() {
    let bench = Bench::new(None).await;
    bench.rest("6 minutes").await;
    let session = bench.database.open().await;
    append(&session, &mut other(), 3, 20 * MINUTE).await;
    bench.evidence.nameless.lock().unwrap().push(Id::generate());
    let bench = bench.restart().await;
    let refused = bench.facade.compare().await.unwrap_err();
    assert_eq!(refused.code(), "halted.evidence");
    // This instance does not work, but the others need what it does for all.
    bench.facade.hand_over().await.unwrap();
    assert_eq!(taken(&bench), [(1, 3)]);
    assert!(bench.facade.backlog().unwrap() < MINUTE);
    let refused = bench.sign("k19", TOKEN).await.unwrap_err();
    assert_eq!(refused.code(), "halted.evidence");
}

/// Lets K13 sign a checkpoint.
pub async fn checkpoint(bench: &Bench) {
    let key = KeyRef::parse("k13.checkpoint/post-quantum@1").unwrap();
    let checkpoint = SignOrder {
        purpose: "k13.checkpoint".to_owned(),
        keys: vec![(Algorithm::EdDsa, None), (Algorithm::MlDsa65, Some(key))],
        inputs: vec![Input::Statement(b"tree".to_vec()), Input::Mu([7; 64])],
    };
    bench.facade.sign(&call("k13"), checkpoint).await.unwrap();
}

#[tokio::test]
async fn keys_stop_when_k13_is_too_far_behind() {
    let bench = Bench::new(None).await;
    let session = bench.database.open().await;
    append(&session, &mut other(), 3, 20 * MINUTE).await;
    *bench.evidence.is_away.lock().unwrap() = true;
    bench.facade.hand_over().await.unwrap_err();
    let refused = bench.sign("k19", TOKEN).await.unwrap_err();
    assert_eq!(refused.code(), "halted.evidence");
    assert_eq!(json!(bench.facade.health())["state"], "halted");

    // K13 signs its checkpoints even so, or it could never come back.
    checkpoint(&bench).await;
    *bench.evidence.is_away.lock().unwrap() = false;
    bench.facade.hand_over().await.unwrap();
    bench.sign("k19", TOKEN).await.unwrap();
}

#[tokio::test]
async fn a_changed_journal_is_not_handed_over() {
    let bench = Bench::new(None).await;
    let session = bench.database.open().await;
    append(&session, &mut other(), 3, 2 * MINUTE).await;
    let change = "ALTER TABLE journal DISABLE TRIGGER USER;
        UPDATE journal SET entry = replace(entry, 'k19', 'k02')
            WHERE instance = 'k18-other' AND sequence = 2;
        ALTER TABLE journal ENABLE TRIGGER USER";
    session.batch_execute(change).await.unwrap();
    let refused = bench.facade.hand_over().await.unwrap_err();
    let reason = with_causes(&refused);
    assert!(
        reason.contains("entry 2 of the journal of k18-other"),
        "{reason}"
    );
    assert_eq!(taken(&bench), [(0, 0); 0]);
}

#[tokio::test]
async fn old_entries_go_when_k13_has_them() {
    let bench = Bench::new(None).await;
    let session = bench.database.open().await;
    let mut chain = other();
    for (count, age) in [(1000, 40 * DAY), (1000, 35 * DAY), (2, 10 * DAY)] {
        append(&session, &mut chain, count, age).await;
    }
    bench.facade.hand_over().await.unwrap();
    assert_eq!(taken(&bench), [(1, 1000), (1001, 2000), (2001, 2002)]);
    let statement = "SELECT sequence FROM journal WHERE instance = 'k18-other' ORDER BY 1";
    assert_eq!(numbers(&session, statement).await, [2001, 2002]);
    let statement = "SELECT first FROM sections";
    assert_eq!(numbers(&session, statement).await, [2001]);
    let delete = "DELETE FROM journal WHERE instance = 'k18-other'";
    let refused = session.batch_execute(delete).await.unwrap_err();
    let error = refused.as_db_error().unwrap();
    assert_eq!(error.message(), "the journal only grows");
}

#[tokio::test]
async fn a_chain_that_has_ended_goes_as_a_whole() {
    let bench = Bench::new(None).await;
    let session = bench.database.open().await;
    append(&session, &mut other(), 2, 40 * DAY).await;
    for _ in 0..2 {
        bench.facade.hand_over().await.unwrap();
        assert_eq!(taken(&bench), [(1, 2)]);
    }
    let statement = "SELECT sequence FROM journal WHERE instance = 'k18-other'";
    assert_eq!(numbers(&session, statement).await, [0; 0]);
    let statement = "SELECT last FROM removed";
    assert_eq!(numbers(&session, statement).await, [2]);

    // K13 still has the section, and that is no loss.
    let bench = bench.restart().await;
    assert_eq!(bench.evidence.lost.lock().unwrap().len(), 0);
}

#[tokio::test]
async fn the_unit_hands_over_the_journal_of_every_instance() {
    let database = TestDatabase::new().await;
    let test = watch(&database, async |unit| {
        unit.is_whole().await;
        let mut chain = other();
        append(&database.open().await, &mut chain, 3, 2 * MINUTE).await;
        let sections = || unit.kernel.chain.entries("k18.journal.section");
        until(async || !sections().is_empty()).await;
        let section = &sections()[0];
        assert_eq!(section.source, "k18");
        let fields = json!({"instance": "k18-other", "from": 1, "to": 3,
            "last_hash": section.fields["last_hash"]});
        assert_eq!(section.fields, fields);
    });
    test.await;
}

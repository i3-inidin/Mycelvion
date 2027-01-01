//! The journal in a database that was put back, when K13 has more of it (K18 LLD 4.6).

use std::sync::{Arc, Mutex};
use std::time::Duration;

use k18_keys::adapters::database::STEPS;
use k18_keys::adapters::evidence::EvidenceChain;
use k18_keys::domain::evidence::Evidence;
use k18_keys::domain::journal::{Chain, Record};
use k18_keys::domain::sections::{Content, Loss, Section};
use mycelvion_contract::with_causes;
use mycelvion_store::{Database, Session};
use mycelvion_trust::local_kernel::LocalKernel;
use mycelvion_wire::{Hash, Id, Timestamp};

use crate::bench::{Bench, Taken, call, code};
use crate::chain::writer;
use crate::postgres::TestDatabase;
use crate::sections::{MINUTE, append, numbered, other, taken};

/// Returns the first and the last entry of every section that the database has of the chain, and
/// whether K13 has it.
async fn kept(session: &Session) -> Vec<(i64, i64, bool)> {
    let statement = "SELECT first, last, evidence IS NOT NULL FROM sections
        WHERE instance = 'k18-other' ORDER BY first";
    let found = session.query_typed(statement, &[]).await.unwrap();
    let rows = found.iter();
    rows.map(|row| (row.get(0), row.get(1), row.get(2)))
        .collect()
}

/// Returns the losses that the evidence chain knows.
fn told(bench: &Bench) -> Vec<Loss> {
    bench.evidence.lost.lock().unwrap().clone()
}

/// Returns a section of the chain with an old name, which K13 got two hours ago.
fn old(from: u64, to: u64, last_hash: Hash) -> Section {
    let mut section = section(to, last_hash);
    section.content.instance = "k18-7".to_owned();
    section.content.from = from;
    section.time = Timestamp::now().before(Duration::from_hours(2));
    section
}

/// Returns a section from the beginning of the chain, as somebody else has handed it over.
fn section(to: u64, last_hash: Hash) -> Section {
    Section {
        id: Id::generate(),
        content: Content {
            instance: "k18-other".to_owned(),
            from: 1,
            to,
            last_hash,
        },
        time: Timestamp::now(),
        is_signed: true,
    }
}

/// Returns the hash of an entry of the chain.
async fn hash_of(session: &Session, sequence: u32) -> Hash {
    let statement = format!(
        "SELECT hash FROM journal WHERE instance = 'k18-other' AND sequence = {sequence}"
    );
    let row = session.query_typed_one(&statement, &[]).await.unwrap();
    Hash::parse(row.get::<_, &str>(0)).unwrap()
}

/// Lets K13 have a section of entries.
async fn hand_over(bench: &Bench, session: &Session, chain: &mut Chain) {
    append(session, chain, 2, 2 * MINUTE).await;
    bench.facade.hand_over().await.unwrap();
}

#[tokio::test]
async fn a_section_that_only_k13_knows_is_not_handed_over_again() {
    let bench = Bench::new(None).await;
    let session = bench.database.open().await;
    append(&session, &mut other(), 3, 2 * MINUTE).await;
    drop(session);
    bench.back_up().await;
    bench.facade.hand_over().await.unwrap();

    let bench = bench.put_back().await;
    let session = bench.database.open().await;
    assert_eq!(kept(&session).await, [(1, 3, true)]);
    bench.facade.hand_over().await.unwrap();
    assert_eq!(taken(&bench), [(1, 3)]);
    assert_eq!(told(&bench), [] as [Loss; 0]);
}

#[tokio::test]
async fn k13_learns_which_entries_are_lost() {
    let mut bench = Bench::new(None).await;
    let mut chain = other();
    let session = bench.database.open().await;
    hand_over(&bench, &session, &mut chain).await;
    append(&session, &mut chain, 1, 2 * MINUTE).await;
    let last_hash = hash_of(&session, 3).await;
    drop(session);
    bench.back_up().await;
    let session = bench.database.open().await;
    hand_over(&bench, &session, &mut chain).await;
    hand_over(&bench, &session, &mut chain).await;
    drop(session);
    assert_eq!(taken(&bench), [(1, 2), (3, 5), (6, 7)]);

    let loss = Loss {
        instance: "k18-other".to_owned(),
        last: 3,
        last_hash: Some(last_hash),
        known: 7,
    };
    // The second time K13 knows it already.
    for _ in 0..2 {
        bench = bench.put_back().await;
        let session = bench.database.open().await;
        assert_eq!(kept(&session).await, [(1, 2, true), (3, 3, true)]);
        bench.facade.hand_over().await.unwrap();
        assert_eq!(told(&bench), std::slice::from_ref(&loss));
        assert_eq!(taken(&bench), [(1, 2), (3, 5), (6, 7)]);
        assert!(bench.facade.backlog().unwrap() < MINUTE);
    }
    bench = bench.restart().await;
    assert_eq!(told(&bench), [loss]);
}

#[tokio::test]
async fn a_chain_that_is_lost_as_a_whole_is_told_once() {
    let bench = Bench::new(None).await;
    bench.back_up().await;
    let session = bench.database.open().await;
    hand_over(&bench, &session, &mut other()).await;
    drop(session);
    let mut bench = bench.put_back().await;
    for _ in 0..2 {
        let losses = told(&bench);
        assert_eq!(losses.len(), 1);
        let loss = &losses[0];
        assert_eq!((loss.last, &loss.last_hash, loss.known), (0, &None, 2));
        bench = bench.restart().await;
    }
}

/// Starts the unit after its update, with what the program before it has left in the journal and
/// what K13 has got from it.
async fn updated(entries: impl AsyncFnOnce(&Session), sections: Vec<Section>) -> Bench {
    let database = TestDatabase::new().await;
    let access = database.access(database.sign_in()).await;
    Database::open(access, &STEPS[..7]).await.unwrap();
    let compared = "INSERT INTO comparison (until, running, locks) VALUES (now(), now(), now())";
    let session = database.open().await;
    session.batch_execute(compared).await.unwrap();
    entries(&session).await;
    let evidence = Taken {
        sections: Mutex::new(sections),
        ..Taken::default()
    };
    let keys = database.keys();
    Bench::start(Arc::new(database), Arc::new(evidence), None, keys).await
}

#[tokio::test]
async fn a_program_that_knows_no_losses_leaves_them_to_the_next_one() {
    let entries = async |session: &Session| {
        append(session, &mut numbered(), 2, 2 * MINUTE).await;
    };
    let known = old(1, 4, Hash::sha256(b"4"));
    let bench = updated(entries, vec![known]).await;
    let losses = told(&bench);
    assert_eq!(losses.len(), 1);
    assert_eq!((losses[0].last, losses[0].known), (2, 4));
}

#[tokio::test]
async fn a_number_that_was_given_again_does_not_stop_the_journal() {
    let entries = async |session: &Session| {
        append(session, &mut numbered(), 3, 2 * MINUTE).await;
    };
    let before = old(1, 2, Hash::sha256(b"before the restore"));
    let bench = updated(entries, vec![before]).await;
    let session = bench.database.open().await;
    append(&session, &mut other(), 2, 2 * MINUTE).await;
    bench.facade.hand_over().await.unwrap();
    let losses = told(&bench);
    assert_eq!(losses.len(), 1);
    // The database has more than K13, but of another life.
    assert_eq!((losses[0].last, losses[0].known), (3, 2));
    let sections = bench.evidence.sections.lock().unwrap().clone();
    let names = sections.iter().map(|one| one.content.instance.as_str());
    assert_eq!(names.collect::<Vec<_>>(), ["k18-7", "k18-other"]);
    assert!(bench.facade.backlog().unwrap() < MINUTE);
}

#[tokio::test]
async fn entries_that_went_before_the_update_are_not_lost() {
    let mut chain = numbered();
    let gone = chain.append(&Record::of(&call("k19"), "sign"), Timestamp::now());
    let first = old(1, 1, gone.unwrap().hash);
    let entries = async |session: &Session| append(session, &mut chain, 2, 2 * MINUTE).await;
    let bench = updated(entries, vec![first]).await;
    assert_eq!(told(&bench), [] as [Loss; 0]);
}

#[tokio::test]
async fn an_entry_that_is_gone_too_early_stops_the_start() {
    let bench = Bench::new(None).await;
    let session = bench.database.open().await;
    append(&session, &mut other(), 3, 2 * MINUTE).await;
    let known = section(2, hash_of(&session, 2).await);
    bench.evidence.sections.lock().unwrap().push(known);
    let change = "ALTER TABLE journal DISABLE TRIGGER USER;
        DELETE FROM journal WHERE instance = 'k18-other' AND sequence = 2;
        ALTER TABLE journal ENABLE TRIGGER USER";
    session.batch_execute(change).await.unwrap();
    *bench.evidence.is_away.lock().unwrap() = true;
    let bench = bench.restart().await;
    *bench.evidence.is_away.lock().unwrap() = false;
    let refused = bench.facade.compare().await.unwrap_err();
    let reason = with_causes(&refused);
    let said = "another entry 2 of the journal of k18-other";
    assert!(reason.contains(said), "{reason}");
    assert_eq!(told(&bench), [] as [Loss; 0]);
}

#[tokio::test]
async fn before_the_comparison_there_are_no_new_sections() {
    let bench = Bench::new(None).await;
    bench.rest("6 minutes").await;
    let session = bench.database.open().await;
    append(&session, &mut other(), 3, 2 * MINUTE).await;
    drop(session);
    bench.back_up().await;
    bench.facade.hand_over().await.unwrap();
    *bench.evidence.is_away.lock().unwrap() = true;
    let bench = bench.put_back().await;
    let session = bench.database.open().await;
    bench.facade.hand_over().await.unwrap();
    assert_eq!(kept(&session).await, [(0, 0, false); 0]);
    *bench.evidence.is_away.lock().unwrap() = false;
    bench.facade.compare().await.unwrap();
    assert_eq!(kept(&session).await, [(1, 3, true)]);
}

#[tokio::test]
async fn another_section_with_the_same_beginning_is_found() {
    let bench = Bench::new(None).await;
    let session = bench.database.open().await;
    append(&session, &mut other(), 3, 2 * MINUTE).await;
    // Somebody has handed over the first two entries, and this database does not know that.
    let first = section(2, hash_of(&session, 2).await);
    bench.evidence.sections.lock().unwrap().push(first);
    let refused = code(bench.facade.hand_over().await);
    assert_eq!(refused.as_deref(), Some("conflict.idempotency"));
    bench.facade.compare().await.unwrap();
    bench.facade.hand_over().await.unwrap();
    assert_eq!(kept(&session).await, [(1, 2, true), (3, 3, true)]);
    assert_eq!(taken(&bench), [(1, 2), (3, 3)]);
}

#[tokio::test]
async fn a_journal_that_says_something_else_than_k13_stops_the_start() {
    let bench = Bench::new(None).await;
    let session = bench.database.open().await;
    hand_over(&bench, &session, &mut other()).await;
    let change = "DELETE FROM sections WHERE instance = 'k18-other'";
    session.batch_execute(change).await.unwrap();
    bench.evidence.sections.lock().unwrap()[0].content.last_hash = Hash::sha256(b"another");
    bench.facade.compare().await.unwrap();
    bench.facade.hand_over().await.unwrap_err();
    let refused = bench.facade.compare().await.unwrap_err();
    let reason = with_causes(&refused);
    let said = "another entry 2 of the journal of k18-other";
    assert!(reason.contains(said), "{reason}");
}

#[tokio::test]
async fn the_evidence_chain_gives_back_what_it_got() {
    let database = TestDatabase::new().await;
    let kernel = LocalKernel::start_in(database.installation())
        .await
        .unwrap();
    let chain = EvidenceChain::new(writer(&kernel, "k18").await);
    let first = section(3, Hash::sha256(b"3"));
    let place = chain.take_over(&first).await.unwrap();
    assert_eq!(chain.take_over(&first).await.unwrap(), place);
    let other = section(4, Hash::sha256(b"4"));
    assert!(chain.take_over(&other).await.unwrap_err().is_other());
    let known = chain.sections(None).await.unwrap();
    assert_eq!(known.len(), 1);
    let known = &known[0];
    assert_eq!((&known.content, &known.place), (&first.content, &place));

    for loss in [
        Loss {
            instance: "k18-other".to_owned(),
            last: 2,
            last_hash: Some(Hash::sha256(b"2")),
            known: 3,
        },
        Loss {
            instance: "k18-8".to_owned(),
            last: 0,
            last_hash: None,
            known: 9,
        },
    ] {
        let place = chain.lost(&loss).await.unwrap();
        let since = Timestamp::now().before(Duration::from_mins(1));
        let told = chain.losses(Some(since)).await.unwrap();
        assert_eq!(told.last(), Some(&(loss, place)));
    }
}

//! Writing evidence to a stand-in that checks every entry as K13 does, and finding it there.

use std::sync::Arc;
use std::time::Duration;

use mycelvion_callctx::Call;
use mycelvion_contract::Problem;
use mycelvion_service::local_installation::catalogue;
use mycelvion_service::{Input, Parts, Provided, Server};
use mycelvion_trust::evidence::{self, Entry, Foreign, Stored, Writer};
use mycelvion_trust::halt;
use mycelvion_trust::local_kernel::{LocalKernel, Written, parts};
use mycelvion_wire::{Hash, Timestamp};
use serde_json::{Value, json};

use crate::HALTS;

const KIND: &str = "k18.journal.section";

/// Returns the evidence writer of a unit.
async fn writer(kernel: &LocalKernel, component: &str) -> Writer {
    let provider = evidence::provider(kernel.chain.address()).unwrap();
    let calls = kernel.installation.client(component, provider).await;
    let number = component.split('-').next().unwrap();
    Writer::new(component, calls.unwrap(), catalogue(number).unwrap()).unwrap()
}

/// Returns an entry about a section of K18's journal.
fn section(last: u32) -> Entry {
    let fields = json!({"instance": "k18-1", "from": 1, "to": last});
    Entry::new(KIND, fields)
}

/// Returns the code of a problem and that of its origin.
fn codes(problem: &Problem) -> (String, String) {
    (problem.code().to_owned(), problem.origin().code)
}

#[tokio::test]
async fn an_entry_names_its_source_and_run() {
    let kernel = LocalKernel::start().await.unwrap();
    let (writer, call) = (writer(&kernel, "k18").await, Call::start("operations"));
    let first = writer.write(&call, section(7)).await.unwrap();
    let second = writer.write(&call, section(7)).await.unwrap();
    assert_ne!(first, second, "a new entry has the place of another one");
    let entries = kernel.chain.entries(KIND);
    assert_eq!(entries.len(), 2);
    assert_eq!(entries[0].source, "k18");
    assert_eq!(entries[0].purpose, "operations");
    assert_eq!(entries[0].run, call.run.as_str());
    assert_eq!(entries[0].fields["to"], 7);
}

#[tokio::test]
async fn the_same_name_is_the_same_entry() {
    let kernel = LocalKernel::start().await.unwrap();
    let (writer, call) = (writer(&kernel, "k18").await, Call::start("operations"));
    let named = |last| section(last).named("section-1");
    let first = writer.write(&call, named(7)).await.unwrap();
    let again = writer.write(&call, named(7)).await.unwrap();
    assert_eq!(first, again);
    let other = writer.write(&call, named(8)).await.unwrap_err();
    let expected = ("k18.internal.unexpected", "k13.conflict.idempotency");
    assert_eq!(
        codes(&other),
        (expected.0.to_owned(), expected.1.to_owned())
    );
    assert_eq!(kernel.chain.entries(KIND).len(), 1);
}

#[tokio::test]
async fn a_defect_is_found_before_sending() {
    let kernel = LocalKernel::start().await.unwrap();
    let (writer, call) = (writer(&kernel, "k18").await, Call::start("operations"));
    for (kind, fields) in [
        ("k18.unknown", json!({})),
        ("k13.checkpoint", json!({})),
        (KIND, json!({"question": "x"})),
        (KIND, json!({"instance": "a name with spaces"})),
        (KIND, json!([])),
    ] {
        let defect = writer.write(&call, Entry::new(kind, fields)).await;
        let (code, origin) = codes(&defect.unwrap_err());
        assert_eq!(code, "k18.internal.unexpected", "{kind}");
        assert_eq!(origin, code, "{kind} was sent");
    }
}

#[tokio::test]
async fn without_a_confirmation_the_component_halts() {
    let kernel = LocalKernel::start().await.unwrap();
    let (writer, call) = (writer(&kernel, "k18").await, Call::start("operations"));
    for reason in ["halted.provider", "forbidden.denied"] {
        kernel.chain.fail(Some(reason));
        let halted = writer.write(&call, section(7)).await.unwrap_err();
        let expected = ("k18.halted.evidence".to_owned(), format!("k13.{reason}"));
        assert_eq!(codes(&halted), expected);
    }
    kernel.chain.fail(None);
    writer.write(&call, section(7)).await.unwrap();
}

#[tokio::test]
async fn a_component_finds_its_own_entries_of_all_epochs() {
    let kernel = LocalKernel::start().await.unwrap();
    let (writer, call) = (writer(&kernel, "k18").await, Call::start("operations"));
    let start = Timestamp::now();
    let mut places = Vec::new();
    // More than one answer has room for, and an epoch without any entry.
    for entries in [5, 0, 1] {
        for last in 0..entries {
            places.push(writer.write(&call, section(last)).await.unwrap());
        }
        kernel.chain.begin_epoch();
    }
    let fields = json!({"operation": "sign", "code": "k18.forbidden.rule"});
    let other = Entry::new("system.refused", fields);
    writer.write(&call, other).await.unwrap();
    let reader = writer.reader();
    let found = reader.since(&call, KIND, start).await.unwrap();
    let lasts: Vec<_> = found.iter().map(|entry| &entry.fields["to"]).collect();
    assert_eq!(lasts, [0, 1, 2, 3, 4, 0]);
    let leaves = found.iter().map(|entry| (entry.sequence, &entry.leaf));
    let written = places.iter().map(|place| (place.sequence, &place.hash));
    assert!(leaves.eq(written));
    let later = start.after(Duration::from_hours(1));
    assert!(reader.since(&call, KIND, later).await.unwrap().is_empty());
}

#[tokio::test]
async fn an_entry_says_which_unit_has_written_it() {
    let kernel = LocalKernel::start().await.unwrap();
    let (own, call) = (writer(&kernel, "k18").await, Call::start("operations"));
    let other = Entry::new("system.refused", json!({"code": "k18.forbidden.edge"}));
    let of_k13 = Entry::new("system.refused", json!({"code": "k13.forbidden.edge"}));
    let units = [("k18-installer", other), ("k13", of_k13)];
    for (unit, entry) in units {
        let writer = writer(&kernel, unit).await;
        writer.write(&call, entry).await.unwrap();
    }
    let start = Timestamp::now().before(Duration::from_hours(1));
    let found = own.reader().since(&call, "system.refused", start).await;
    let found = found.unwrap();
    let units: Vec<_> = found.iter().filter_map(Stored::unit).collect();
    assert_eq!(units, ["k18-installer"]);
}

#[tokio::test]
async fn an_entry_of_somebody_else_ends_the_reading() {
    const KIND: &str = "k18.key.destroyed";
    // The last part of the second one is the name of the right unit.
    for unit in ["k18-installer", "k18-installer/k18"] {
        let kernel = LocalKernel::start().await.unwrap();
        let (writer, call) = (writer(&kernel, "k18").await, Call::start("operations"));
        let own = Entry::new(KIND, json!({"grade": "N2"}));
        writer.write(&call, own).await.unwrap();
        let start = Timestamp::now().before(Duration::from_hours(1));
        let reader = writer.reader();
        assert_eq!(reader.since(&call, KIND, start).await.unwrap().len(), 1);
        let own = kernel.chain.entries(KIND).remove(0);
        kernel.chain.forge(Written {
            source: unit.to_owned(),
            ..own
        });
        let ended = reader.since(&call, KIND, start).await.unwrap_err();
        assert_eq!(ended.code(), "k18.halted.evidence");
        let reason = Foreign::behind(&ended).unwrap().to_string();
        let place = "entry 1 of epoch 1, type k18.key.destroyed";
        // The stand-in makes the hash of an entry from its epoch and its place.
        let leaf = Hash::sha256(b"1/1");
        let expected = format!("{place}, by \"spiffe://test/{unit}\", hash {leaf}: ");
        assert_eq!(reason, expected + "this unit may not write the type");
        kernel.chain.fail(Some("halted.provider"));
        let silent = reader.since(&call, KIND, start).await.unwrap_err();
        assert_eq!(silent.code(), ended.code());
        assert!(Foreign::behind(&silent).is_none());
    }
}

/// A release reads what earlier ones have written, and does not guess what a newer one has meant.
#[tokio::test]
async fn an_entry_of_a_newer_release_ends_the_reading() {
    const KIND: &str = "k18.key.destroyed";
    let kernel = LocalKernel::start().await.unwrap();
    let (writer, call) = (writer(&kernel, "k18").await, Call::start("operations"));
    let own = Entry::new(KIND, json!({"grade": "N2"}));
    writer.write(&call, own).await.unwrap();
    let start = Timestamp::now().before(Duration::from_hours(1));
    let (reader, own) = (writer.reader(), kernel.chain.entries(KIND).remove(0));
    let current = own.version;
    kernel.chain.forge(Written {
        version: current - 1,
        ..own.clone()
    });
    let found = reader.since(&call, KIND, start).await.unwrap();
    let versions: Vec<_> = found.iter().map(|entry| entry.version).collect();
    assert_eq!(versions, [current, current - 1]);
    kernel.chain.forge(Written {
        version: current + 1,
        ..own
    });
    let ended = reader.since(&call, KIND, start).await.unwrap_err();
    assert_eq!(ended.code(), "k18.halted.evidence");
    let reason = Foreign::behind(&ended).unwrap().to_string();
    let expected = format!(
        "this release does not know version {} of the type",
        current + 1
    );
    assert!(reason.ends_with(&expected), "{reason}");
}

#[tokio::test]
async fn a_part_of_the_entries_is_no_answer() {
    let kernel = LocalKernel::start().await.unwrap();
    let writer = writer(&kernel, "k18").await;
    let call = Call::start("operations");
    writer.write(&call, section(7)).await.unwrap();
    kernel.chain.fail(Some("halted.provider"));
    let start = Timestamp::now().before(Duration::from_hours(1));
    let halted = writer.reader().since(&call, KIND, start).await.unwrap_err();
    assert_eq!(halted.code(), "k18.halted.evidence");
}

/// Asks K14 for its state as a component that is not among its consumers, and returns the answer.
async fn ask(kernel: &LocalKernel, address: &str) -> Problem {
    let provider = halt::provider(address).unwrap();
    let calls = kernel.installation.client("k13", provider).await.unwrap();
    let call = Call::start("operations");
    let state = calls.call::<Value>(&call, "getState", Input::new()).await;
    state.unwrap_err()
}

#[tokio::test]
async fn a_refusal_is_written_before_it_leaves() {
    let kernel = LocalKernel::start().await.unwrap();
    let recorder = writer(&kernel, "k14").await;
    let provided = Provided::new(HALTS).unwrap();
    let server = Server::new(Parts {
        recorder: Some(Arc::new(recorder)),
        ..parts("k14", provided).unwrap()
    });
    let server = server.unwrap();
    let address = kernel.installation.serve("k14", server).await.unwrap();
    let problem = ask(&kernel, &address).await;
    let refused = problem.received().unwrap();
    assert_eq!(refused.code(), "k14.forbidden.edge");
    assert!(refused.evidence().is_some());
    let entries = kernel.chain.entries("system.refused");
    let expected = json!({
        "operation": "getState", "caller": "k13", "code": "k14.forbidden.edge"});
    assert_eq!(entries.len(), 1);
    assert_eq!(entries[0].source, "k14");
    assert_eq!(entries[0].fields, expected);
    kernel.chain.fail(Some("halted.provider"));
    let problem = ask(&kernel, &address).await;
    let halted = problem.received().unwrap();
    assert_eq!(halted.code(), "k14.halted.evidence");
}

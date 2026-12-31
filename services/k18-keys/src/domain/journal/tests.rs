//! The hash chain and what it finds.

use mycelvion_callctx::Call;
use mycelvion_wire::{Hash, KeyRef, Timestamp};
use serde_json::Value;

use super::{Chain, Outcome, Record, Written};

fn record(result: Outcome) -> Record {
    let call = Call {
        caller: Some("k19".to_owned()),
        ..Call::start("operations")
    };
    Record {
        keys: vec![KeyRef::parse("k19.action-token/post-quantum@1").unwrap()],
        inputs: vec![Hash::sha256(b"input")],
        result,
        ..Record::of(&call, "sign")
    }
}

/// Writes a chain of five entries.
fn written() -> Vec<Written> {
    let mut chain = Chain::after("k18-1", None);
    let mut append = |_| {
        let entry = chain.append(&record(Outcome::Requested), Timestamp::now());
        entry.unwrap()
    };
    (0..5).map(&mut append).collect()
}

/// Returns the place where a chain is broken.
fn broken(entries: &[Written]) -> Option<String> {
    let mut chain = Chain::after("k18-1", None);
    let mut faults = entries.iter().map(|entry| chain.follow(entry));
    faults.find_map(Result::err).map(|error| error.to_string())
}

#[test]
fn every_entry_names_the_one_before() {
    let entries = written();
    let first: Value = serde_json::from_str(&entries[0].text).unwrap();
    let second: Value = serde_json::from_str(&entries[1].text).unwrap();
    assert_eq!(first.get("previous"), None);
    assert_eq!(second["previous"], entries[0].hash.as_str());
    assert_eq!(second["sequence"], 2);
    assert_eq!(second["result"], "requested");
    assert_eq!(broken(&entries), None);
}

#[test]
fn a_chain_goes_on_where_it_ended() {
    let entries = written();
    let last = (5, entries[4].hash.clone());
    let mut chain = Chain::after("k18-1", Some(last.clone()));
    let next = chain.append(&record(Outcome::Ok), Timestamp::now());
    let mut reader = Chain::after("k18-1", Some(last));
    reader.follow(&next.unwrap()).unwrap();
    assert_eq!(reader, chain);
}

#[test]
fn changes_are_found() {
    let entries = written();
    let change = |edit: fn(&mut Vec<Written>)| {
        let mut copy = entries.clone();
        edit(&mut copy);
        broken(&copy).unwrap_or_default()
    };
    let text = change(|entries| entries[2].text = entries[2].text.replace("k19", "k02"));
    assert!(text.contains("entry 3") && text.contains("fit its hash"));
    let missing = change(|entries| drop(entries.remove(3)));
    assert!(missing.contains("entry 4") && missing.contains("does not follow"));
    let swapped = change(|entries| entries.swap(0, 1));
    assert!(swapped.contains("entry 1"));
    let rewritten = change(|entries| {
        entries[1].text = entries[1].text.replace("k19", "k02");
        entries[1].hash = Hash::sha256(entries[1].text.as_bytes());
    });
    assert!(rewritten.contains("entry 3"));
}

//! The names of what is destroyed, and what a certificate says.

use mycelvion_wire::{Id, KeyRef, Timestamp};
use serde_json::{Value, json};

use super::{Content, GRADE, Reason, Subject};

const RING: &str = "k13.person/p-01h2xcejqtf2nbrexx3vqjhp41/2026/standard";
const VERSION: &str = "k13.person/p-01h2xcejqtf2nbrexx3vqjhp41-2026-standard@3";
const REQUEST: &str = "0198c5a0-0000-7000-8000-000000000001";

fn time(text: &str) -> Timestamp {
    Timestamp::parse(text).unwrap()
}

/// Returns what is known when a destruction is accepted.
fn content(subject: &str) -> Content {
    Content {
        id: Id::parse("0198c5a0-0000-7000-8000-000000000002").unwrap(),
        subject: Subject::parse(subject).unwrap(),
        versions: vec![1, 3],
        reason: Reason::DataSubjectErasure,
        request: Id::parse(REQUEST).unwrap(),
        requested: time("2026-12-30T10:00:00Z"),
        executed: None,
        backup_free_from: None,
        grade: GRADE,
    }
}

#[test]
fn a_ring_and_a_version_of_its_key_are_told_apart() {
    let versions = [1, 3].map(|number| {
        let key = VERSION.trim_end_matches("@3");
        KeyRef::parse(format!("{key}@{number}")).unwrap()
    });
    for (text, covered) in [(RING, [true, true]), (VERSION, [false, true])] {
        let subject = Subject::parse(text).unwrap();
        assert_eq!(subject.to_string(), text);
        assert_eq!(subject.purpose(), "k13.person");
        assert_eq!(subject.key(), versions[0].key());
        let covers = versions.each_ref().map(|version| subject.covers(version));
        assert_eq!(covers, covered, "{text}");
        assert_eq!(content(text).keys().unwrap(), versions);
    }
    Subject::parse("k13.person/somebody").unwrap_err();
    Subject::parse("somebody@3").unwrap_err();
}

#[test]
fn the_end_of_a_ring_also_proves_that_of_its_versions() {
    let parse = |text| Subject::parse(text).unwrap();
    let token = "k02.access-token/post-quantum@1";
    for (text, subjects) in [
        (RING, vec![RING]),
        (VERSION, vec![VERSION, RING]),
        (token, vec![token]),
    ] {
        let subjects: Vec<_> = subjects.into_iter().map(parse).collect();
        assert_eq!(parse(text).proven_by(), subjects, "{text}");
    }
}

#[test]
fn every_reason_has_one_name() {
    for reason in Reason::ALL {
        assert_eq!(json!(reason), json!(reason.name()));
        assert_eq!(Reason::parse(reason.name()), Some(reason));
    }
    assert_eq!(Reason::parse("curiosity"), None);
    let ends = Reason::ALL.map(Reason::ends_data);
    assert_eq!(ends, [true, true, false, false]);
    for reason in Reason::ALL {
        let proven_by = Reason::ALL.map(|other| reason.proven_by().contains(&other));
        let needs = if reason.ends_data() { ends } else { [true; 4] };
        assert_eq!(proven_by, needs, "{}", reason.name());
    }
}

#[test]
fn the_state_follows_from_the_times() {
    let now = time("2026-12-30T12:00:00Z");
    let mut content = content(RING);
    assert_eq!(content.state(now), "requested");
    content.executed = Some(time("2026-12-30T10:00:01Z"));
    content.backup_free_from = Some(time("2026-12-30T12:00:01Z"));
    assert_eq!(content.state(now), "executed");
    content.backup_free_from = Some(now);
    assert_eq!(content.state(now), "complete");
}

#[test]
fn the_signature_covers_everything_the_certificate_says() {
    let mut content = content(RING);
    content.executed = Some(time("2026-12-30T10:00:01Z"));
    content.backup_free_from = Some(time("2027-01-29T10:00:01Z"));
    let signed: Value = serde_json::from_slice(&content.statement().unwrap()).unwrap();
    let mut said = json!(content);
    assert_eq!(said["ring"], RING);
    assert_eq!(said.get("key"), None);
    assert_eq!(said["versions"], json!([1, 3]));
    said["type"] = json!("k18.destruction");
    assert_eq!(signed, said);
    let version = json!(self::content(VERSION));
    assert_eq!(version["key"], VERSION);
    assert_eq!(version.get("executed"), None);
}

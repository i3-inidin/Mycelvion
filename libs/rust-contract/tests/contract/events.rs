//! Where a component publishes an event, and which form the event has.

use mycelvion_contract::{Contract, EventType};

const EVENTS: &[u8] = include_bytes!("generated/k18.events.v1.json");

/// An event without its data.
const LOCKED: &str = r#"{"specversion":"1.0","id":"0197c2a4-5e1c-7d2a-9b8f-3a5d2c1e4f60",
    "source":"spiffe://test/k18","type":"k18.key.locked","time":"2026-12-31T10:00:00.000Z""#;

#[test]
fn an_event_has_its_subject_and_form() {
    let events = Contract::load(EVENTS).unwrap();
    assert!(events.event_type("k18.unknown").is_none());
    assert!(events.operations().is_empty());
    let locked = events.event_type("k18.key.locked").unwrap();
    assert_eq!(locked.subject(), "mycelvion.k18.keys");
    let mut names = events.event_types().iter().map(EventType::name);
    assert_eq!(names.next(), Some("k18.key.created"));
    for (data, fits) in [
        (
            r#"{"key":"k19.action-token/post-quantum@1","reason":"halt"}"#,
            true,
        ),
        (
            r#"{"key":"k19.action-token/post-quantum@1","reason":"mood"}"#,
            false,
        ),
        (r#"{"reason":"halt"}"#, false),
        ("[]", false),
    ] {
        let event = format!(r#"{LOCKED},"data":{data}}}"#);
        let checked = locked.check(event.as_bytes());
        assert_eq!(checked.is_ok(), fits, "{event}");
    }
    assert!(locked.check(LOCKED.as_bytes()).is_err(), "cut off");
}

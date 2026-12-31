//! Accepted and refused forms of the common contract types, and canonical JSON.

use std::time::Duration;

use mycelvion_wire::{Area, Hash, Id, KeyRef, Malformed, Pseudonym, Timestamp, canonical, read};
use serde::Deserialize;
use serde_json::{Value, json};

const SIXTY_FOUR: &str = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef";

#[derive(Debug, Deserialize)]
struct Record {
    id: Id,
    area: Area,
    key: KeyRef,
    hash: Hash,
    principal: Pseudonym,
    time: Timestamp,
}

#[test]
fn reading_checks_every_type() {
    let valid = json!({
        "id": "0193c1a2-0000-7000-8000-000000000000",
        "area": "sales",
        "key": "k13.checkpoint/main@3",
        "hash": format!("sha256:{SIXTY_FOUR}"),
        "principal": "p-0123456789abcdefghijklmnop",
        "time": "2026-12-14T16:01:02.345Z",
    });
    let record: Record = read(valid.to_string().as_bytes()).unwrap();
    assert!(record.principal.is_person());
    assert_eq!(record.id.as_str(), "0193c1a2-0000-7000-8000-000000000000");
    assert_eq!(record.area.to_string(), "sales");
    assert_eq!(record.hash.as_str().len(), 71);
    assert_eq!(record.time.to_string(), "2026-12-14T16:01:02.345Z");
    assert_eq!(record.key.purpose(), "k13.checkpoint");
    assert_eq!(record.key.key(), "k13.checkpoint/main");
    assert_eq!(record.key.version(), Some(3));
    for (member, broken) in [
        ("id", "x".to_owned()),
        ("id", "0193c1a2-0000-4000-8000-000000000000".to_owned()),
        ("id", "0193C1A2-0000-7000-8000-000000000000".to_owned()),
        ("id", "0193c1a2-0000-7000-c000-000000000000".to_owned()),
        ("id", "0193c1a2000070008000000000000000".to_owned()),
        ("area", "Sales".to_owned()),
        ("area", "s".to_owned()),
        ("key", "k13.checkpoint".to_owned()),
        ("key", "k13.checkpoint/main".to_owned()),
        ("key", "/main@1".to_owned()),
        ("hash", "sha256:abc".to_owned()),
        ("hash", format!("md5:{SIXTY_FOUR}")),
        ("hash", format!("sha256:{}", SIXTY_FOUR.to_uppercase())),
        ("principal", "jane".to_owned()),
        ("principal", "p-0123456789ABCDEFGHIJKLMNOP".to_owned()),
        ("time", "2026-12-14T17:01:02.345+01:00".to_owned()),
        ("time", "yesterday".to_owned()),
    ] {
        let mut changed = valid.clone();
        changed[member] = Value::from(broken.as_str());
        let result: Result<Record, Malformed> = read(changed.to_string().as_bytes());
        assert!(result.is_err(), "{member} {broken} was accepted");
    }
}

#[test]
fn a_version_that_no_key_has_is_not_a_version() {
    for text in ["a/b@01", "a/b@99999999999"] {
        assert_eq!(KeyRef::parse(text).unwrap().version(), None);
    }
}

#[test]
fn new_values_have_the_form_of_the_contract() {
    let id = Id::generate();
    assert_eq!(Id::parse(id.as_str()).unwrap(), id);
    let hash = Hash::sha256(b"");
    assert_eq!(
        hash.as_str(),
        "sha256:e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
    );
    let octets = hash.octets();
    assert_eq!(
        (octets.len(), &octets[..4]),
        (32, &[0xe3, 0xb0, 0xc4, 0x42][..])
    );
    let now = Timestamp::now();
    assert_eq!(Timestamp::parse(&now.to_string()).unwrap(), now);
    let later = now.after(Duration::from_millis(1500));
    assert!(later > now);
    assert_eq!(later.before(Duration::from_millis(1500)), now);
    assert_eq!(later.since(now), Duration::from_millis(1500));
    assert_eq!(now.since(later), Duration::ZERO);
}

#[test]
fn canonical_form_follows_rfc_8785() {
    // Members sort by UTF-16 code units: U+1F600 has the unit D83D and comes before U+FB33.
    let value = json!({
        "b": 1, "a": [1000, -7, "\u{e9}\n\u{1}"], "\u{20ac}": null, "1": true,
        "\u{fb33}": 1, "\u{1f600}": 2,
    });
    let expected = "{\"1\":true,\"a\":[1000,-7,\"\u{e9}\\n\\u0001\"],\"b\":1,\"\u{20ac}\":null,\
                    \"\u{1f600}\":2,\"\u{fb33}\":1}";
    assert_eq!(
        String::from_utf8(canonical(&value).unwrap()).unwrap(),
        expected
    );
}

#[test]
fn canonical_numbers_are_those_of_ecmascript() {
    // The text as it is read, and what RFC 8785 wants; the long ones are from its appendix B.
    let cases = [
        ("120000", "120000"),
        ("1.2e5", "120000"),
        ("1.0", "1"),
        ("-0", "0"),
        ("-0.0", "0"),
        ("0.10", "0.1"),
        ("-25e-1", "-2.5"),
        ("0.000001", "0.000001"),
        ("0.0000001", "1e-7"),
        ("0.00000125", "0.00000125"),
        ("-0.000000125", "-1.25e-7"),
        ("9.999999999999997e-7", "9.999999999999997e-7"),
        ("5e-324", "5e-324"),
        ("333333333.33333325", "333333333.33333325"),
        ("333333333.3333332", "333333333.3333332"),
        ("333333333.3333333", "333333333.3333333"),
        ("9007199254740991", "9007199254740991"),
        ("9007199254740991.0", "9007199254740991"),
        ("-9007199254740991", "-9007199254740991"),
    ];
    for (text, expected) in cases {
        let value: Value = read(text.as_bytes()).unwrap();
        let written = String::from_utf8(canonical(&value).unwrap()).unwrap();
        assert_eq!(written, expected, "{text}");
    }
}

#[test]
fn canonical_form_refuses_numbers_that_readers_change() {
    for text in ["9007199254740992", "-9007199254740992", "1e16", "1e300"] {
        let value: Value = read(text.as_bytes()).unwrap();
        assert!(canonical(&value).is_err(), "{text} was accepted");
    }
}

#[test]
fn ambiguous_texts_are_refused() {
    for (name, text) in [
        ("member twice", b"{\"a\":1,\"a\":2}".as_slice()),
        ("inner member twice", b"[{\"b\":{\"a\":1,\"a\":1}}]"),
        ("lone surrogate", b"{\"a\":\"\\ud800\"}"),
        ("invalid UTF-8", b"{\"a\":\"\xff\"}"),
        ("trailing data", b"{} {}"),
        ("not JSON", b"{a:1}"),
        ("nothing", b""),
    ] {
        assert!(read::<Value>(text).is_err(), "{name} was accepted");
    }
}

#[test]
fn errors_do_not_quote_the_value() {
    let error = read::<Record>(b"{\"id\":\"jane.doe\"}").unwrap_err();
    assert!(!error.to_string().contains("jane"), "{error}");
}

//! Which component writes an entry of the evidence chain, and which fields the entry may have.

use mycelvion_contract::Contract;

const TYPES: &[u8] = include_bytes!("generated/k13.event-types.v1.json");

#[test]
fn a_type_has_its_writers_and_fields() {
    let types = Contract::load(TYPES).unwrap();
    assert!(types.evidence_type("k18.unknown").is_none());
    let refused = types.evidence_type("system.refused").unwrap();
    assert!(refused.allows_writer("k09-connector-graph"));
    let section = types.evidence_type("k18.journal.section").unwrap();
    assert_eq!(section.version(), 1);
    assert!(section.allows_writer("k18") && !section.allows_writer("k13"));
    assert!(section.exact() && !section.allows_writer("k18-secrets"));
    let update = types.evidence_type("k18.update").unwrap();
    assert!(update.allows_writer("k18-secrets") && !update.exact());
    let destroyed = types.evidence_type("k18.key.destroyed").unwrap();
    assert!(destroyed.exact() && destroyed.allows_writer("k18"));
    assert!(!destroyed.allows_writer("k18-secrets"));
    for (fields, fits) in [
        (r#"{"instance":"k18-1","from":1,"to":2}"#, true),
        (r#"{"instance":"k18-1","question":"x"}"#, false),
        (r#"{"instance":"a name with spaces"}"#, false),
        (r#"{"from":1,"from":2}"#, false),
        ("[]", false),
    ] {
        let checked = section.check_fields(fields.as_bytes());
        assert_eq!(checked.is_ok(), fits, "{fields}");
    }
}

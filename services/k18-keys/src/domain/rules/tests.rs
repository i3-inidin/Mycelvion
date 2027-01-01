use mycelvion_jose_pq::Algorithm;
use serde_json::{Value, json};

use super::{Operation, Rules, Stop};
use crate::api::RULES;
use crate::domain::keys::Kind;

/// Reads rules with one that starts from a valid one and has some fields changed.
fn changed(fields: Value) -> Result<Rules, String> {
    let mut rule = json!({
        "purpose": "k02.order", "algorithms": ["ML-DSA-65"], "ring": "person", "user_bound": true,
        "sign": ["k02"], "create": ["k02"], "max_per_second": 1
    });
    let Value::Object(fields) = fields else {
        panic!("not an object");
    };
    for (name, value) in fields {
        rule[name] = value;
    }
    let rules = json!({"contract": "k18.key-rules.v1", "version": "0.0.0", "rules": [rule]});
    let text = json!({ "content": rules }).to_string();
    Rules::parse(text.as_bytes()).map_err(|error| error.to_string())
}

#[test]
fn a_component_may_do_only_what_its_rule_names() {
    let rules = Rules::parse(RULES).unwrap();
    for (purpose, operation, caller, is_allowed) in [
        ("k19.action-token", Operation::Sign, "k19", true),
        ("k19.action-token", Operation::Sign, "k19-issuer", true),
        ("k19.action-token", Operation::Sign, "k02", false),
        ("k19.action-token", Operation::Sign, "k190", false),
        ("k19.action-token", Operation::Rotate, "k19", false),
        ("k02.order", Operation::Destroy, "k17", true),
        ("k02.order", Operation::Destroy, "k02", false),
        ("k12.user", Operation::Unwrap, "k12", true),
        ("k12.user", Operation::Unwrap, "k17", false),
        ("k01.edge-tls", Operation::Rotate, "k01-front", true),
        ("k18.journal", Operation::Sign, "k18", false),
        ("k18.data", Operation::Unwrap, "k18-features", true),
        ("k18.data", Operation::Unwrap, "k18-package", false),
        ("k18.secret", Operation::Wrap, "k18-secrets", true),
        ("k18.secret", Operation::Unwrap, "k18-secrets", true),
        ("k18.secret", Operation::Unwrap, "k18-features", false),
        ("k18.secret", Operation::Unwrap, "k10-adapter", false),
    ] {
        let rule = rules.of(purpose).unwrap();
        let found = rule.allows(operation, caller);
        assert_eq!(found, is_allowed, "{caller} {operation:?} {purpose}");
    }
    assert!(rules.of("k19.unknown").is_none());
}

#[test]
fn the_rules_say_which_keys_there_are() {
    let rules = Rules::parse(RULES).unwrap();
    let kinds = |purpose: &str| rules.of(purpose).unwrap().kinds();
    let (classical, post_quantum) = (Algorithm::EdDsa, Algorithm::MlDsa65);
    let pair = [Kind::Signing(classical), Kind::Signing(post_quantum)];
    assert_eq!(kinds("k13.checkpoint"), pair);
    assert_eq!(kinds("k02.access-token"), [Kind::Signing(post_quantum)]);
    assert_eq!(kinds("k09.data"), [Kind::Wrapping]);
    let created: Vec<_> = rules
        .iter()
        .filter(|rule| !rule.is_in_catalogue())
        .map(|rule| rule.purpose.as_str())
        .collect();
    let expected = [
        "k01.edge-tls",
        "k02.external-token",
        "k02.order",
        "k12.user",
        "k13.person",
        "k18.backup",
        "k18.pq-wrap",
    ];
    assert_eq!(created, expected);
}

#[test]
fn what_ends_a_halt_goes_on_during_it() {
    let rules = Rules::parse(RULES).unwrap();
    let continues = |purpose: &str, stop| rules.of(purpose).unwrap().continues(stop);
    assert!(continues("k14.release", Stop::Halt));
    assert!(continues("k01.data", Stop::Halt));
    assert!(!continues("k14.release", Stop::Evidence));
    assert!(continues("k13.checkpoint", Stop::Evidence));
    assert!(!continues("k19.action-token", Stop::Halt));
    assert!(!continues("k18.secret", Stop::Halt));
}

#[test]
fn a_rule_that_contradicts_itself_is_refused() {
    assert!(changed(json!({})).is_ok());
    for fields in [
        json!({"algorithms": ["ML-DSA-87"]}),
        json!({"algorithms": ["EdDSA", "ML-DSA-65"]}),
        json!({"wrap": ["k02"]}),
        json!({"algorithms": []}),
        json!({"user_bound": false, "sign_in_max_s": 300}),
        json!({"max_per_second": 0}),
        json!({"max_per_day": 5}),
        json!({"continues": ["always"]}),
        json!({"confirm": true}),
    ] {
        assert!(changed(fields.clone()).is_err(), "{fields}");
    }
}

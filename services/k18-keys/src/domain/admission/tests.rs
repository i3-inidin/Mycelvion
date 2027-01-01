//! Every check on its own, and their order.

use std::sync::{Arc, Mutex};
use std::time::Duration;

use mycelvion_callctx::Call;
use mycelvion_contract::{Catalogue, Problem};
use mycelvion_wire::{KeyRef, Timestamp};
use serde_json::json;

use super::{Admission, Halts, Target};
use crate::api::{ERRORS, RULES};
use crate::domain::Refusal;
use crate::domain::comparison::Mark;
use crate::domain::rings::Ring;
use crate::domain::rules::{Operation, Rules};

const PERSON: &str = "p-01h2xcejqtf2nbrexx3vqjhp41";
const OTHER: &str = "p-01h2xcejqtf2nbrexx3vqjhp42";

/// Halts as a test sets them.
#[derive(Default)]
struct Switch {
    is_halted: bool,
    keys: Mutex<Vec<String>>,
}

impl Halts for Switch {
    fn check(&self, _: &Call) -> Result<(), Problem> {
        let catalogue = Catalogue::load("k18", ERRORS).unwrap();
        if self.is_halted {
            Err(catalogue.problem("halted.halt"))
        } else {
            Ok(())
        }
    }

    fn halted_keys(&self) -> Vec<String> {
        self.keys.lock().unwrap().clone()
    }
}

/// Decides while K13 has the whole journal.
fn admission(halts: Switch) -> Admission {
    let admission = Admission::new(Rules::parse(RULES).unwrap(), Arc::new(halts));
    admission.backlog().note(None);
    let (until, running) = (Timestamp::now(), Timestamp::now());
    admission.comparison().note(Mark { until, running });
    admission
}

/// Returns the call of a component, for a person who signed in some seconds ago.
fn call(caller: &str, person: Option<(&str, i64)>) -> Call {
    let token = person.map(|(person, age)| {
        let now = Timestamp::now().time().unix_timestamp();
        let claims = json!({
            "iss": "https://k02.test", "aud": "k18", "cnf": {"jkt": "x"}, "sub": person,
            "area": "sales", "auth_time": now - age, "iat": now, "exp": now + 300,
            "jti": "0198c5a0-0000-7000-8000-000000000001"});
        Arc::new(serde_json::from_value(claims).unwrap())
    });
    Call {
        caller: Some(caller.to_owned()),
        token,
        ..Call::start("operations")
    }
}

/// Returns the code a call gets, or an empty text when it may go on.
fn code(admission: &Admission, call: &Call, operation: Operation, ring: &str) -> String {
    let (purpose, _) = ring.split_once('/').unwrap_or((ring, ""));
    let checked = admission.rule(call, operation, purpose).and_then(|rule| {
        let ring = rule.ring.map(|_| Ring::parse(ring).unwrap());
        admission.check(call, operation, &Target::new(rule, ring)?)
    });
    let code = checked.map_err(|refusal| refusal.code().to_owned());
    code.err().unwrap_or_default()
}

#[test]
fn a_user_bound_ring_needs_its_person() {
    let admission = admission(Switch::default());
    let ring = format!("k12.user/{PERSON}");
    for (person, operation, expected) in [
        (Some((PERSON, 9000)), Operation::Unwrap, ""),
        (Some((OTHER, 0)), Operation::Unwrap, "forbidden.rule"),
        (None, Operation::Unwrap, "forbidden.rule"),
        (None, Operation::Create, "forbidden.rule"),
        (None, Operation::Wrap, ""),
        (None, Operation::Destroy, ""),
    ] {
        let found = code(&admission, &call("k12", person), operation, &ring);
        assert_eq!(found, expected, "{person:?} {operation:?}");
    }
}

#[test]
fn an_order_needs_a_fresh_sign_in() {
    let admission = admission(Switch::default());
    let ring = format!("k02.order/{PERSON}");
    for (age, expected) in [(0, ""), (299, ""), (302, "forbidden.rule")] {
        let call = call("k02", Some((PERSON, age)));
        assert_eq!(code(&admission, &call, Operation::Sign, &ring), expected);
    }
}

#[test]
fn a_halt_stops_only_what_does_not_end_it() {
    let halted = admission(Switch {
        is_halted: true,
        ..Switch::default()
    });
    for (caller, purpose, expected) in [
        ("k19", "k19.action-token", "halted.halt"),
        ("k14", "k14.release", ""),
        ("k02", "k19.action-token", "forbidden.rule"),
    ] {
        let found = code(&halted, &call(caller, None), Operation::Sign, purpose);
        assert_eq!(found, expected, "{caller} {purpose}");
    }
}

#[test]
fn without_evidence_only_the_evidence_chain_goes_on() {
    let admission = admission(Switch::default());
    let long_ago = Timestamp::now().before(Duration::from_hours(1));
    admission.backlog().note(Some(long_ago));
    for (caller, purpose, expected) in [
        ("k19", "k19.action-token", "halted.evidence"),
        ("k02", "k02.access-token", "halted.evidence"),
        ("k13", "k13.checkpoint", ""),
    ] {
        let found = code(&admission, &call(caller, None), Operation::Sign, purpose);
        assert_eq!(found, expected, "{caller} {purpose}");
    }
}

#[test]
fn nothing_is_destroyed_while_something_is_wrong() {
    let halted = admission(Switch {
        is_halted: true,
        ..Switch::default()
    });
    let behind = admission(Switch::default());
    let long_ago = Timestamp::now().before(Duration::from_hours(1));
    behind.backlog().note(Some(long_ago));
    let (k13, ring) = (call("k13", None), format!("k13.person/{PERSON}/2026/short"));
    for (admission, expected) in [(&halted, "halted.halt"), (&behind, "halted.evidence")] {
        let found = code(admission, &k13, Operation::Destroy, &ring);
        assert_eq!(found, expected);
        let refused = admission.check_stops(&k13).unwrap_err();
        assert_eq!(refused.code(), expected);
    }
    assert_eq!(code(&halted, &k13, Operation::Wrap, &ring), "");
}

#[test]
fn a_component_has_a_rate() {
    let admission = admission(Switch::default());
    let sign = |caller| {
        let call = call(caller, None);
        code(&admission, &call, Operation::Sign, "k03.policy")
    };
    let codes: Vec<String> = (0..30).map(|_| sign("k03")).collect();
    assert_eq!(codes[0], "");
    assert_eq!(codes[29], "halted.rate");
    assert_eq!(sign("k03-admin"), "");
}

#[test]
fn a_halted_key_is_known_by_its_version() {
    let admission = admission(Switch {
        keys: Mutex::new(vec!["k14.release/classical@1".to_owned()]),
        ..Switch::default()
    });
    let is_halted = |version| admission.is_halted(&KeyRef::parse(version).unwrap());
    assert!(is_halted("k14.release/classical@1"));
    assert!(!is_halted("k14.release/classical@2"));
}

#[test]
fn a_name_of_a_key_fits_its_purpose() {
    let rules = Rules::parse(RULES).unwrap();
    let of_key = |version: &str| {
        let version = KeyRef::parse(version).unwrap();
        let rule = rules.of(version.purpose()).unwrap();
        Target::of_key(rule, &version).map(|_| ()).is_ok()
    };
    assert!(of_key("k02.data/main@7"));
    assert!(of_key(&format!("k12.user/{PERSON}@1")));
    assert!(of_key(&format!("k13.person/{PERSON}-2026-standard@1")));
    assert!(!of_key("k02.data/other@1"));
    assert!(!of_key("k12.user/main@1"));
    assert!(!of_key(&format!("k13.person/{PERSON}@1")));
}

#[test]
fn a_ring_belongs_to_a_purpose_with_rings() {
    let rules = Rules::parse(RULES).unwrap();
    let fits = |purpose: &str, ring: Option<&str>| {
        let ring = ring.map(|ring| Ring::parse(ring).unwrap());
        let target = Target::new(rules.of(purpose).unwrap(), ring);
        match target {
            Ok(_) => true,
            Err(refusal) => {
                assert!(matches!(refusal, Refusal::Invalid(_)));
                false
            }
        }
    };
    let ring = format!("k12.user/{PERSON}");
    assert!(fits("k12.user", Some(&ring)));
    assert!(fits("k12.data", None));
    assert!(!fits("k12.user", None));
    assert!(!fits("k12.data", Some(&ring)));
    assert!(!fits("k02.order", Some(&ring)));
}

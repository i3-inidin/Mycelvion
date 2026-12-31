//! Problems, the chain back to the origin of an error, and catalogues.

use std::error::Error as _;
use std::time::Duration;

use http::{HeaderMap, StatusCode};
use mycelvion_contract::{Alert, Catalogue, Class, Hop, Problem, Reaction, lacking, with_causes};
use mycelvion_wire::{EvidenceRef, Hash};

const REASONS: &str = include_str!("generated/errors.reasons.v1.json");

/// Makes a component's catalogue out of the shared reasons.
fn catalogue(component: &str) -> Catalogue {
    let own = format!("\"{component}.errors.v1\"");
    let text = REASONS.replacen("\"errors.reasons.v1\"", &own, 1);
    Catalogue::load(component, text.as_bytes()).unwrap()
}

fn hop(component: &str, operation: &str, code: &str) -> Hop {
    Hop {
        component: component.to_owned(),
        operation: operation.to_owned(),
        code: code.to_owned(),
    }
}

#[test]
fn a_problem_takes_its_parts_from_the_catalogue() {
    let problem = catalogue("k13")
        .problem("halted.evidence")
        .because("connection refused");
    assert_eq!(problem.code(), "k13.halted.evidence");
    assert_eq!(problem.status(), StatusCode::SERVICE_UNAVAILABLE);
    assert_eq!(problem.class(), Class::Halted);
    assert!(problem.is_retryable() && problem.has_reason("halted.evidence"));
    assert_eq!(
        with_causes(&problem),
        "k13.halted.evidence: connection refused"
    );
}

#[test]
fn the_catalogue_says_whom_an_error_calls() {
    let catalogue = catalogue("k13");
    for (code, alert, text) in [
        ("invalid.not_found", Alert::None, "none"),
        ("invalid.request", Alert::Warning, "warning"),
        ("forbidden.edge", Alert::Page, "page"),
    ] {
        let problem = catalogue.problem(code);
        assert_eq!((problem.alert(), alert.text()), (alert, text), "{code}");
    }
}

#[test]
fn an_unknown_code_never_leaves_the_component() {
    let problem = catalogue("k13").problem("halted.made_up");
    assert_eq!(problem.code(), "k13.internal.unexpected");
    assert!(with_causes(&problem).contains("halted.made_up"));
}

#[test]
fn the_chain_keeps_the_origin_over_several_hops() {
    let evidence = EvidenceRef {
        sequence: 7,
        hash: Hash::sha256(b"entry"),
    };
    let first = catalogue("k18")
        .problem("halted.evidence")
        .with_evidence(evidence.clone());
    let second = catalogue("k13")
        .problem("halted.evidence")
        .via("k18", "wrap", first);
    let third = catalogue("k05").problem("unavailable.provider");
    let third = third.via("k13", "writeEntry", second);

    assert_eq!(third.origin().code, "k18.halted.evidence");
    assert_eq!(third.origin().evidence, Some(evidence));
    let expected = [
        hop("k18", "wrap", "k18.halted.evidence"),
        hop("k13", "writeEntry", "k13.halted.evidence"),
    ];
    assert_eq!(third.hops(), expected);
    assert_eq!(third.received().unwrap().code(), "k13.halted.evidence");
    let log = "k05.unavailable.provider: k13.halted.evidence: k18.halted.evidence";
    assert_eq!(with_causes(&third), log);
}

#[test]
fn only_the_component_knows_whom_it_lacks() {
    let catalogue = catalogue("k05");
    let other = self::catalogue("k13").problem("halted.keys");
    let refused = catalogue
        .problem("halted.evidence")
        .via("k13", "writeEntry", other);
    let silent = catalogue.problem("halted.halt_state").with_provider("k14");
    let body = silent.answer().into_body();
    assert!(!String::from_utf8_lossy(&body).contains("k14"));
    let own = catalogue
        .problem("internal.unexpected")
        .because("disk full");
    let later = catalogue.problem("internal.unexpected").because(silent);
    for (problem, component, code) in [
        (&refused, "k13", "k05.halted.evidence"),
        (&later, "k14", "k05.halted.halt_state"),
    ] {
        let found = lacking(problem).unwrap();
        assert_eq!((found.provider(), found.code()), (Some(component), code));
    }
    assert!(lacking(&own).is_none());
}

#[test]
fn the_chain_is_bounded() {
    let catalogue = catalogue("k05");
    let mut current = catalogue.problem("unavailable.provider");
    for _ in 0..40 {
        let next = catalogue.problem("unavailable.provider");
        current = next.via("k05", "loop", current);
    }
    assert_eq!(current.hops().len(), 16);
}

#[test]
fn an_answer_is_read_as_it_was_sent_without_its_cause() {
    let sent = catalogue("k16")
        .problem("unavailable.overloaded")
        .with_retry_after(Duration::from_millis(1500))
        .with_detail("too many requests")
        .because("queue length 1000");
    let answer = sent.answer();
    let body = String::from_utf8(answer.body().to_vec()).unwrap();
    assert!(
        !body.contains("queue length"),
        "the exact cause left the component"
    );
    let received = Problem::read(answer.status(), answer.headers(), answer.body()).unwrap();
    assert_eq!(received.code(), sent.code());
    assert_eq!(received.detail(), Some("too many requests"));
    assert_eq!(received.retry_after(), Some(Duration::from_secs(2)));
    assert!(received.is_retryable() && received.source().is_none());
    // The other component does not say how serious it is, so somebody looks at it.
    assert_eq!(received.alert(), Alert::Page);
}

#[test]
fn an_answer_that_is_no_problem_is_refused() {
    let read = |content_type: &str, body: &str| {
        let headers =
            HeaderMap::from_iter([(http::header::CONTENT_TYPE, content_type.parse().unwrap())]);
        Problem::read(StatusCode::SERVICE_UNAVAILABLE, &headers, body.as_bytes())
    };
    let body = |code: &str, status: u16| {
        format!(
            r#"{{"type":"about:blank","title":"x","retryable":false,"code":"{code}","status":{status}}}"#
        )
    };
    let problem = "application/problem+json";
    let good = body("k13.halted.log", 503);
    assert!(read(problem, &good).is_ok());
    assert!(read("application/json", &good).is_err());
    assert!(read(problem, "oops").is_err());
    assert!(read(problem, &body("k13.halted.log", 200)).is_err());
    for code in [
        "panic",
        "k13.panic.log",
        "x13.halted.log",
        "k13.halted",
        "k13.halted.Log",
    ] {
        assert!(read(problem, &body(code, 503)).is_err(), "{code}");
    }
}

#[test]
fn a_catalogue_belongs_to_one_component() {
    let foreign = br#"{"contract":"k14.errors.v1","errors":[]}"#;
    assert!(Catalogue::load("k13", foreign).is_err());
    let empty = br#"{"contract":"k13.errors.v1","errors":[]}"#;
    assert!(
        Catalogue::load("k13", empty).is_err(),
        "it lacks the shared reasons"
    );

    let catalogue = catalogue("k13");
    let own = catalogue.problem("forbidden.edge");
    assert!(catalogue.entry_of(&own).unwrap().needs_evidence);
    assert!(self::catalogue("k18").entry_of(&own).is_none());
    for entry in catalogue.entries() {
        let waits = entry.wait.is_some_and(|wait| !wait.is_zero());
        assert_eq!(
            waits,
            entry.reaction == Reaction::WaitOnce,
            "{}",
            entry.code
        );
    }
}

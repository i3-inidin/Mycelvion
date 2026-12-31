//! What K15 learns about requests.

use std::sync::Arc;

use mycelvion_callctx::{Call, Token};
use mycelvion_wire::Id;
use serde_json::{Value, json};

use super::{PERSON, TAKES, assistant, contains, entries, passed_on, send, step};
use crate::telemetry::Step;

const AGENT: &str = "a-01hv5w7q3k8y2m4n6r9t0b1c2e";

/// Returns the call of an agent that acts for a person.
fn of_an_agent() -> Call {
    let claims = json!({
        "iss": "https://id.test", "aud": "k05", "cnf": {"jkt": "x"}, "jti": Id::generate(),
        "iat": 0, "exp": 0, "sub": PERSON, "act": {"sub": AGENT}, "area": "works",
    });
    let token: Token = serde_json::from_value(claims).unwrap();
    Call {
        token: Some(Arc::new(token)),
        ..Call::start("answer-question")
    }
}

#[tokio::test]
async fn steps_form_one_trace() {
    let telemetry = assistant();
    let call = Call::start("answer-question");
    let next = Call {
        trace: call.trace.next_step(),
        ..call.clone()
    };
    telemetry.called(&step("search", "k09", Some(&next)));
    let problem = passed_on();
    let mut answered = step("askQuestion", "k01", Some(&call));
    answered.problem = Some(&problem);
    telemetry.served(&answered);
    telemetry.served(&step("unknown", "", None));

    let messages = send(&telemetry, TAKES).await;
    let steps = entries(
        &messages["/v1/traces"],
        "/resourceSpans/0/scopeSpans/0/spans",
    );
    let [searched, asked]: [Value; 2] = steps.try_into().unwrap();
    for step in [&searched, &asked] {
        assert_eq!(step["traceId"], call.trace.id());
        contains(&step.to_string(), &[call.run.as_str()]);
    }
    assert_eq!(searched["name"], "search");
    assert_eq!(searched["kind"], 3);
    assert_eq!(searched["parentSpanId"], call.trace.step());
    assert_eq!(asked["spanId"], call.trace.step());
    assert_eq!(asked["kind"], 2);
    let code = "k05.unavailable.provider";
    assert_eq!(asked["status"], json!({"code": 2, "message": code}));
    contains(&asked.to_string(), &["k09.internal.unexpected"]);
    let expected = [
        r#""mycelvion.k05.requests.duration""#,
        r#""mycelvion.k05.calls.duration""#,
        r#"{"key":"code","value":{"stringValue":"ok"}}"#,
        r#"{"key":"operation","value":{"stringValue":"unknown"}}"#,
        r#"{"key":"alert","value":{"stringValue":"none"}}"#,
        r#"{"key":"alert","value":{"stringValue":"warning"}}"#,
        code,
    ];
    contains(&messages["/v1/metrics"], &expected);
}

#[tokio::test]
async fn what_an_agent_does_not_get_is_counted() {
    let telemetry = assistant();
    let (agent, person) = (of_an_agent(), Call::start("answer-question"));
    let problem = passed_on();
    let refused = Some(&problem);
    for (call, problem) in [(&agent, refused), (&agent, None), (&person, refused)] {
        telemetry.served(&Step {
            problem,
            ..step("askQuestion", "k01", Some(call))
        });
    }
    let messages = send(&telemetry, TAKES).await;
    let named = format!(r#"{{"key":"agent","value":{{"stringValue":"{AGENT}"}}}}"#);
    let refusals = r#""mycelvion.k05.refusals""#;
    contains(
        &messages["/v1/metrics"],
        &[refusals, &named, r#""asInt":"1""#],
    );
}

#[tokio::test]
async fn a_unit_counts_what_only_it_knows() {
    let telemetry = assistant();
    for _ in 0..2 {
        telemetry.refused(AGENT, "erp", "payment.create", "k05.forbidden.denied");
    }
    let messages = send(&telemetry, TAKES).await;
    let expected = [
        r#""mycelvion.k05.refusals""#,
        r#"{"key":"tool","value":{"stringValue":"erp"}}"#,
        r#"{"key":"action_type","value":{"stringValue":"payment.create"}}"#,
        r#""asInt":"2""#,
    ];
    contains(&messages["/v1/metrics"], &expected);
}

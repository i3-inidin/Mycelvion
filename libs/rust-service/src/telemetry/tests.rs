//! What leaves a unit and, above all, what does not.

use std::collections::BTreeMap;
use std::future::ready;
use std::sync::{Arc, Mutex};
use std::time::Duration;

use mycelvion_callctx::{Call, Pending};
use mycelvion_contract::{Catalogue, Problem};
use serde_json::{Value, json};
use tokio_util::sync::CancellationToken;
use tracing::Level;

use super::report::{Destination, Undelivered};
use super::{Begin, Name, Source, Step, Telemetry};

const PERSON: &str = "p-01hv5w7q3k8y2m4n6r9t0b1c2d";

/// What was sent, by the path of the messages.
type Messages = BTreeMap<&'static str, String>;

/// How the collector answers.
type Outcome = fn() -> Result<(), Undelivered>;

const TAKES: Outcome = || Ok(());
const IS_AWAY: Outcome = || Err(Undelivered::Away("connection refused".to_owned()));
const REFUSES: Outcome = || Err(Undelivered::Refused("status 400".to_owned()));

/// Keeps every message and answers all of them in the same way.
struct Kept {
    messages: Mutex<Messages>,
    outcome: Outcome,
}

impl Destination for Arc<Kept> {
    fn send(&self, path: &'static str, message: Vec<u8>) -> Pending<'_, Result<(), Undelivered>> {
        let message = String::from_utf8(message).unwrap();
        let mut messages = self.messages.lock().unwrap();
        messages.entry(path).or_default().push_str(&message);
        Box::pin(ready((self.outcome)()))
    }
}

/// Returns what a unit of K05 reports with.
fn assistant() -> Telemetry {
    let source = Source {
        installation: "test",
        workload: "k05-assistant",
        version: "1.2.3",
    };
    Telemetry::new(&source).unwrap()
}

/// Lets a unit send everything it holds, and answers each message in the same way.
async fn send(telemetry: &Telemetry, outcome: Outcome) -> Messages {
    let kept = Arc::new(Kept {
        messages: Mutex::default(),
        outcome,
    });
    let end = CancellationToken::new();
    end.cancel();
    let sending = telemetry.clone();
    let pause = Duration::from_hours(1);
    sending.run(Arc::clone(&kept), pause, end).await;
    kept.messages.lock().unwrap().clone()
}

fn contains(message: &str, parts: &[&str]) {
    for part in parts {
        assert!(message.contains(part), "{part} is missing in {message}");
    }
}

/// Returns the entries of a message, e.g. its steps.
fn entries(message: &str, path: &str) -> Vec<Value> {
    let message: Value = serde_json::from_str(message).unwrap();
    message.pointer(path).unwrap().as_array().unwrap().clone()
}

/// Returns an error of k05 that began in k09.
fn passed_on() -> Problem {
    let catalogue = |component: &str| {
        let shared = include_str!("../generated/errors.reasons.v1.json");
        let own = shared.replacen("errors.reasons.v1", &format!("{component}.errors.v1"), 1);
        Catalogue::load(component, own.as_bytes()).unwrap()
    };
    let received = catalogue("k09").unexpected("an index is broken");
    let problem = catalogue("k05").problem("unavailable.provider");
    problem.via("k09", "search", received)
}

fn step<'a>(operation: &'a str, peer: &'a str, call: Option<&'a Call>) -> Step<'a> {
    Step {
        operation,
        peer,
        call,
        begin: Begin::now(),
        duration: Duration::from_secs(1),
        problem: None,
    }
}

#[tokio::test]
async fn measurements_carry_their_name_and_values() {
    let telemetry = assistant();
    let waiting = telemetry.gauge("waiting", "{message}", &[Name::Kind]);
    waiting.set(3.0, &["event"]);
    waiting.set(7.0, &["event"]);
    let answers = telemetry.counter("answers", "{answer}", &[Name::Kind]);
    answers.add(2, &["complete"]);
    answers.add(1, &["complete"]);
    let thinking = telemetry.timer("thinking", &[Name::Operation]);
    thinking.record(Duration::from_millis(200), &["askQuestion"]);
    let later = telemetry.gauge("tasks", "{task}", &[]);
    telemetry.before(move || later.set(12.0, &[]));
    let messages = send(&telemetry, TAKES).await;
    let expected = [
        r#"{"key":"service.name","value":{"stringValue":"k05-assistant"}}"#,
        r#""mycelvion.k05.waiting""#,
        r#""asDouble":7.0"#,
        r#"{"key":"kind","value":{"stringValue":"event"}}"#,
        r#""mycelvion.k05.answers""#,
        r#""asInt":"3""#,
        r#""mycelvion.k05.thinking""#,
        r#""count":"1""#,
        r#""sum":0.2"#,
        r#""bucketCounts":["0","0","0","0","0","1","0""#,
        r#""mycelvion.k05.tasks""#,
    ];
    contains(&messages["/v1/metrics"], &expected);
}

#[tokio::test]
async fn texts_and_people_are_no_values() {
    let telemetry = assistant();
    let questions = telemetry.gauge("questions", "{question}", &[Name::Kind]);
    let long = "a".repeat(200);
    for value in [
        "What does the contract say?",
        PERSON,
        "jo@example.org",
        &long,
    ] {
        questions.set(1.0, &[value]);
    }
    questions.set(1.0, &["too", "many"]);
    let others = telemetry.gauge("questions", "{question}", &[Name::Code]);
    others.set(1.0, &["ok"]);
    let call = Call::start("answer-question");
    telemetry.served(&step("What does it say?", "k01", Some(&call)));
    let messages = send(&telemetry, TAKES).await;
    let message = messages.values().map(String::as_str).collect::<String>();
    let lost = r#"{"key":"kind","value":{"stringValue":"measurement"}}"#;
    let expected = [r#""mycelvion.k05.telemetry.lost""#, lost, r#""asInt":"7""#];
    contains(&message, &expected);
    for never in ["say?", PERSON, "example.org", "aaaa", "k05.questions"] {
        assert!(!message.contains(never), "{never} left the unit");
    }
    assert!(!messages.contains_key("/v1/traces"));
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
        code,
    ];
    contains(&messages["/v1/metrics"], &expected);
}

#[tokio::test]
async fn a_line_belongs_to_its_trace() {
    let telemetry = assistant();
    let trace = "5b8efff798038103d269b633813fc60c";
    let fields = json!({"trace": trace, "status": 503, "ready": true, "count": 0.5, "code": "ok"});
    telemetry.line(Level::WARN, "request answered", fields.as_object().unwrap());
    let messages = send(&telemetry, TAKES).await;
    let lines = entries(
        &messages["/v1/logs"],
        "/resourceLogs/0/scopeLogs/0/logRecords",
    );
    let [line]: [Value; 1] = lines.try_into().unwrap();
    assert_eq!(line["traceId"], trace);
    assert_eq!(line["severityNumber"], 13);
    assert_eq!(line["severityText"], "WARN");
    assert_eq!(line["body"]["stringValue"], "request answered");
    let attributes = line["attributes"].as_array().unwrap();
    for expected in [
        json!({"key": "status", "value": {"intValue": "503"}}),
        json!({"key": "ready", "value": {"boolValue": true}}),
        json!({"key": "count", "value": {"stringValue": "0.5"}}),
        json!({"key": "code", "value": {"stringValue": "ok"}}),
    ] {
        assert!(
            attributes.contains(&expected),
            "{expected} is not in {line}"
        );
    }
    assert_eq!(attributes.len(), 4);
}

#[tokio::test]
async fn a_unit_without_a_collector_keeps_nothing() {
    let telemetry = Telemetry::default();
    telemetry.gauge("waiting", "{message}", &[]).set(1.0, &[]);
    telemetry.served(&step("askQuestion", "k01", Some(&Call::start("ask"))));
    telemetry.before(|| panic!("a report was prepared"));
    assert_eq!(send(&telemetry, TAKES).await, Messages::new());
    assert!(
        telemetry
            .failure()
            .unwrap()
            .contains("K15_COLLECTOR_ADDRESS")
    );
}

#[tokio::test]
async fn what_did_not_arrive_is_sent_again() {
    let telemetry = assistant();
    let fields = serde_json::Map::new();
    telemetry.line(Level::INFO, "ready", &fields);
    send(&telemetry, IS_AWAY).await;
    let failure = telemetry.failure().unwrap();
    contains(
        &failure,
        &["the collector does not answer: connection refused"],
    );
    contains(&send(&telemetry, REFUSES).await["/v1/logs"], &["ready"]);
    let messages = send(&telemetry, TAKES).await;
    assert!(
        !messages.contains_key("/v1/logs"),
        "a refused line is sent again"
    );
    contains(
        &messages["/v1/metrics"],
        &["telemetry.lost", r#""asInt":"1""#],
    );
    assert_eq!(telemetry.failure(), None);
}

#[tokio::test]
async fn a_full_queue_loses_and_counts() {
    let telemetry = assistant();
    let call = Call::start("answer-question");
    for _ in 0..5010 {
        telemetry.served(&step("askQuestion", "k01", Some(&call)));
    }
    let messages = send(&telemetry, TAKES).await;
    assert_eq!(messages["/v1/traces"].matches("spanId").count(), 5000);
    let expected = [r#""asInt":"10""#, r#""count":"5010""#];
    contains(&messages["/v1/metrics"], &expected);
}

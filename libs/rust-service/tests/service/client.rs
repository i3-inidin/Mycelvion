//! Calls between two components: the context goes along, errors keep their origin, broken answers
//! are not used, and a repeat happens only where it is safe.

use std::future::{Ready, pending, ready};
use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use http::header::{CONTENT_TYPE, LOCATION};
use http::{HeaderValue, Response, StatusCode};
use mycelvion_callctx::Call;
use mycelvion_contract::Problem;
use mycelvion_service::local_installation::{Installation, Script};
use mycelvion_service::{
    Answer, Client, Input, Outcome, Parts, Provided, Provider, Request, Server,
};
use mycelvion_wire::Timestamp;
use serde_json::{Value, json};
use tokio::net::TcpListener;

use crate::installation::{CONTRACT, catalogue};
use crate::requests::parts;

/// Answers a request of a test.
type Reply = Box<dyn Fn(Request) -> Outcome + Send + Sync>;

/// A provider that does what the test says.
struct Obedient(Reply);

impl Obedient {
    fn answer(self: Arc<Self>, request: Request) -> Ready<Outcome> {
        ready(self.0(request))
    }

    /// Never answers.
    async fn wait(self: Arc<Self>, _: Request) -> Outcome {
        pending().await
    }
}

/// Starts k09 with a reply for its operations.
async fn provider(
    installation: &Installation,
    reply: impl Fn(Request) -> Outcome + Send + Sync + 'static,
) -> Provider {
    let obedient = Arc::new(Obedient(Box::new(reply)));
    let provided = Provided::new(CONTRACT).unwrap();
    let provided = provided
        .handle("readNote", &obedient, Obedient::answer)
        .handle("writeNote", &obedient, Obedient::answer)
        .handle("countChanges", &obedient, Obedient::wait);
    let server = Server::new(Parts {
        provided: vec![provided],
        ..parts(&Arc::default())
    });
    let address = installation.serve("k09", server.unwrap()).await.unwrap();
    Provider::new("k09", &address, CONTRACT).unwrap()
}

fn code(outcome: &Result<Value, Problem>) -> &str {
    outcome.as_ref().map_or_else(Problem::code, |_| "")
}

async fn read(client: &Client) -> Result<Value, Problem> {
    let input = Input::new().path("note", "1");
    client
        .call(&Call::start("operations"), "readNote", input)
        .await
}

#[tokio::test]
async fn a_call_passes_its_context_on() {
    let installation = Installation::new().unwrap();
    let seen = Arc::new(Mutex::new(None));
    let kept = Arc::clone(&seen);
    let provider = provider(&installation, move |request| {
        let note: Value = request.read().unwrap();
        let note = json!({"text": format!("{} back", note["text"].as_str().unwrap())});
        *kept.lock().unwrap() = Some(request.call);
        Ok(Answer::json(StatusCode::CREATED, &note))
    });
    let client = installation.client("k05", provider.await).await.unwrap();
    let end = Timestamp::now().after(Duration::from_secs(5));
    let call = Call {
        deadline: Some(end),
        ..Call::start("answer-question")
    };
    let input = Input::new().json(&json!({"text": "there and"}));
    let note: Value = client.call(&call, "writeNote", input).await.unwrap();
    assert_eq!(note["text"], "there and back");
    let passed = seen.lock().unwrap().take().unwrap();
    assert_eq!(passed.caller.as_deref(), Some("k05"));
    assert_eq!(passed.purpose, call.purpose);
    assert_eq!(passed.run, call.run);
    assert_eq!(passed.trace.id(), call.trace.id());
    assert!(passed.deadline.is_some_and(|passed| passed <= end));
}

#[tokio::test]
async fn provider_errors_keep_their_origin() {
    let cases = [
        ("forbidden.denied", None, "k05.forbidden.denied"),
        ("unavailable.not_built", None, "k05.unavailable.not_built"),
        ("unavailable.deadline", None, "k05.unavailable.deadline"),
        ("halted.halt", None, "k05.halted.provider"),
        (
            "halted.evidence",
            Some("halted.evidence"),
            "k05.halted.evidence",
        ),
        ("internal.unexpected", None, "k05.unavailable.provider"),
        (
            "internal.unexpected",
            Some("halted.evidence"),
            "k05.halted.evidence",
        ),
        ("invalid.request", None, "k05.internal.unexpected"),
    ];
    let installation = Installation::new().unwrap();
    for (theirs, failure, own) in cases {
        let provider = provider(
            &installation,
            move |_| Err(catalogue("k09").problem(theirs)),
        );
        let provider = match failure {
            Some(failure) => provider.await.failing_as(failure),
            None => provider.await,
        };
        let client = installation.client("k05", provider).await.unwrap();
        let problem = read(&client).await.unwrap_err();
        assert_eq!(problem.code(), own, "{theirs} {failure:?}");
        let theirs = format!("k09.{theirs}");
        assert_eq!(problem.origin().code, theirs);
        assert_eq!(problem.provider(), Some("k09"));
        assert_eq!(problem.hops().len(), 1);
        assert_eq!(problem.received().map(Problem::code), Some(theirs.as_str()));
    }
}

/// Returns an answer that no contract promised.
fn played(status: StatusCode, media_type: &'static str, text: &'static str) -> Response<Script> {
    let mut response = Response::new(Script::of(text));
    *response.status_mut() = status;
    let headers = response.headers_mut();
    headers.insert(CONTENT_TYPE, HeaderValue::from_static(media_type));
    headers.insert(LOCATION, HeaderValue::from_static("/v1/elsewhere"));
    response
}

#[tokio::test]
async fn broken_answers_are_not_used() {
    let installation = Installation::new().unwrap();
    for (status, media_type, text) in [
        (StatusCode::OK, "application/json", r#"{"title":"x"}"#),
        (StatusCode::OK, "application/json", r#"{"text":"x""#),
        (StatusCode::OK, "text/html", "<html></html>"),
        (StatusCode::FOUND, "application/json", r#"{"text":"x"}"#),
        (StatusCode::BAD_GATEWAY, "text/plain", "bad gateway"),
    ] {
        let address = installation.play("k09", move |_| played(status, media_type, text));
        let provider = Provider::new("k09", &address.await.unwrap(), CONTRACT).unwrap();
        let client = installation.client("k05", provider).await.unwrap();
        let problem = read(&client).await.unwrap_err();
        let expected = ("k05.internal.bad_response", Some("k09"));
        let found = (problem.code(), problem.provider());
        assert_eq!(found, expected, "{status} {text}");
    }
}

#[tokio::test]
async fn one_repeat_only_where_it_is_safe() {
    let note = || Input::new().json(&json!({"text": "a"}));
    let busy = "k05.unavailable.provider";
    let installation = Installation::new().unwrap();
    for (operation, input, busy_calls, all_calls, expected) in [
        ("readNote", Input::new().path("note", "1"), 1, 2, ""),
        ("readNote", Input::new().path("note", "1"), 9, 2, busy),
        ("writeNote", note(), 1, 1, busy),
        ("writeNote", note().named("note-1"), 1, 2, ""),
    ] {
        let calls = Arc::new(AtomicUsize::new(0));
        let reached = Arc::clone(&calls);
        let provider = provider(&installation, move |request| {
            let is_busy = reached.fetch_add(1, Ordering::Relaxed) < busy_calls;
            let busy = || catalogue("k09").problem("unavailable.overloaded");
            let status = match request.operation.as_str() {
                "readNote" => StatusCode::OK,
                _ => StatusCode::CREATED,
            };
            let done = Answer::json(status, &json!({"text": "done"}));
            (!is_busy).then_some(done).ok_or_else(busy)
        });
        let client = installation.client("k05", provider.await).await.unwrap();
        let outcome = client
            .call(&Call::start("operations"), operation, input)
            .await;
        assert_eq!(code(&outcome), expected, "{operation} {busy_calls}");
        assert_eq!(
            calls.load(Ordering::Relaxed),
            all_calls,
            "{operation} {busy_calls}"
        );
    }
}

#[tokio::test]
async fn time_that_ran_out_is_named() {
    let installation = Installation::new().unwrap();
    let provider = provider(&installation, |_| {
        Err(catalogue("k09").problem("halted.halt"))
    });
    let client = installation.client("k07", provider.await).await.unwrap();
    let call = Call {
        deadline: Some(Timestamp::now().after(Duration::from_millis(300))),
        ..Call::start("operations")
    };
    let late = client.call(&call, "countChanges", Input::new()).await;
    assert_eq!(code(&late), "k07.unavailable.deadline");
}

#[tokio::test]
async fn calls_that_cannot_be_made_are_errors() {
    let installation = Installation::new().unwrap();
    let nobody = Provider::new("k09", "https://127.0.0.1:1", CONTRACT).unwrap();
    let client = installation.client("k05", nobody).await.unwrap();
    let call = Call::start("operations");
    for (operation, expected, missing) in [
        ("readNote", "k05.unavailable.provider", Some("k09")),
        ("readNotes", "k05.internal.unexpected", None),
        ("deleteNote", "k05.internal.unexpected", None),
    ] {
        let input = Input::new().path("note", "1");
        let outcome = client.call::<Value>(&call, operation, input).await;
        let problem = outcome.unwrap_err();
        let found = (problem.code(), problem.provider());
        assert_eq!(found, (expected, missing), "{operation}");
    }
    // It takes connections, but never says anything.
    let mute = TcpListener::bind("127.0.0.1:0").await.unwrap();
    let address = format!("https://{}", mute.local_addr().unwrap());
    let mute = Provider::new("k09", &address, CONTRACT).unwrap();
    let client = installation.client("k05", mute.within(Duration::from_millis(300)));
    let outcome = read(&client.await.unwrap()).await;
    assert_eq!(code(&outcome), "k05.unavailable.provider");
}

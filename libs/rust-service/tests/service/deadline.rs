//! Calls that take too long: provider and caller have the same end, and still the caller learns
//! what has happened.

use std::future::{pending, ready};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use http::header::AUTHORIZATION;
use http::{HeaderValue, Method, StatusCode};
use mycelvion_callctx::local_issuer::LocalIssuer;
use mycelvion_callctx::{Call, DEADLINE, Pending, TokenKeys, Verifier};
use mycelvion_contract::{Cause, Problem};
use mycelvion_jose_pq::KeySet;
use mycelvion_service::local_installation::Installation;
use mycelvion_service::{Answer, Input, Outcome, Parts, Provided, Provider, Request, Server};
use mycelvion_wire::Timestamp;
use serde_json::{Value, json};
use tokio::time::timeout;

use crate::installation::{CONTRACT, ISSUER};
use crate::requests::{code, get, parts, request, server};

/// The end of the last call that a component has got.
type Seen = Mutex<Option<Timestamp>>;

/// Returns the parts of a component that reads notes in its own way.
fn reading<W>(seen: &Arc<Seen>, read: fn(Arc<Seen>, Request) -> W) -> Parts
where
    W: Future<Output = Outcome> + Send + 'static,
{
    let provided = Provided::new(CONTRACT).unwrap();
    let provided = provided.handle("readNote", seen, read);
    Parts {
        provided: vec![provided.handle("readOpen", seen, read)],
        ..parts(&Arc::default())
    }
}

async fn never(_: Arc<Seen>, _: Request) -> Outcome {
    pending().await
}

#[tokio::test]
async fn a_slow_provider_still_answers_in_time() {
    const PATIENCE: Duration = Duration::from_secs(2);
    let installation = Installation::new().unwrap();
    let cases = [
        ("unavailable.provider", None, "k05.unavailable.provider"),
        ("halted.evidence", None, "k05.halted.evidence"),
        (
            "halted.evidence",
            Some(PATIENCE * 3 / 4),
            "k05.unavailable.deadline",
        ),
    ];
    for (failure, run, expected) in cases {
        let slow = Server::new(reading(&Arc::default(), never)).unwrap();
        let address = installation.serve("k09", slow).await.unwrap();
        let provider = Provider::new("k09", &address, CONTRACT).unwrap();
        let provider = provider.failing_as(failure).within(PATIENCE);
        let client = installation.client("k05", provider).await.unwrap();
        let call = Call {
            deadline: run.map(|left| Timestamp::now().after(left)),
            ..Call::start("operations")
        };
        let input = Input::new().path("note", "1");
        let ended = client.call::<Value>(&call, "readNote", input).await;
        let problem = ended.unwrap_err();
        assert_eq!(problem.code(), expected, "{failure}");
        let received = problem.received().map(Problem::code);
        assert_eq!(received, Some("k09.unavailable.deadline"), "{failure}");
    }
}

#[tokio::test]
async fn work_ends_while_its_caller_waits() {
    let seen = Arc::new(Seen::default());
    let server = server(reading(&seen, |seen, request| {
        *seen.lock().unwrap() = request.call.deadline;
        ready(Ok(Answer::json(StatusCode::OK, &json!({"text": "seen"}))))
    }));
    for path in ["/v1/notes/1", "/v1/open"] {
        for (left, most) in [(60_000, 200), (2_000, 200), (1_000, 100)] {
            let end = Timestamp::now().after(Duration::from_millis(left));
            let mut message = get(path);
            let text = end.to_string().parse().unwrap();
            message.headers_mut().insert(DEADLINE, text);
            assert_eq!(code(&server, "k05", message).await, "", "{path} {left}");
            let work = seen.lock().unwrap().take().unwrap();
            let (early, most) = (end.since(work), Duration::from_millis(most));
            let is_right = early >= most / 2 && early <= most + Duration::from_millis(1);
            assert!(is_right, "{path} {left}: {early:?}");
        }
    }
}

/// Keys that never come.
struct Silent;

impl TokenKeys for Silent {
    fn token_keys(&self) -> Pending<'_, Result<KeySet, Cause>> {
        Box::pin(pending())
    }
}

#[tokio::test]
async fn the_check_of_a_token_ends_in_time() {
    let cutoffs = Arc::new(LocalIssuer::new().unwrap());
    let verifier = Verifier::new(ISSUER, "k09", Arc::new(Silent), cutoffs);
    let server = server(Parts {
        verifier: Some(verifier.unwrap()),
        ..parts(&Arc::default())
    });
    let mut message = request(&Method::DELETE, "/v1/notes/1", "");
    let end = Timestamp::now().after(Duration::from_secs(1)).to_string();
    let headers = message.headers_mut();
    headers.insert(DEADLINE, end.parse().unwrap());
    headers.insert(AUTHORIZATION, HeaderValue::from_static("Bearer a.b.c"));
    let refused = timeout(Duration::from_secs(10), code(&server, "k05", message));
    assert_eq!(refused.await.unwrap(), "k09.unavailable.deadline");
}

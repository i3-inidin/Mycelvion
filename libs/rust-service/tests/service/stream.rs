//! Streams between two components: only events of the contract arrive, and a stream that breaks or
//! falls silent is an error.

use std::sync::Arc;
use std::sync::atomic::{AtomicBool, Ordering};
use std::time::{Duration, Instant};

use http::header::CONTENT_TYPE;
use http::{HeaderValue, Response};
use mycelvion_callctx::{Call, DEADLINE};
use mycelvion_contract::Problem;
use mycelvion_service::local_installation::{Installation, Script};
use mycelvion_service::{Client, Event, Input, Provider, Server};
use mycelvion_wire::Timestamp;

use crate::installation::CONTRACT;
use crate::requests::parts;

const NOTE: &str = "event: note\ndata: {\"text\":\"first\"}\n\n";

fn stream(script: Script, media_type: &'static str) -> Response<Script> {
    let mut response = Response::new(script);
    let media_type = HeaderValue::from_static(media_type);
    response.headers_mut().insert(CONTENT_TYPE, media_type);
    response
}

/// Returns a client of k05 for a k09 that sends the same stream to everybody.
async fn played(
    installation: &Installation,
    script: impl Fn() -> Script + Send + Sync + 'static,
) -> Client {
    let address = installation.play("k09", move |_| stream(script(), "text/event-stream"));
    let provider = Provider::new("k09", &address.await.unwrap(), CONTRACT).unwrap();
    installation.client("k05", provider).await.unwrap()
}

/// Watches until the stream ends and returns its events and the problem.
async fn watch(client: &Client, call: &Call, silence: Duration) -> (Vec<Event>, Problem) {
    let mut events = match client
        .watch(call, "watchNotes", Input::new(), silence)
        .await
    {
        Ok(events) => events,
        Err(problem) => return (Vec::new(), problem),
    };
    let mut seen = Vec::new();
    loop {
        match events.next().await {
            Ok(event) => seen.push(event),
            Err(problem) => return (seen, problem),
        }
    }
}

fn note(data: &str) -> Event {
    Event {
        name: "note".to_owned(),
        data: data.as_bytes().to_vec(),
    }
}

#[tokio::test]
async fn a_stream_hands_on_the_events_of_the_contract() {
    let installation = Installation::new().unwrap();
    let client = played(&installation, || {
        Script::of(concat!(
            ": hello\n\nevent: note\ndata: {\"text\":\"first\"}\n\n",
            "event: later\ndata: unknown\n\n",
            "event: note\ndata: {\ndata: \"text\":\"second\"}\n\n"
        ))
    });
    let call = Call::start("operations");
    let (seen, problem) = watch(&client.await, &call, Duration::from_mins(1)).await;
    let expected = [note(r#"{"text":"first"}"#), note("{\n\"text\":\"second\"}")];
    assert_eq!(seen, expected);
    assert_eq!(problem.code(), "k05.unavailable.provider");
}

#[tokio::test]
async fn broken_streams_end() {
    let installation = Installation::new().unwrap();
    let call = Call::start("operations");
    for (text, seen, expected) in [
        ("event: note\ndata: {}\n\n", 0, "k05.internal.bad_response"),
        ("event: note\n", 0, "k05.unavailable.provider"),
        (NOTE, 1, "k05.unavailable.provider"),
    ] {
        let started = Instant::now();
        let client = played(&installation, move || Script::silent_after(text)).await;
        let (events, problem) = watch(&client, &call, Duration::from_millis(300)).await;
        assert_eq!(problem.code(), expected, "{text}");
        assert_eq!(events.len(), seen, "{text}");
        assert!(started.elapsed() < Duration::from_secs(5), "{text}");
    }
    let page = || stream(Script::of("<html></html>"), "text/html");
    let address = installation.play("k09", move |_| page()).await.unwrap();
    let provider = Provider::new("k09", &address, CONTRACT).unwrap();
    let client = installation.client("k05", provider).await.unwrap();
    let (_, problem) = watch(&client, &call, Duration::from_secs(1)).await;
    assert_eq!(problem.code(), "k05.internal.bad_response");
}

#[tokio::test]
async fn a_stream_has_the_deadline_of_its_call_only() {
    let installation = Installation::new().unwrap();
    let has_deadline = Arc::new(AtomicBool::new(false));
    let kept = Arc::clone(&has_deadline);
    let address = installation.play("k09", move |request| {
        let given = request.headers().contains_key(DEADLINE);
        kept.store(given, Ordering::Relaxed);
        stream(Script::silent_after(NOTE), "text/event-stream")
    });
    let provider = Provider::new("k09", &address.await.unwrap(), CONTRACT).unwrap();
    let client = installation.client("k05", provider).await.unwrap();
    let call = Call::start("operations");
    let (seen, _) = watch(&client, &call, Duration::from_millis(300)).await;
    assert_eq!(seen.len(), 1);
    assert!(
        !has_deadline.load(Ordering::Relaxed),
        "the stream has an end"
    );
    let limited = Call {
        deadline: Some(Timestamp::now().after(Duration::from_millis(500))),
        ..call
    };
    let (seen, problem) = watch(&client, &limited, Duration::from_mins(1)).await;
    assert_eq!(seen.len(), 1);
    assert!(
        has_deadline.load(Ordering::Relaxed),
        "the provider does not know the end"
    );
    assert_eq!(problem.code(), "k05.unavailable.deadline");
}

#[tokio::test]
async fn a_refused_stream_is_an_error() {
    let installation = Installation::new().unwrap();
    let server = Server::new(parts(&Arc::default())).unwrap();
    let address = installation.serve("k09", server).await.unwrap();
    let provider = Provider::new("k09", &address, CONTRACT).unwrap();
    let client = installation.client("k05", provider).await.unwrap();
    let call = Call::start("operations");
    let (_, problem) = watch(&client, &call, Duration::from_secs(1)).await;
    assert_eq!(problem.code(), "k05.unavailable.not_built");
}

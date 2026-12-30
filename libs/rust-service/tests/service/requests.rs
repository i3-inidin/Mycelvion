//! Requests to a server inside the test, without a connection.

use std::future::{Ready, ready};
use std::sync::Arc;
use std::sync::atomic::{AtomicUsize, Ordering};

use bytes::Bytes;
use http::header::CONTENT_TYPE;
use http::{HeaderValue, Method, Request as Message, StatusCode};
use http_body_util::{BodyExt, Full};
use mycelvion_callctx::Call;
use mycelvion_callctx::local_issuer::LocalIssuer;
use mycelvion_contract::Problem;
use mycelvion_service::{Answer, Outcome, Parts, Provided, Request, Server};
use serde_json::json;

use crate::installation::{CONTRACT, catalogue, verifier};

/// Answers every operation with a fixed note and counts the requests that came through.
#[derive(Default)]
pub struct Notes {
    reached: AtomicUsize,
}

impl Notes {
    pub fn hello(self: Arc<Self>, _: Request) -> Ready<Outcome> {
        self.reached.fetch_add(1, Ordering::Relaxed);
        ready(Ok(Answer::json(StatusCode::OK, &json!({"text": "hello"}))))
    }

    pub fn reached(&self) -> usize {
        self.reached.load(Ordering::Relaxed)
    }
}

/// Returns the parts of a server whose operations answer with a note, except those not built.
pub fn parts(notes: &Arc<Notes>) -> Parts {
    let provided = Provided::new(CONTRACT).unwrap();
    let provided = ["readOpen", "readNote", "writeNote", "deleteNote"]
        .into_iter()
        .fold(provided, |provided, id| {
            provided.handle(id, notes, Notes::hello)
        });
    Parts {
        catalogue: catalogue("k09"),
        provided: vec![provided],
        verifier: Some(verifier(&Arc::new(LocalIssuer::new().unwrap()))),
        gate: None,
        recorder: None,
    }
}

pub fn server(parts: Parts) -> Arc<Server> {
    Arc::new(Server::new(parts).unwrap())
}

/// Returns a request with a complete context.
pub fn request(method: &Method, path: &str, body: &str) -> Message<Full<Bytes>> {
    let mut message = Message::new(Full::from(body.to_owned()));
    *message.method_mut() = method.clone();
    *message.uri_mut() = path.parse().unwrap();
    let headers = message.headers_mut();
    Call::start("operations").write(headers).unwrap();
    if !body.is_empty() {
        headers.insert(CONTENT_TYPE, HeaderValue::from_static("application/json"));
    }
    message
}

pub fn get(path: &str) -> Message<Full<Bytes>> {
    request(&Method::GET, path, "")
}

/// Sends a request as a component and returns the problem, or `None` when it succeeded.
pub async fn send(
    server: &Arc<Server>,
    caller: &str,
    message: Message<Full<Bytes>>,
) -> Option<Problem> {
    let (head, body) = server.answer(Some(caller), message).await.into_parts();
    if head.status.is_success() {
        return None;
    }
    let body = body.collect().await.unwrap().to_bytes();
    Some(Problem::read(head.status, &head.headers, &body).unwrap())
}

/// Sends a request as a component and returns the code of the problem, or an empty text.
pub async fn code(server: &Arc<Server>, caller: &str, message: Message<Full<Bytes>>) -> String {
    let problem = send(server, caller, message).await;
    problem.map_or_else(String::new, |problem| problem.code().to_owned())
}

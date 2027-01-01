//! Every check a request passes before its handler runs, and the record of a refusal.

use std::future::{Ready, ready};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use bytes::Bytes;
use http::header::{AUTHORIZATION, HOST};
use http::{HeaderMap, HeaderValue, Method, Request as Message, StatusCode};
use http_body_util::{BodyExt, Full};
use mycelvion_callctx::local_issuer::{LocalIssuer, LocalKey, claims};
use mycelvion_callctx::{Call, DEADLINE, PURPOSE, Pending, RUN, TRACE, TokenKeys, Verifier};
use mycelvion_contract::{Catalogue, Cause, Problem};
use mycelvion_jose_pq::KeySet;
use mycelvion_service::{
    Answer, Gate, Outcome, Parts, Provided, Recorder, RefusedCall, Request, Server,
};
use mycelvion_wire::{EvidenceRef, Hash, Timestamp};
use serde_json::json;

use crate::installation::{CONTRACT, ISSUER, catalogue, verifier};
use crate::requests::{Notes, code, get, parts, request, send, server};

const PERSON: &str = "p-01jx7k3m9q2w5e8r1t4y6u0i3a";

#[tokio::test]
async fn every_check_has_its_own_code() {
    let notes = Arc::new(Notes::default());
    let server = server(parts(&notes));
    let long = format!("/v1/notes/{}", "a".repeat(30));
    let note = r#"{"text":"a"}"#;
    let (get, post) = (Method::GET, Method::POST);
    let (put, delete) = (Method::PUT, Method::DELETE);
    let cases = [
        ("k05", &get, "/v1/notes/1", "", ""),
        ("k05", &get, "/v1/nothing", "", "k09.invalid.not_found"),
        ("k05", &put, "/v1/notes/1", "", "k09.invalid.not_found"),
        ("k07", &get, "/v1/notes/1", "", "k09.forbidden.edge"),
        ("k05", &delete, "/v1/notes/1", "", "k09.forbidden.identity"),
        ("k05", &get, long.as_str(), "", "k09.invalid.request"),
        ("k05", &get, "/v1/open?a=%zz", "", "k09.invalid.request"),
        ("k05", &post, "/v1/notes", "", "k09.invalid.request"),
        (
            "k05",
            &post,
            "/v1/notes",
            r#"{"text":7}"#,
            "k09.invalid.request",
        ),
        ("k05", &get, "/v1/later", "", "k09.unavailable.not_built"),
        (
            "k07",
            &get,
            "/v1/changes/count",
            "",
            "k09.unavailable.not_built",
        ),
        ("k05", &get, "/v1/changes/count", "", "k09.forbidden.edge"),
        // The handler answers with 200 where the contract says 201.
        ("k05", &post, "/v1/notes", note, "k09.internal.unexpected"),
    ];
    for (caller, method, path, body, expected) in cases {
        let found = code(&server, caller, request(method, path, body)).await;
        assert_eq!(found, expected, "{caller} {method} {path} {body}");
    }
    assert_eq!(notes.reached(), 2, "a refused request reached its handler");
}

#[tokio::test]
async fn the_context_is_complete_and_in_time() {
    let server = server(parts(&Arc::default()));
    let late = Timestamp::now().before(Duration::from_secs(1)).to_string();
    let long = "a".repeat((16 << 10) + 1);
    let cases = [
        (PURPOSE, None, "k09.invalid.context"),
        (RUN, None, "k09.invalid.context"),
        (TRACE, None, "k09.invalid.context"),
        (DEADLINE, Some(late.as_str()), "k09.unavailable.deadline"),
        (
            AUTHORIZATION,
            Some("Bearer nothing"),
            "k09.forbidden.identity",
        ),
        (HOST, Some(long.as_str()), "k09.invalid.request"),
    ];
    for (header, value, expected) in cases {
        let mut message = get("/v1/notes/1");
        let _ = match value {
            Some(value) => message
                .headers_mut()
                .insert(&header, value.parse().unwrap()),
            None => message.headers_mut().remove(&header),
        };
        assert_eq!(code(&server, "k05", message).await, expected, "{header}");
    }
}

#[tokio::test]
async fn an_answer_is_never_kept_by_others() {
    let server = server(parts(&Arc::default()));
    let mut message = get("/v1/open");
    message.headers_mut().remove(RUN);
    let answer = server.answer(None, message).await;
    assert_eq!(answer.status(), StatusCode::OK);
    assert_eq!(answer.headers()["cache-control"], "no-store");
    assert_eq!(answer.headers()["x-content-type-options"], "nosniff");
    let refused = server.answer(None, get("/v1/notes/1")).await;
    assert_eq!(refused.status(), StatusCode::FORBIDDEN);
}

/// Tells who is behind a call.
fn mirror(_: Arc<()>, request: Request) -> Ready<Outcome> {
    let person = request.call.token.map(|token| token.subject.to_string());
    let note = json!({"text": person.map(|name| name[..5].to_owned())});
    ready(Ok(Answer::json(StatusCode::OK, &note)))
}

#[tokio::test]
async fn a_person_is_known_by_the_token() {
    let issuer = Arc::new(LocalIssuer::new().unwrap());
    let provided = Provided::new(CONTRACT).unwrap();
    let server = server(Parts {
        provided: vec![provided.handle("readNote", &Arc::new(()), mirror)],
        verifier: Some(verifier(&issuer)),
        ..parts(&Arc::default())
    });
    let message = for_person(&issuer);
    let answer = server.answer(Some("k05"), message).await.into_body();
    let answer = answer.collect().await.unwrap().to_bytes();
    assert_eq!(answer, r#"{"text":"p-01j"}"#);
}

/// Returns a request with a token of a person and its proof.
fn for_person(issuer: &LocalIssuer) -> Message<Full<Bytes>> {
    let caller = LocalKey::new("").unwrap();
    let token = issuer.issue(&claims(ISSUER, "k09", PERSON, &caller));
    let mut headers = HeaderMap::new();
    let address = "https://k09.test/v1/notes/1";
    let authorized = caller.authorize(&Method::GET, address, &token.unwrap(), &mut headers);
    authorized.unwrap();
    headers.insert(HOST, HeaderValue::from_static("k09.test"));
    let mut message = get("/v1/notes/1");
    message.headers_mut().extend(headers);
    message
}

/// The token of such a call counts, so nobody may say that it does not: the caller would look for a
/// fault of its own.
#[tokio::test]
async fn a_call_whose_proof_finds_no_place_is_refused_as_overload() {
    let issuer = Arc::new(LocalIssuer::new().unwrap());
    let server = server(Parts {
        verifier: Some(verifier(&issuer).remembering(0)),
        ..parts(&Arc::default())
    });
    let found = code(&server, "k05", for_person(&issuer)).await;
    assert_eq!(found, "k09.unavailable.overloaded");
}

#[tokio::test]
async fn tokens_that_cannot_be_verified_halt() {
    /// Has no keys.
    struct Missing;
    impl TokenKeys for Missing {
        fn token_keys(&self) -> Pending<'_, Result<KeySet, Cause>> {
            Box::pin(ready(Err("k18 does not answer".into())))
        }
    }
    let cutoffs = Arc::new(LocalIssuer::new().unwrap());
    let verifier = Verifier::new(ISSUER, "k09", Arc::new(Missing), cutoffs);
    let server = server(Parts {
        verifier: Some(verifier.unwrap()),
        ..parts(&Arc::default())
    });
    let mut message = request(&Method::DELETE, "/v1/notes/1", "");
    let token = HeaderValue::from_static("Bearer a.b.c");
    message.headers_mut().insert(AUTHORIZATION, token);
    assert_eq!(code(&server, "k05", message).await, "k09.halted.provider");
}

/// A halt that covers everything.
struct Halted(Arc<Catalogue>);

impl Gate for Halted {
    fn check(&self, _: &Call) -> Result<(), Problem> {
        Err(self.0.problem("halted.halt"))
    }
}

#[tokio::test]
async fn only_named_operations_run_during_a_halt() {
    let notes = Arc::new(Notes::default());
    let mut parts = parts(&notes);
    parts.gate = Some(Arc::new(Halted(catalogue("k09"))));
    let provided = parts.provided.into_iter();
    let provided = provided.map(|provided| provided.during_halt("readNote"));
    parts.provided = provided.collect();
    let server = server(parts);
    assert_eq!(code(&server, "k05", get("/v1/notes/1")).await, "");
    assert_eq!(
        code(&server, "k05", get("/v1/later")).await,
        "k09.halted.halt"
    );
    let note = request(&Method::POST, "/v1/notes", r#"{"text":"a"}"#);
    assert_eq!(code(&server, "k05", note).await, "k09.halted.halt");
    assert_eq!(notes.reached(), 1);
}

/// Keeps the refusals it gets, or cannot write them.
#[derive(Default)]
struct Book {
    refused: Mutex<Vec<(String, RefusedCall)>>,
    is_broken: bool,
}

impl Recorder for Book {
    fn refused<'a>(
        &'a self,
        call: &'a Call,
        refused: RefusedCall,
    ) -> Pending<'a, Result<Option<EvidenceRef>, Problem>> {
        if self.is_broken {
            let halted = catalogue("k09").problem("halted.evidence");
            return Box::pin(ready(Err(halted)));
        }
        let caller = call.caller.clone().unwrap_or_default();
        self.refused.lock().unwrap().push((caller, refused));
        let hash = Hash::sha256(b"entry");
        Box::pin(ready(Ok(Some(EvidenceRef { sequence: 7, hash }))))
    }
}

#[tokio::test]
async fn the_reason_of_a_refusal_is_recorded_first() {
    let book = Arc::new(Book::default());
    let recorder: Arc<dyn Recorder> = Arc::clone(&book) as _;
    let server = server(Parts {
        recorder: Some(recorder),
        ..parts(&Arc::default())
    });
    let refused = send(&server, "k07", get("/v1/notes/1")).await.unwrap();
    assert_eq!(refused.evidence().map(|entry| entry.sequence), Some(7));
    code(&server, "k05", get("/v1/nothing")).await;
    code(&server, "k05", request(&Method::POST, "/v1/notes", "")).await;
    let expected = RefusedCall {
        operation: "readNote".to_owned(),
        code: "k09.forbidden.edge".to_owned(),
        origin: None,
    };
    let entries = book.refused.lock().unwrap();
    assert_eq!(*entries, [("k07".to_owned(), expected)]);
}

#[tokio::test]
async fn no_refusal_leaves_without_its_record() {
    let book = Book {
        is_broken: true,
        ..Book::default()
    };
    let server = server(Parts {
        recorder: Some(Arc::new(book)),
        ..parts(&Arc::default())
    });
    let found = code(&server, "k07", get("/v1/notes/1")).await;
    assert_eq!(found, "k09.halted.evidence");
}

#[test]
fn the_parts_must_fit_the_contract() {
    let notes = Arc::new(Notes::default());
    let without = Parts {
        verifier: None,
        ..parts(&notes)
    };
    let reason = Server::new(without).err().unwrap().to_string();
    assert!(reason.contains("no verifier"), "{reason}");
    let provided = Provided::new(CONTRACT).unwrap();
    let unknown = Parts {
        provided: vec![provided.handle("readNotes", &notes, Notes::hello)],
        ..parts(&notes)
    };
    let reason = Server::new(unknown).err().unwrap().to_string();
    assert_eq!(reason, "readNotes is not in k09.test.v1");
}

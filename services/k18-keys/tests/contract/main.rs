//! The contract `k18.key-service.v1`: who is let in, and what every operation answers when nothing
//! around the unit works.

mod away;

use std::collections::BTreeSet;
use std::sync::Arc;

use bytes::Bytes;
use http::{Method, Request};
use http_body_util::{BodyExt, Full};
use k18_keys::api::{self, Api};
use mycelvion_callctx::Call;
use mycelvion_contract::{Callers, Catalogue, Contract, Operation};
use mycelvion_service::{Parts, Server};
use mycelvion_trust::local_kernel::parts;
use serde_json::Value;

/// Nothing is answered without the table of keys and the journal.
const NO_JOURNAL: &str = "k18.halted.journal";

/// Verification keys are not given out before it is known which are destroyed or locked.
const NOT_COMPARED: &str = "k18.halted.evidence";

/// One request for every operation of the contract, and what it is answered with.
const REQUESTS: [(&str, &str, &str, &str); 13] = [
    (
        "POST",
        "/v1/sign",
        r#"{"purpose": "k19.action-token", "algorithm": "ML-DSA-65"}"#,
        NO_JOURNAL,
    ),
    ("POST", "/v1/wrap", r#"{"purpose": "k02.data"}"#, NO_JOURNAL),
    (
        "POST",
        "/v1/unwrap",
        r#"{"key": "k02.data/main@1", "wrapped": "AAAA"}"#,
        NO_JOURNAL,
    ),
    (
        "POST",
        "/v1/keys",
        r#"{"purpose": "k02.external-token"}"#,
        NO_JOURNAL,
    ),
    ("GET", "/v1/keys/k02.data%2Fmain@1", "", NO_JOURNAL),
    (
        "POST",
        "/v1/keys/k01.edge-tls%2Fclassical@1/rotate",
        "",
        NO_JOURNAL,
    ),
    (
        "POST",
        "/v1/destructions",
        r#"{"ring": "k12.user/p-01h2xcejqtf2nbrexx3vqjhp41", "reason": "compromise",
            "request": "019413b1-8a40-7000-8000-000000000001"}"#,
        NO_JOURNAL,
    ),
    (
        "GET",
        "/v1/destructions/019413b1-8a40-7000-8000-000000000002",
        "",
        NO_JOURNAL,
    ),
    ("GET", "/v1/health", "", "halted"),
    ("GET", "/v1/jwks/k19.action-token", "", NOT_COMPARED),
    ("GET", "/.well-known/jwks.json", "", NOT_COMPARED),
    ("GET", "/v1/jwks/k13.checkpoint/locked", "", NO_JOURNAL),
    (
        "POST",
        "/v1/signatures/confirm",
        r#"{"purpose": "k13.checkpoint", "signatures": [{"key": "k13.checkpoint/classical@1",
            "input":
                "sha256:0000000000000000000000000000000000000000000000000000000000000000",
            "signature":
                "sha256:0000000000000000000000000000000000000000000000000000000000000000"}]}"#,
        NO_JOURNAL,
    ),
];

/// Returns the server of the unit without anything around it.
fn server() -> Arc<Server> {
    let catalogue = Arc::new(Catalogue::load("k18", api::ERRORS).unwrap());
    let api = Arc::new(Api::new(away::facade(), Arc::clone(&catalogue)));
    let parts = Parts {
        catalogue,
        ..parts("k18", api::provided(&api).unwrap()).unwrap()
    };
    Arc::new(Server::new(parts).unwrap())
}

/// Sends one of the requests and returns the code of the problem it is answered with, or the state
/// when the answer is one.
async fn said(
    server: &Arc<Server>,
    caller: Option<&str>,
    request: (&str, &str, &str, &str),
) -> String {
    let (method, path, body, _) = request;
    let mut request = Request::new(Full::from(body.to_owned()));
    *request.method_mut() = method.parse::<Method>().unwrap();
    *request.uri_mut() = path.parse().unwrap();
    let headers = request.headers_mut();
    Call::start("operations").write(headers).unwrap();
    if !body.is_empty() {
        headers.insert("content-type", "application/json".parse().unwrap());
    }
    let answer = server.answer(caller, request).await;
    let body: Bytes = answer.into_body().collect().await.unwrap().to_bytes();
    let answer: Value = serde_json::from_slice(&body).unwrap();
    let said = answer.get("code").or_else(|| answer.get("state"));
    said.unwrap().as_str().unwrap().to_owned()
}

#[tokio::test]
async fn every_operation_is_there_and_nothing_is_answered_without_the_journal() {
    let contract = Contract::load(api::CONTRACT).unwrap();
    let mut asked = BTreeSet::new();
    let server = server();
    for request in REQUESTS {
        let (method, path, _, expected) = request;
        let (operation, _) = contract.find(&method.parse().unwrap(), path).unwrap();
        asked.insert(operation.id());
        let said = said(&server, Some("k02"), request).await;
        assert_eq!(said, expected, "{method} {path}");
    }
    let all: BTreeSet<_> = contract.operations().iter().map(Operation::id).collect();
    assert_eq!(asked, all);
}

#[tokio::test]
async fn only_consumers_of_the_contract_are_let_in() {
    let contract = Contract::load(api::CONTRACT).unwrap();
    let server = server();
    for request in REQUESTS {
        let (method, path, _, answer) = request;
        let (operation, _) = contract.find(&method.parse().unwrap(), path).unwrap();
        let is_open = operation.callers() == Callers::Anonymous;
        let expected = if is_open {
            [answer; 2]
        } else {
            ["k18.forbidden.identity", "k18.forbidden.edge"]
        };
        let nobody = said(&server, None, request).await;
        // K22 has keys of its own: it starts before K18 (I-23).
        let stranger = said(&server, Some("k22"), request).await;
        assert_eq!([nobody, stranger], expected, "{method} {path}");
    }
}

#[tokio::test]
async fn a_signature_that_the_journal_cannot_have_is_refused_by_the_contract() {
    let server = server();
    let of = |algorithm: &str, digits| format!("{algorithm}:{}", "0".repeat(digits));
    let (short, whole) = (&of("sha256", 1), &of("sha256", 64));
    let (longer, longest) = (&of("sha384", 96), &of("sha512", 128));
    for (input, signature, expected) in [
        (short, whole, "k18.invalid.request"),
        (whole, short, "k18.invalid.request"),
        (longest, whole, "k18.invalid.request"),
        (whole, longer, "k18.invalid.request"),
        (longer, whole, NO_JOURNAL),
    ] {
        let body = format!(
            r#"{{"purpose": "k13.checkpoint", "signatures": [{{"key": "k13.checkpoint/classical@1",
                "input": "{input}", "signature": "{signature}"}}]}}"#
        );
        let request = ("POST", "/v1/signatures/confirm", body.as_str(), "");
        let said = said(&server, Some("k13"), request).await;
        assert_eq!(said, expected, "{input} {signature}");
    }
}

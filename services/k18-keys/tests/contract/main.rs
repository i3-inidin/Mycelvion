//! The contract `k18.key-service.v1`: who is let in, and what every operation answers.

mod unit;

use std::collections::BTreeSet;
use std::sync::Arc;

use bytes::Bytes;
use http::{Method, Request};
use http_body_util::{BodyExt, Full};
use k18_keys::api;
use mycelvion_callctx::Call;
use mycelvion_contract::{Callers, Catalogue, Contract, Operation};
use mycelvion_service::{Parts, Server};
use mycelvion_trust::local_kernel::parts;
use serde_json::Value;

/// One request for every operation of the contract.
const REQUESTS: [(&str, &str, &str); 11] = [
    (
        "POST",
        "/v1/sign",
        r#"{"purpose": "k19.action-token", "algorithm": "ML-DSA-65"}"#,
    ),
    ("POST", "/v1/wrap", r#"{"purpose": "k02.data"}"#),
    (
        "POST",
        "/v1/unwrap",
        r#"{"key": "k02.data/main@1", "wrapped": "AAAA"}"#,
    ),
    ("POST", "/v1/keys", r#"{"purpose": "k02.external-token"}"#),
    ("GET", "/v1/keys/k02.data%2Fmain@1", ""),
    ("POST", "/v1/keys/k01.edge-tls%2Fclassical@1/rotate", ""),
    (
        "POST",
        "/v1/destructions",
        r#"{"ring": "k12.user/p-01h2xcejqtf2nbrexx3vqjhp41", "reason": "compromise",
            "request": "019413b1-8a40-7000-8000-000000000001"}"#,
    ),
    (
        "GET",
        "/v1/destructions/019413b1-8a40-7000-8000-000000000002",
        "",
    ),
    ("GET", "/v1/health", ""),
    ("GET", "/v1/jwks/k19.action-token", ""),
    ("GET", "/.well-known/jwks.json", ""),
];

/// Returns the server of the unit without anything around it.
fn server() -> Arc<Server> {
    let parts = Parts {
        catalogue: Arc::new(Catalogue::load("k18", api::ERRORS).unwrap()),
        ..parts("k18", api::provided().unwrap()).unwrap()
    };
    Arc::new(Server::new(parts).unwrap())
}

/// Sends one of the requests and returns the code of the problem it is answered with.
async fn code(server: &Arc<Server>, caller: Option<&str>, request: (&str, &str, &str)) -> String {
    let (method, path, body) = request;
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
    let problem: Value = serde_json::from_slice(&body).unwrap();
    problem["code"].as_str().unwrap().to_owned()
}

#[tokio::test]
async fn every_operation_is_there_and_not_built_yet() {
    let contract = Contract::load(api::CONTRACT).unwrap();
    let mut asked = BTreeSet::new();
    let server = server();
    for request in REQUESTS {
        let (method, path, _) = request;
        let (operation, _) = contract.find(&method.parse().unwrap(), path).unwrap();
        asked.insert(operation.id());
        let code = code(&server, Some("k02"), request).await;
        assert_eq!(code, "k18.unavailable.not_built", "{method} {path}");
    }
    let all: BTreeSet<_> = contract.operations().iter().map(Operation::id).collect();
    assert_eq!(asked, all);
}

#[tokio::test]
async fn only_consumers_of_the_contract_are_let_in() {
    let contract = Contract::load(api::CONTRACT).unwrap();
    let server = server();
    for request in REQUESTS {
        let (method, path, _) = request;
        let (operation, _) = contract.find(&method.parse().unwrap(), path).unwrap();
        let is_open = operation.callers() == Callers::Anonymous;
        let expected = if is_open {
            ["k18.unavailable.not_built"; 2]
        } else {
            ["k18.forbidden.identity", "k18.forbidden.edge"]
        };
        let nobody = code(&server, None, request).await;
        let stranger = code(&server, Some("k06"), request).await;
        assert_eq!([nobody, stranger], expected, "{method} {path}");
    }
}

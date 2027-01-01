//! The contract `k20.guardian.v1`: who is let in, and what every operation answers.

mod deadline;
mod events;
mod limits;
mod neighbours;
mod proxy;
mod routes;
mod rules;
mod running;
mod target;
mod tool;
mod unit;

use std::collections::BTreeSet;
use std::sync::Arc;

use bytes::Bytes;
use http::{Method, Request};
use http_body_util::{BodyExt, Full};
use k20_guardian::api;
use mycelvion_callctx::Call;
use mycelvion_contract::{Callers, Catalogue, Contract, Operation};
use mycelvion_service::{Parts, Server};
use mycelvion_trust::local_kernel::parts;
use serde_json::Value;

/// One request for every operation of the contract, with a component that may send it.
const REQUESTS: [(&str, &str, &str, &str); 3] = [
    (
        "k04",
        "POST",
        "/v1/checks",
        r#"{"action": "skill.publish", "target": "registry:skills", "parameters": {}}"#,
    ),
    ("k17", "GET", "/v1/profile", ""),
    ("k21", "GET", "/v1/probes", ""),
];

/// Returns the server of the unit without anything around it.
fn server() -> Arc<Server> {
    let parts = Parts {
        catalogue: Arc::new(Catalogue::load("k20", api::ERRORS).unwrap()),
        ..parts("k20", api::provided().unwrap()).unwrap()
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
    Call::start("system.tool-call").write(headers).unwrap();
    if !body.is_empty() {
        headers.insert("content-type", "application/json".parse().unwrap());
        headers.insert("mycelvion-action-token", "e30.e30.AA".parse().unwrap());
        headers.insert("mycelvion-receipt", "e30".parse().unwrap());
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
    for (caller, method, path, body) in REQUESTS {
        let (operation, _) = contract.find(&method.parse().unwrap(), path).unwrap();
        asked.insert(operation.id());
        let code = code(&server, Some(caller), (method, path, body)).await;
        assert_eq!(code, "k20.unavailable.not_built", "{method} {path}");
    }
    let all: BTreeSet<_> = contract.operations().iter().map(Operation::id).collect();
    assert_eq!(asked, all);
}

#[tokio::test]
async fn only_consumers_of_an_operation_are_let_in() {
    let contract = Contract::load(api::CONTRACT).unwrap();
    let server = server();
    for (_, method, path, body) in REQUESTS {
        let (operation, _) = contract.find(&method.parse().unwrap(), path).unwrap();
        let is_open = operation.callers() == Callers::Anonymous;
        let expected = if is_open {
            ["k20.unavailable.not_built"; 2]
        } else {
            ["k20.forbidden.identity", "k20.forbidden.edge"]
        };
        let request = (method, path, body);
        let nobody = code(&server, None, request).await;
        let stranger = code(&server, Some("k06"), request).await;
        assert_eq!([nobody, stranger], expected, "{method} {path}");
    }
}

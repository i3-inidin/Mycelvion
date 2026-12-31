//! What leaves the guardian towards the sender, and which bodies it does not take.

use std::convert::Infallible;
use std::future::ready;

use bytes::Bytes;
use http::{HeaderMap, HeaderName, HeaderValue, Response, StatusCode};
use http_body_util::{BodyExt, Full};
use mycelvion_contract::{Catalogue, Contract};
use serde_json::{Value, json};

use super::{HEADER, Senders, Told, collect, forwarded, told};
use crate::api::ERRORS;
use crate::config::Document;
use crate::domain::block::Block;
use crate::domain::rest::MAX_BODY;
use crate::domain::sample::{Sample, TOKEN};
use crate::domain::token::Claims;

/// The generated contract of the answers.
const STOP: &[u8] = include_bytes!("../generated/k20.stop.v1.json");

/// The document of the test installation.
const DOCUMENT: &str = include_str!("../../../tests/configuration.json");

async fn body(answer: Told) -> Bytes {
    answer.into_body().collect().await.unwrap().to_bytes()
}

#[tokio::test]
async fn a_tool_cannot_speak_in_the_name_of_the_guardian() {
    let mut answer = Response::new(Bytes::from_static(b"{}"));
    *answer.status_mut() = StatusCode::CREATED;
    for (name, value) in [
        ("mycelvion-guardian", "stopped"),
        ("mycelvion-purpose", "operations"),
        ("transfer-encoding", "chunked"),
        ("connection", "close, X-Hop"),
        ("x-hop", "1"),
        ("location", "/payments/1"),
        ("warning", "one"),
        ("warning", "two"),
    ] {
        let name = HeaderName::from_static(name);
        let value = HeaderValue::from_static(value);
        answer.headers_mut().append(name, value);
    }
    let answer = forwarded(answer);
    assert_eq!(answer.status(), StatusCode::CREATED);
    assert_eq!(answer.headers()[HEADER], "forwarded");
    assert_eq!(answer.headers()["location"], "/payments/1");
    assert_eq!(answer.headers().get_all("warning").iter().count(), 2);
    assert_eq!(answer.headers().len(), 4);
    assert_eq!(body(answer).await, "{}");
}

#[tokio::test]
async fn a_failure_has_the_form_of_its_contract() {
    let catalogue = Catalogue::load("k20", ERRORS).unwrap();
    let contract = Contract::load(STOP).unwrap();
    let claims: Claims = serde_json::from_value(Sample::new().claims).unwrap();
    for (code, token, status, reason) in [
        ("forbidden.token_invalid", None, 403, "token_invalid"),
        ("halted.halt_state", Some(&claims), 503, "halt_state"),
        ("unavailable.not_built", Some(&claims), 501, "not_built"),
        ("unavailable.no_answer", Some(&claims), 502, "no_answer"),
    ] {
        let answer = told(&catalogue.problem(code), token, "stopped");
        assert_eq!(answer.headers()[HEADER], "stopped", "{code}");
        assert_eq!(answer.status(), status, "{code}");
        let body = body(answer).await;
        contract.check_document(&body).unwrap();
        let body: Value = serde_json::from_slice(&body).unwrap();
        assert_eq!(body["reason"], reason);
        assert_eq!(body["code"], format!("k20.{code}"));
        let named = body.get("token").and_then(Value::as_str);
        assert_eq!(named, token.map(|_| TOKEN));
    }
}

#[tokio::test]
async fn senders_learn_routes_and_headers_but_not_where_the_tool_is() {
    let document = Document::read(DOCUMENT.as_bytes()).unwrap();
    let senders = Senders::new(&document).unwrap();
    assert!(senders.has("k11-adapter-rest") && !senders.has("k11"));
    let answer = senders.guide();
    assert_eq!(answer.headers()["content-type"], "application/json");
    let guide: Value = serde_json::from_slice(&body(answer).await).unwrap();
    let described: Value = serde_json::from_str(DOCUMENT).unwrap();
    let expected = json!({
        "tool": described["tool"], "credential_header": "Authorization",
        "correlation_header": "X-Request-Reference", "routes": described["rest"]["routes"],
    });
    assert_eq!(guide, expected);
}

#[tokio::test]
async fn a_body_is_read_within_limits_and_has_nothing_after_it() {
    let whole = collect(Full::<Bytes>::from(vec![b' '; MAX_BODY])).await;
    assert_eq!(whole.unwrap().len(), MAX_BODY);
    let large = collect(Full::<Bytes>::from(vec![b' '; MAX_BODY + 1])).await;
    assert_eq!(large, Err(Block::unsupported("size")));
    let late = HeaderMap::from_iter([(HEADER, HeaderValue::from_static("forwarded"))]);
    let late = ready(Some(Ok::<_, Infallible>(late)));
    let trailers = collect(Full::<Bytes>::from("{}").with_trailers(late)).await;
    assert_eq!(trailers, Err(Block::unsupported("header")));
}

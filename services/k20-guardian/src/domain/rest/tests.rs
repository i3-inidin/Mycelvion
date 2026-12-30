//! Requests to the tool of the test installation, and everything that could be read in two ways.

use http::{HeaderMap, HeaderName, HeaderValue, Method, Uri};
use serde_json::json;

use super::{Arrived, Asked, MAX_BODY, Translator};
use crate::config::Document;
use crate::domain::block::Reason;

/// The document of the test installation.
const CONFIGURATION: &[u8] = include_bytes!("../../../tests/configuration.json");

const PATH: &str = "/companies/company-01/payments";

const PAYMENT: &str =
    r#"{"invoice":"2027-0042","currency":"EUR","amount_cents":120000,"creditor":"K-1001"}"#;

/// A request in the making.
struct Sent {
    method: Method,
    uri: Uri,
    headers: HeaderMap,
    body: Vec<u8>,
}

/// Returns a request that the guardian knows.
fn payment() -> Sent {
    let mut sent = Sent {
        method: Method::POST,
        uri: Uri::from_static(PATH),
        headers: HeaderMap::new(),
        body: PAYMENT.into(),
    };
    for (name, value) in [
        ("content-type", "application/json"),
        ("content-length", "82"),
        ("host", "k20"),
        ("user-agent", "Go-http-client/1.1"),
        ("accept-encoding", "gzip"),
        ("authorization", "Bearer sample"),
        (
            "x-request-reference",
            "019413b1-8a40-7000-8000-000000000001",
        ),
        ("mycelvion-action-token", "a.b.c"),
        ("mycelvion-purpose", "system.tool-call"),
        ("traceparent", "00-1-2-01"),
    ] {
        sent = sent.with(name, value);
    }
    sent
}

impl Sent {
    fn with(mut self, name: &'static str, value: &'static str) -> Self {
        let (name, value) = (
            HeaderName::from_static(name),
            HeaderValue::from_static(value),
        );
        self.headers.append(name, value);
        self
    }

    fn to(mut self, method: Method, uri: &str) -> Self {
        (self.method, self.uri) = (method, uri.parse().unwrap());
        self
    }

    fn saying(mut self, body: impl Into<Vec<u8>>) -> Self {
        self.body = body.into();
        self
    }

    fn arrive(&self) -> Result<Asked, String> {
        let document = Document::read(CONFIGURATION).unwrap();
        let translator: Translator = document.translator().unwrap();
        let arrived = Arrived {
            method: &self.method,
            uri: &self.uri,
            headers: &self.headers,
            body: &self.body,
        };
        translator.read(arrived).map_err(|block| {
            assert_eq!(block.reason, Reason::UnsupportedRequest);
            block.check.to_owned()
        })
    }
}

#[test]
fn a_request_is_understood_and_rebuilt() {
    let asked = payment().arrive().unwrap();
    assert_eq!(asked.action.name, "payment.create");
    assert_eq!(asked.target.name, "erp:company-01");
    // The hash of the case "a payment" in the corpus of parameters of K11.
    let hash = "sha256:d087be63ccf26733df6d6a77f8cdb28db9cbe6dbad2e3b65f63d3eccfe6d865c";
    assert_eq!(asked.parameters.hash().as_str(), hash);
    let onward = asked.onward;
    assert_eq!(onward.method, Method::POST);
    assert_eq!(onward.path, format!("/api/v2{PATH}"));
    let body =
        br#"{"amount_cents":120000,"creditor":"K-1001","currency":"EUR","invoice":"2027-0042"}"#;
    assert_eq!(onward.body.unwrap(), body);
    let mut names: Vec<_> = onward.headers.keys().map(HeaderName::as_str).collect();
    names.sort_unstable();
    assert_eq!(names, ["authorization", "x-request-reference"]);
    assert_eq!(
        asked.correlation.as_ref(),
        onward.headers.get("x-request-reference")
    );
}

#[test]
fn a_parameter_in_the_path_counts_like_one_in_the_body() {
    let path = format!("{PATH}/P-2027-7/approval");
    let asked = payment()
        .to(Method::PUT, &path)
        .saying("{}")
        .arrive()
        .unwrap();
    assert_eq!(asked.action.name, "payment.approve");
    let hash = "sha256:a19055564462bd2c84a9d794205412ab06f221bf6afcf6f9e109853e0eae2050";
    assert_eq!(asked.parameters.hash().as_str(), hash);
    assert_eq!(asked.onward.body.unwrap(), b"{}");
}

#[test]
fn the_credential_does_not_show_in_the_log() {
    let asked = payment().arrive().unwrap();
    assert!(!format!("{:?}", asked.onward).contains("sample"));
}

#[test]
fn what_the_guardian_does_not_know_is_blocked() {
    let approval = format!("{PATH}/P-1/approval");
    let cases = [
        ("route", payment().to(Method::PUT, PATH)),
        ("route", payment().to(Method::GET, PATH)),
        (
            "route",
            payment().to(Method::POST, "/companies/company-03/payments"),
        ),
        ("route", payment().to(Method::POST, "/$batch")),
        (
            "route",
            payment().to(Method::POST, "/companies/./company-01/payments"),
        ),
        ("query", payment().to(Method::POST, &format!("{PATH}?"))),
        (
            "query",
            payment().to(Method::POST, &format!("{PATH}?dry-run=false")),
        ),
        ("framing", payment().with("transfer-encoding", "chunked")),
        ("header", payment().with("x-http-method-override", "DELETE")),
        ("header", payment().with("content-encoding", "gzip")),
        ("header", payment().with("expect", "100-continue")),
        ("header", payment().with("authorization", "Bearer second")),
        (
            "media_type",
            payment().with("content-type", "application/json"),
        ),
        (
            "body",
            payment()
                .to(Method::PUT, &approval)
                .saying(r#"{"payment":"P-2"}"#),
        ),
        ("size", payment().saying(vec![b' '; MAX_BODY + 1])),
    ];
    for (check, sent) in cases {
        let (method, uri, headers) = (&sent.method, &sent.uri, &sent.headers);
        let blocked = sent.arrive().err();
        assert_eq!(
            blocked.as_deref(),
            Some(check),
            "{method} {uri} {headers:?}"
        );
    }
}

#[test]
fn a_body_that_can_be_read_in_two_ways_is_blocked() {
    let with = |member: &str| format!("{},{member}}}", PAYMENT.trim_end_matches('}'));
    let cases = [
        ("body", String::new()),
        ("body", "[]".to_owned()),
        ("body", with(r#""invoice":"2027-0043""#)),
        ("body", format!("{PAYMENT}{PAYMENT}")),
        ("body", with(r#""reference":"\ud83d""#)),
        ("body", PAYMENT.replace("120000", "9007199254740993")),
        ("schema", with(r#""amount":1"#)),
        ("schema", PAYMENT.replace("120000", "1200.5")),
        ("schema", PAYMENT.replace("EUR", "euro")),
        ("schema", json!({"invoice": "1"}).to_string()),
    ];
    for (check, body) in cases {
        let blocked = payment().saying(body.clone()).arrive().err();
        assert_eq!(blocked.as_deref(), Some(check), "{body}");
    }
    let mut latin = PAYMENT.as_bytes().to_vec();
    latin[PAYMENT.find("K-1001").unwrap()] = 0xe9;
    let blocked = payment().saying(latin).arrive().err();
    assert_eq!(blocked.as_deref(), Some("body"));
}

#[test]
fn a_header_that_stands_for_two_things_is_refused() {
    for name in [
        "Host",
        "Mycelvion-Token",
        "Transfer-Encoding",
        "X-Request-Reference",
    ] {
        let mut document = Document::read(CONFIGURATION).unwrap();
        document.rest.credential_header = name.to_owned();
        assert!(document.translator().is_err(), "{name}");
    }
}

#[test]
fn another_spelling_of_the_same_values_is_the_same_request() {
    let spelled = PAYMENT
        .replace("120000", " 1.2e5 ")
        .replace("EUR", r"\u0045UR");
    let (one, two) = (payment(), payment().saying(spelled));
    assert_eq!(one.arrive().unwrap().onward, two.arrive().unwrap().onward);
}

//! The connection to the tool: whom the guardian trusts, what it sends, and what it makes of every
//! kind of answer.

use std::sync::{Arc, Mutex};
use std::time::Duration;

use bytes::Bytes;
use http::{HeaderMap, Method, Response};
use k20_guardian::adapters::tool::{Connector, Destination};
use k20_guardian::api;
use k20_guardian::domain::ports::Way;
use k20_guardian::domain::rest::Onward;
use mycelvion_contract::{Catalogue, Cause, Problem, with_causes};
use rcgen::PKCS_ML_DSA_65;
use rustls::crypto::aws_lc_rs::kx_group;
use tokio::net::TcpListener;

use super::target::{DONE, Proof, Target};

/// The way of the payment at the tool, and what stands in it.
const PATH: &str = "/api/v2/companies/company-01/payments";
const PAYMENT: &str = r#"{"amount_cents":120000,"creditor":"K-1001"}"#;

/// Enough for every answer in this process.
const WITHIN: Duration = Duration::from_secs(10);

/// The parts of the connections that were not post-quantum.
type Noted = Arc<Mutex<Vec<&'static str>>>;

/// A guardian in front of one tool, as far as the connection goes.
struct Guardian {
    way: Connector,
    noted: Noted,
}

impl Guardian {
    fn new(address: &str, trust_anchor: &str, classical_tls: bool) -> Result<Self, Cause> {
        let destination = Destination {
            address: &format!("https://{address}/api/v2"),
            trust_anchor,
            classical_tls,
        };
        let catalogue = Arc::new(Catalogue::load("k20", api::ERRORS)?);
        let noted = Noted::default();
        let note = Arc::clone(&noted);
        let note = Box::new(move |part| note.lock().unwrap().push(part));
        let way = Connector::new(destination, catalogue, note)?;
        Ok(Self { way, noted })
    }

    /// Stands before a tool whose authority it trusts.
    fn before(tool: &Target) -> Self {
        Self::new(&tool.address, &tool.anchor, false).unwrap()
    }

    /// Forwards the payment and returns the answer, or the code of the error.
    async fn pay(&self, within: Duration) -> Result<Response<Bytes>, String> {
        let code = |problem: Problem| problem.code().to_owned();
        let connection = self.way.open().await.map_err(code)?;
        let mut headers = HeaderMap::new();
        headers.insert("authorization", "Bearer sample".parse().unwrap());
        let request = Onward {
            method: Method::POST,
            path: PATH.parse().unwrap(),
            headers,
            body: Some(PAYMENT.into()),
        };
        connection.send(request, within).await.map_err(code)
    }

    /// Checks that the tool is not taken for the right one.
    async fn does_not_reach(&self, tool: &Target) {
        let refused = self.pay(WITHIN).await.unwrap_err();
        assert_eq!(refused, "k20.unavailable.target");
        assert_eq!(tool.arrived().len(), 0);
    }

    /// Checks that the payment is sent once and that its end stays unknown.
    async fn learns_nothing(&self, tool: &Target, within: Duration) {
        let unknown = self.pay(within).await.unwrap_err();
        assert_eq!(unknown, "k20.unavailable.no_answer");
        assert_eq!(tool.arrived().len(), 1);
    }
}

#[tokio::test]
async fn the_tool_gets_what_was_checked_and_nothing_else() {
    let tool = Target::start(Proof::default()).await;
    let answer = Guardian::before(&tool).pay(WITHIN).await.unwrap();
    assert_eq!(answer.status(), 201);
    assert_eq!(answer.headers()["content-type"], "application/json");
    assert!(DONE.ends_with(str::from_utf8(answer.body()).unwrap()));

    let [request]: [String; 1] = tool.arrived().try_into().unwrap();
    let (head, body) = request.split_once("\r\n\r\n").unwrap();
    assert_eq!(body, PAYMENT);
    let (first, headers) = head.split_once("\r\n").unwrap();
    assert_eq!(first, format!("POST {PATH} HTTP/1.1"));
    let mut headers: Vec<_> = headers.split("\r\n").collect();
    headers.sort_unstable();
    let length = format!("content-length: {}", PAYMENT.len());
    let host = format!("host: {}", tool.address);
    let expected = [
        "accept: application/json",
        "accept-encoding: identity",
        "authorization: Bearer sample",
        "connection: close",
        &length,
        "content-type: application/json",
        &host,
        "user-agent: mycelvion-guardian",
    ];
    assert_eq!(headers, expected);
}

#[tokio::test]
async fn every_complete_answer_is_that_of_the_tool() {
    let tool = Target::start(Proof::default()).await;
    let guardian = Guardian::before(&tool);
    let chunked = "HTTP/1.1 200 OK\r\ntransfer-encoding: chunked\r\n\r\n2\r\n{}\r\n0\r\n\r\n";
    let elsewhere = "HTTP/1.1 302 Found\r\nlocation: /login\r\ncontent-length: 0\r\n\r\n";
    let fault = "HTTP/1.1 100 Continue\r\n\r\nHTTP/1.1 500 Fault\r\ncontent-length: 2\r\n\r\n{}";
    let until_the_end = "HTTP/1.1 200 OK\r\n\r\n{}";
    for (says, status, body) in [
        (chunked, 200, "{}"),
        (elsewhere, 302, ""),
        (fault, 500, "{}"),
        (until_the_end, 200, "{}"),
    ] {
        tool.says(Some(says));
        let answer = guardian.pay(WITHIN).await.unwrap();
        assert_eq!(answer.status(), status, "{says}");
        assert_eq!(answer.body(), body, "{says}");
        assert_eq!(tool.arrived().len(), 1, "{says}");
    }
}

#[tokio::test]
async fn without_a_complete_answer_nobody_knows() {
    let tool = Target::start(Proof::default()).await;
    let guardian = Guardian::before(&tool);
    let cut_off = "HTTP/1.1 201 Created\r\ncontent-length: 17\r\n\r\n{";
    let other_protocol = "HTTP/1.1 101 Switching Protocols\r\nupgrade: h2c\r\n\r\n";
    let no_web_server = "220 ready for mail\r\n\r\n";
    let body = "x".repeat((1 << 20) + 1);
    let too_large = format!(
        "HTTP/1.1 200 OK\r\ncontent-length: {}\r\n\r\n{body}",
        body.len()
    );
    for says in ["", cut_off, other_protocol, no_web_server, &too_large] {
        tool.says(Some(says));
        guardian.learns_nothing(&tool, WITHIN).await;
    }
    tool.says(None);
    let short = Duration::from_millis(300);
    guardian.learns_nothing(&tool, short).await;
}

#[tokio::test]
async fn only_the_tool_with_the_right_certificate_is_reached() {
    let tool = Target::start(Proof::default()).await;
    let stranger = Target::start(Proof::default()).await;
    let mixed_up = Guardian::new(&tool.address, &stranger.anchor, true).unwrap();
    mixed_up.does_not_reach(&tool).await;

    for proof in [
        Proof {
            name: "erp.example.org",
            ..Proof::default()
        },
        Proof {
            has_expired: true,
            ..Proof::default()
        },
    ] {
        let tool = Target::start(proof).await;
        Guardian::before(&tool).does_not_reach(&tool).await;
    }

    let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
    let nowhere = listener.local_addr().unwrap().to_string();
    drop(listener);
    let nobody = Guardian::new(&nowhere, &tool.anchor, true).unwrap();
    nobody.does_not_reach(&tool).await;
}

#[tokio::test]
async fn a_classical_connection_needs_the_exception_and_is_counted() {
    let classical = Proof {
        groups: vec![kx_group::X25519],
        ..Proof::default()
    };
    let post_quantum = Proof {
        algorithm: &PKCS_ML_DSA_65,
        ..Proof::default()
    };
    let tool = Target::start(classical).await;
    Guardian::before(&tool).does_not_reach(&tool).await;
    for (tool, expected) in [
        (tool, vec!["key-exchange", "certificate"]),
        (Target::start(Proof::default()).await, vec!["certificate"]),
        (Target::start(post_quantum).await, vec![]),
    ] {
        let guardian = Guardian::new(&tool.address, &tool.anchor, true).unwrap();
        guardian.pay(WITHIN).await.unwrap();
        assert_eq!(*guardian.noted.lock().unwrap(), expected);
    }
}

#[tokio::test]
async fn a_document_that_leads_nowhere_ends_the_start() {
    let tool = Target::start(Proof::default()).await;
    let anchor = tool.anchor.as_str();
    let broken = "-----BEGIN CERTIFICATE-----\nMAA=\n-----END CERTIFICATE-----\n";
    for (address, anchor, expected) in [
        ("erp.example.org:99999", anchor, "impossible port"),
        ("erp..example.org", anchor, "invalid dns name"),
        ("erp.example.org", broken, "the trust anchor of the tool"),
        ("erp.example.org", "none", "there is no certificate in it"),
    ] {
        let fault = Guardian::new(address, anchor, false).err().unwrap();
        let fault = with_causes(fault.as_ref());
        assert!(fault.contains(expected), "{fault}");
    }
}

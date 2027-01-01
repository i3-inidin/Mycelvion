//! A payment on its way through the running unit to the tool, with real certificates and
//! signatures.

use std::time::Duration;

use base64::Engine;
use base64::engine::general_purpose::URL_SAFE_NO_PAD;
use bytes::Bytes;
use http::{Method, Request, StatusCode};
use http_body_util::Full;
use mycelvion_callctx::Call;
use mycelvion_trust::halt::Scope;
use mycelvion_wire::Timestamp;
use serde_json::{Value, json};
use tokio::time::timeout;

use super::running::{Around, Told, Unit};

/// The ID of the token.
pub const TOKEN: &str = "019413b1-8a40-7000-8000-000000000001";

/// The payment, and what K11 has computed for it.
const PAYMENT: &str =
    r#"{"invoice":"2027-0042","currency":"EUR","amount_cents":120000,"creditor":"K-1001"}"#;
const PARAMS: &str = "sha256:d087be63ccf26733df6d6a77f8cdb28db9cbe6dbad2e3b65f63d3eccfe6d865c";
const CONTENT: &str = "sha256:fa98d4674a9af7ad769953660752707057e1e6dcce2b9a431a9f514ab6efc19f";

/// An action as K11 sends it.
pub struct Order<'a> {
    /// The ID of its token.
    pub token: &'a str,
    /// The action type.
    pub action: &'a str,
    /// The target by its name in the token.
    pub target: &'a str,
    /// The path at the tool.
    pub path: &'a str,
    /// The parameters, and what K11 has computed for them.
    pub body: &'a str,
    pub params: &'a str,
    pub content: &'a str,
}

/// The payment in order.
pub const ORDER: Order<'_> = Order {
    token: TOKEN,
    action: "payment.create",
    target: "erp:company-01",
    path: "/companies/company-01/payments",
    body: PAYMENT,
    params: PARAMS,
    content: CONTENT,
};

/// Returns the request for an action with everything that K19 and K11 have signed.
pub fn request(around: &Around, call: &Call, order: &Order<'_>) -> Request<Full<Bytes>> {
    let Order {
        token: id,
        action,
        target,
        params,
        ..
    } = order;
    let now = Timestamp::now();
    let issued = now.time().unix_timestamp();
    let claims = json!({
        "iss": "https://k19.test", "jti": id, "sub": "p-01h2xcejqtf2nbrexx3vqjhp41",
        "act": {"sub": "a-01h2xcejqtf2nbrexx3vqjhp41"}, "cnf": {"jkt": "x".repeat(43)},
        "area": "default", "purpose": "operations", "action": action,
        "tool": "erp-payments@3.2.0", "target": target, "mode": "write",
        "stp": {"pln": TOKEN, "n": 1, "att": 1, "tgt": target}, "params": params,
        "decisions": {"k03": TOKEN, "k16": TOKEN, "k11": TOKEN},
        "versions": {"policy": "default@1", "rulebook": "1"},
        "epoch": 1, "iat": issued, "exp": issued + 180,
    });
    let receipt = json!({
        "token": id, "execution": TOKEN, "action": action,
        "target": target, "params": params, "content_hash": order.content,
        "time": now, "gateway": "spiffe://test/k11",
    });
    let keys = &around.keys.keys;
    let kind = "mycelvion-action+jwt";
    let token = keys.token("k19.action-token", kind, &claims).unwrap();
    let receipt = receipt.to_string();
    let receipt = keys.sign("k11.receipt", receipt.as_bytes()).unwrap();
    let receipt = URL_SAFE_NO_PAD.encode(json!(receipt).to_string());

    let mut request = Request::new(Full::from(order.body.to_owned()));
    *request.method_mut() = Method::POST;
    *request.uri_mut() = order.path.parse().unwrap();
    call.write(request.headers_mut()).unwrap();
    for (name, value) in [
        ("content-type", "application/json"),
        ("authorization", "Bearer sample"),
        ("x-request-reference", id),
        ("mycelvion-action-token", &token),
        ("mycelvion-receipt", &receipt),
    ] {
        request.headers_mut().insert(name, value.parse().unwrap());
    }
    request
}

/// Sends the payment as the adapter of K11.
pub async fn pay(around: &Around, unit: &Unit) -> Told {
    let call = Call::start("system.tool-call");
    unit.sender.send(request(around, &call, &ORDER)).await
}

/// Sends the payment again and again until the answer is as expected, because the guardian learns
/// of a change a moment later.
pub async fn pay_until(around: &Around, unit: &Unit, is_expected: impl Fn(&Told) -> bool) -> Told {
    let expected = async {
        loop {
            let told = pay(around, unit).await;
            if is_expected(&told) {
                return told;
            }
        }
    };
    timeout(Duration::from_secs(10), expected).await.unwrap()
}

/// Checks that the tool has done its work and the sender knows it.
pub fn forwarded(told: &Told) {
    assert_eq!(told.guardian, "forwarded", "{told:?}");
    assert_eq!(told.status, StatusCode::CREATED);
    assert_eq!(told.body, json!({"id": "P-2027-7"}));
}

/// Returns what stands in the only entry about a request that was stopped.
pub fn entry(around: &Around) -> Value {
    let entries = around.kernel.chain.entries("h.guardian");
    assert_eq!(entries.len(), 1, "{entries:?}");
    entries[0].fields.clone()
}

/// Checks that the payment was stopped with a code, and returns the answer.
pub fn stopped(told: Told, code: &str) -> Value {
    assert_eq!(told.guardian, "stopped");
    assert_eq!(told.body["code"], code, "{told:?}");
    let reason = code.rsplit('.').next();
    assert_eq!(told.body["reason"].as_str(), reason);
    assert_eq!(told.body["status"], told.status.as_u16());
    told.body
}

#[tokio::test]
async fn a_payment_in_order_reaches_the_tool_once() {
    let around = Around::start().await;
    let ended = around.watch(&around.configuration, async |unit: Unit| {
        unit.is_ready().await;
        let told = pay(&around, &unit).await;
        forwarded(&told);
        assert_eq!(around.kernel.chain.entries("h.guardian"), []);
        let arrived = around.tool.arrived();
        assert_eq!(arrived.len(), 1);
        let line = "POST /api/v2/companies/company-01/payments HTTP/1.1\r\n";
        assert!(arrived[0].starts_with(line), "{arrived:?}");
        let sample = "authorization: Bearer sample\r\n";
        assert!(arrived[0].contains(sample), "{arrived:?}");
        assert!(!arrived[0].contains("\r\nmycelvion-"), "{arrived:?}");
        let members = r#"{"amount_cents":120000,"creditor":"K-1001","currency":"EUR","#;
        assert!(arrived[0].contains(members), "{arrived:?}");

        // The same valid request again, as a sender that is faulty or taken over could send it.
        let body = stopped(pay(&around, &unit).await, "k20.forbidden.token_invalid");
        assert_eq!(body["token"], TOKEN);
        assert_eq!(entry(&around)["check"], "used");
        assert_eq!(around.tool.arrived(), [""; 0]);
    });
    ended.await.unwrap();
}

#[tokio::test]
async fn only_the_senders_of_the_document_may_send() {
    let around = Around::start().await;
    let ended = around.watch(&around.configuration, async |unit: Unit| {
        unit.is_ready().await;
        let call = Call::start("system.tool-call");
        let told = unit.stranger.send(request(&around, &call, &ORDER)).await;
        stopped(told, "k20.forbidden.edge");
        let refused = around.kernel.chain.entries("system.refused");
        let refused = refused.last().unwrap();
        assert_eq!(refused.run, call.run.as_str());
        assert_eq!(refused.fields["operation"], "forward");
        assert_eq!(refused.fields["code"], "k20.forbidden.edge");
        assert_eq!(refused.fields["caller"], "k06");
    });
    ended.await.unwrap();
}

#[tokio::test]
async fn a_token_that_k11_has_not_consumed_is_blocked_with_an_entry() {
    let around = Around::start().await;
    around.ledger.says(Err("invalid.not_found"));
    let ended = around.watch(&around.configuration, async |unit: Unit| {
        unit.is_ready().await;
        let body = stopped(pay(&around, &unit).await, "k20.forbidden.token_invalid");
        assert_eq!(body["token"], TOKEN);
        let expected = json!({
            "guardian": "k20", "protocol": "rest", "source": "k11", "result": "block",
            "reason": "token_invalid", "check": "not_consumed", "jti": TOKEN,
        });
        assert_eq!(entry(&around), expected);
    });
    ended.await.unwrap();
}

#[tokio::test]
async fn k19_says_how_a_token_has_ended() {
    let around = Around::start().await;
    let ended = around.watch(&around.configuration, async |unit: Unit| {
        unit.is_ready().await;
        for (state, check) in [
            (json!({"state": "reserved"}), "not_consumed"),
            (json!({"state": "invalid", "reason": "halt"}), "revoked"),
            (json!({"state": "invalid"}), "expired"),
        ] {
            around.ledger.says(Ok(state));
            stopped(pay(&around, &unit).await, "k20.forbidden.token_invalid");
            let entries = around.kernel.chain.entries("h.guardian");
            assert_eq!(entries.last().unwrap().fields["check"], check);
        }
    });
    ended.await.unwrap();
}

#[tokio::test]
async fn a_halt_stops_the_payment() {
    let around = Around::start().await;
    let ended = around.watch(&around.configuration, async |unit: Unit| {
        unit.is_ready().await;
        around.kernel.halts.set(&[(Scope::Tool, "erp-payments")]);
        let is_halted = |told: &Told| told.body["code"] == "k20.halted.halt";
        let told = pay_until(&around, &unit, is_halted).await;
        let body = stopped(told, "k20.halted.halt");
        assert_eq!(body["token"], Value::Null, "nobody has read it");
        let entries = around.kernel.chain.entries("h.guardian");
        let entry = &entries.last().unwrap().fields;
        assert_eq!([&entry["reason"], &entry["check"]], ["halted", "halt"]);
    });
    ended.await.unwrap();
}

#[tokio::test]
async fn nothing_goes_on_without_halts_keys_or_k19() {
    let around = Around::start().await;
    around.kernel.halts.silence();
    let ended = around.watch(&around.configuration, async |unit: Unit| {
        stopped(pay(&around, &unit).await, "k20.halted.halt_state");
    });
    ended.await.unwrap();

    let around = Around::start().await;
    around.keys.fail(Some("halted.provider"));
    let ended = around.watch(&around.configuration, async |unit: Unit| {
        unit.is_ready().await;
        stopped(pay(&around, &unit).await, "k20.halted.keys");
    });
    ended.await.unwrap();

    let around = Around::start().await;
    around.ledger.says(Err("halted.evidence"));
    let ended = around.watch(&around.configuration, async |unit: Unit| {
        unit.is_ready().await;
        let body = stopped(pay(&around, &unit).await, "k20.halted.provider");
        assert_eq!(body["token"], TOKEN);
    });
    ended.await.unwrap();
}

#[tokio::test]
async fn a_block_that_k13_does_not_take_is_a_halt() {
    let around = Around::start().await;
    around.ledger.says(Err("invalid.not_found"));
    let ended = around.watch(&around.configuration, async |unit: Unit| {
        unit.is_ready().await;
        around.kernel.chain.fail(Some("halted.provider"));
        stopped(pay(&around, &unit).await, "k20.halted.evidence");
        assert_eq!(around.kernel.chain.entries("h.guardian"), []);
    });
    ended.await.unwrap();
}

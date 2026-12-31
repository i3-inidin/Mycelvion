//! What the running unit tells the other components about blocks.

use bytes::Bytes;
use http::Request;
use http_body_util::Full;
use k20_guardian::adapters::blocks::CONTRACT;
use mycelvion_callctx::Call;
use mycelvion_events::local_transport::LocalTransport;
use mycelvion_trust::halt::Scope;
use mycelvion_wire::Id;
use serde_json::{Value, json};

use super::proxy::{ORDER, Order, TOKEN, forwarded, pay, pay_until, request, stopped};
use super::running::{Around, Told, Unit};

#[tokio::test]
async fn an_event_waits_for_the_transport_and_arrives_there() {
    let mut around = Around::start().await;
    let authority = around.kernel.installation.authority();
    let transport = LocalTransport::start(authority, "k20", CONTRACT).await;
    let transport = transport.unwrap();
    around.events = transport.address().to_owned();
    around.ledger.says(Err("invalid.not_found"));
    let ended = around.watch(&around.configuration, async |unit: Unit| {
        unit.is_ready().await;
        // The server is there, but nobody has created the stream.
        let block = stopped(pay(&around, &unit).await, "k20.forbidden.token_invalid");
        unit.reports("events: k20.blocked waits since", true).await;
        unit.is_ready().await;
        // Its token is used up now, also when K11 has consumed it in the meantime.
        around.ledger.says(Ok(json!({"state": "consumed"})));
        let again = stopped(pay(&around, &unit).await, "k20.forbidden.token_invalid");
        assert_eq!(around.tool.arrived(), [""; 0]);

        transport.prepare().await.unwrap();
        unit.reports("waits since", false).await;
        let events = transport.events().await.unwrap();
        assert_eq!(events.len(), 2, "{events:?}");
        let told = [(block, true), (again, false)];
        for ((subject, event), (body, nothing_sent)) in events.iter().zip(told) {
            assert_eq!(subject, "mycelvion.k20.verdicts");
            assert_eq!(event["source"], "spiffe://test/k20");
            assert_eq!(event["type"], "k20.blocked");
            Id::parse(event["id"].as_str().unwrap()).unwrap();
            let expected = json!({
                "guardian": "k20", "protocol": "rest", "reason": "token_invalid",
                "action": "payment.create", "agent": "a-01h2xcejqtf2nbrexx3vqjhp41",
                "token": TOKEN, "nothing_sent": nothing_sent, "evidence": body["evidence"],
            });
            assert_eq!(event["data"], expected);
        }
    });
    ended.await.unwrap();
}

/// Returns what the waiting events say about what was sent.
async fn waiting(around: &Around) -> Vec<Value> {
    let session = around.database.open().await.unwrap();
    let all = "SELECT data FROM outbox ORDER BY sequence";
    let rows = session.query_typed(all, &[]).await.unwrap();
    let read = |text: &str| serde_json::from_str::<Value>(text).unwrap();
    let events = rows.iter().map(|row| read(row.get(0)));
    events.map(|event| event["nothing_sent"].clone()).collect()
}

#[tokio::test]
async fn a_payment_that_was_sent_is_not_called_blocked_when_it_comes_again() {
    let around = Around::start().await;
    let ended = around.watch(&around.configuration, async |unit: Unit| {
        unit.is_ready().await;
        forwarded(&pay(&around, &unit).await);
        assert_eq!(waiting(&around).await, [] as [Value; 0]);
        // Without the transport a block stays a block.
        stopped(pay(&around, &unit).await, "k20.forbidden.token_invalid");
        assert_eq!(waiting(&around).await, [json!(false)]);
        // A halt is no block.
        around.kernel.halts.set(&[(Scope::Tool, "erp-payments")]);
        let is_halted = |told: &Told| told.body["code"] == "k20.halted.halt";
        pay_until(&around, &unit, is_halted).await;
        let before = waiting(&around).await.len();
        stopped(pay(&around, &unit).await, "k20.halted.halt");
        assert_eq!(waiting(&around).await.len(), before);
    });
    ended.await.unwrap();
}

#[tokio::test]
async fn a_broken_connection_is_no_block_and_the_payment_can_still_be_sent() {
    let around = Around::start().await;
    let ended = around.watch(&around.configuration, async |unit: Unit| {
        unit.is_ready().await;
        let call = Call::start("system.tool-call");
        let payment = request(&around, &call, &ORDER);
        unit.sender.send_a_part(payment).await;
        forwarded(&pay(&around, &unit).await);
        assert_eq!(waiting(&around).await, [] as [Value; 0]);
        assert_eq!(around.kernel.chain.entries("h.guardian"), []);
    });
    ended.await.unwrap();
}

/// What somebody has changed in a request.
type Change = fn(&mut Request<Full<Bytes>>);

#[tokio::test]
async fn k11_learns_that_a_request_was_not_sent_which_nobody_could_read() {
    let route: Change = |sent| *sent.uri_mut() = "/payments".parse().unwrap();
    let header: Change = |sent| {
        sent.headers_mut().insert("x-other", "1".parse().unwrap());
    };
    let code = "k20.forbidden.unsupported_request";
    let around = Around::start().await;
    let ended = around.watch(&around.configuration, async |unit: Unit| {
        unit.is_ready().await;
        let call = Call::start("system.tool-call");
        let tokens = [TOKEN, "019413b1-8a40-7000-8000-000000000002"];
        for (token, change) in tokens.into_iter().zip([route, header]) {
            let order = Order { token, ..ORDER };
            let mut sent = request(&around, &call, &order);
            change(&mut sent);
            let mut forged = sent.clone();
            let invalid = "e30.e30.AA".parse().unwrap();
            forged
                .headers_mut()
                .insert("mycelvion-action-token", invalid);
            let unknown = stopped(unit.sender.send(forged).await, code);
            assert_eq!(unknown["token"], Value::Null);
            let known = stopped(unit.sender.send(sent).await, code);
            assert_eq!(known["token"], token);
            assert_eq!(known["reason"], unknown["reason"]);
        }
        // The token is used up now, also for a request that is in order.
        stopped(pay(&around, &unit).await, "k20.forbidden.token_invalid");
        let expected = json!([null, true, null, true, false]);
        assert_eq!(json!(waiting(&around).await), expected);
        assert_eq!(around.tool.arrived(), [""; 0]);
    });
    ended.await.unwrap();
}

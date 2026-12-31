//! What a sender learns when it asks which requests the guardian takes.

use std::fs;
use std::path::Path;
use std::time::Duration;

use bytes::Bytes;
use http::{Request, StatusCode};
use http_body_util::Full;
use mycelvion_callctx::Call;
use mycelvion_contract::Contract;
use mycelvion_trust::halt::Scope;
use mycelvion_wire::Id;
use serde_json::{Value, json};
use tokio::time::timeout;

use super::proxy::stopped;
use super::running::{Around, Sender, Told, Unit};

/// The generated contract of the answer.
const ROUTES: &[u8] = include_bytes!("../../src/api/generated/k20.routes.v1.json");

/// Asks a question at the address for the requests to the tool.
async fn ask(sender: &Sender, method: &str, path: &str) -> Told {
    let mut request = Request::new(Full::<Bytes>::default());
    *request.method_mut() = method.parse().unwrap();
    *request.uri_mut() = path.parse().unwrap();
    let call = Call::start("system.tool-call");
    call.write(request.headers_mut()).unwrap();
    sender.send(request).await
}

/// Asks for the routes until there is another answer.
async fn ask_until_refused(sender: &Sender) -> Told {
    loop {
        let told = ask(sender, "GET", "/").await;
        if told.guardian != "routes" {
            return told;
        }
    }
}

#[tokio::test]
async fn a_sender_learns_which_requests_the_guardian_takes() {
    let around = Around::start().await;
    let ended = around.watch(&around.configuration, async |unit: Unit| {
        unit.is_ready().await;
        let told = ask(&unit.sender, "GET", "/").await;
        assert_eq!(told.status, StatusCode::OK);
        assert_eq!(told.guardian, "routes");
        let contract = Contract::load(ROUTES).unwrap();
        let text = told.body.to_string();
        contract.check_document(text.as_bytes()).unwrap();
        let tool = json!({"id": "erp-payments", "versions": ["3.2.0"]});
        assert_eq!(told.body["tool"], tool);
        assert_eq!(told.body["routes"][0]["action"], "payment.create");
        assert_eq!(around.tool.arrived(), [""; 0]);
        for kind in ["h.guardian", "system.refused"] {
            assert_eq!(around.kernel.chain.entries(kind), []);
        }

        let told = ask(&unit.stranger, "GET", "/").await;
        stopped(told, "k20.forbidden.edge");
        let refused = around.kernel.chain.entries("system.refused");
        let fields = &refused.last().unwrap().fields;
        assert_eq!([&fields["operation"], &fields["caller"]], ["routes", "k06"]);
    });
    ended.await.unwrap();
}

#[tokio::test]
async fn any_other_question_is_a_request_that_nobody_knows() {
    let around = Around::start().await;
    let ended = around.watch(&around.configuration, async |unit: Unit| {
        unit.is_ready().await;
        for (method, path) in [
            ("GET", "/?all=true"),
            ("GET", "/companies/company-01/payments"),
            ("POST", "/"),
        ] {
            let told = ask(&unit.sender, method, path).await;
            stopped(told, "k20.forbidden.unsupported_request");
        }
        assert_eq!(around.kernel.chain.entries("h.guardian").len(), 3);
        assert_eq!(around.tool.arrived(), [""; 0]);
    });
    ended.await.unwrap();
}

#[tokio::test]
async fn the_health_report_names_a_place_that_nobody_compares() {
    let around = Around::start().await;
    let notice = "not compared with the target: location of file.write";
    let ended = around.watch(&around.configuration, async |unit: Unit| {
        unit.is_ready().await;
        unit.reports(notice, false).await;
        let told = ask(&unit.sender, "GET", "/").await;
        assert_eq!(told.body["routes"][2]["place"], "location");
    });
    ended.await.unwrap();

    let text = fs::read(&around.configuration).unwrap();
    let mut document: Value = serde_json::from_slice(&text).unwrap();
    let route = document["rest"]["routes"][2].as_object_mut().unwrap();
    assert_eq!(route.remove("place").unwrap(), "location");
    let file = Path::new(env!("CARGO_TARGET_TMPDIR")).join(format!("{}.json", Id::generate()));
    fs::write(&file, document.to_string()).unwrap();
    let ended = around.watch(file.to_str().unwrap(), async |unit: Unit| {
        unit.is_ready().await;
        unit.reports(notice, true).await;
    });
    ended.await.unwrap();
}

#[tokio::test]
async fn a_halt_stops_the_answer() {
    let around = Around::start().await;
    let ended = around.watch(&around.configuration, async |unit: Unit| {
        unit.is_ready().await;
        around.kernel.halts.set(&[(Scope::Tool, "erp-payments")]);
        let refused = ask_until_refused(&unit.sender);
        let told = timeout(Duration::from_secs(10), refused).await.unwrap();
        let body = stopped(told, "k20.halted.halt");
        assert_eq!(body["routes"], Value::Null);
    });
    ended.await.unwrap();
}

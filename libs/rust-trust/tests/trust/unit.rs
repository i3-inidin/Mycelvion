//! A unit that is connected with the trust kernel from its settings, as in production.

use std::sync::Arc;
use std::time::Duration;

use http::StatusCode;
use mycelvion_callctx::Call;
use mycelvion_contract::{Cause, with_causes};
use mycelvion_service::local_installation::generated_catalogue;
use mycelvion_service::{
    Answer, Base, Client, Component, Input, Outcome, Parts, Provided, Provider, Request, Server,
    Settings, run,
};
use mycelvion_trust::Kernel;
use mycelvion_trust::evidence::{Entry, Writer};
use mycelvion_trust::halt::Scope;
use mycelvion_trust::local_kernel::LocalKernel;
use serde_json::{Value, json};
use tokio::io::{AsyncReadExt, AsyncWriteExt};
use tokio::join;
use tokio::net::{TcpListener, TcpStream};
use tokio::time::sleep;
use tokio_util::sync::CancellationToken;

/// A contract with one operation, which proves what it did.
const CONTRACT: &str = r#"{"contract": "k09.test.v1", "version": "0.1.0", "consumers": ["all"],
    "operations": [{"id": "prove", "method": "POST", "path": "/v1/proofs",
        "security": [["mtls"]], "parameters": [], "request": null,
        "responses": {"200": {"application/json": "Proof"}}}],
    "schemas": {"$defs": {"Proof": {"type": "object"}}}}"#;

const KIND: &str = "f.retrieval.evidence";

/// Has no effect without its entry.
async fn prove(writer: Arc<Writer>, request: Request) -> Outcome {
    let entry = Entry::new(KIND, json!({"decision": "allowed", "route": "index"}));
    let place = writer.write(&request.call, entry).await?;
    Ok(Answer::json(StatusCode::OK, &place))
}

/// Connects k09 with everything there is.
fn connect(base: &mut Base) -> Result<Server, Cause> {
    let mut kernel = Kernel::new(base);
    let writer = Arc::new(kernel.evidence()?);
    let gate = kernel.halts(false)?;
    kernel.revocations()?;
    let provided = Provided::new(CONTRACT.as_bytes())?.handle("prove", &writer, prove);
    let server = Server::new(Parts {
        catalogue: Arc::clone(&base.catalogue),
        provided: vec![provided],
        verifier: None,
        gate: Some(gate),
        recorder: Some(writer),
    });
    Ok(server?)
}

/// Runs k09 with settings that point to the stand-ins, except for the given ones, while the test
/// looks at it.
async fn watch(
    kernel: &LocalKernel,
    changes: &[(&'static str, &str)],
    look: impl AsyncFnOnce(),
) -> Result<(), Cause> {
    let standard = [
        ("INSTALLATION", "test"),
        ("PROFILE", "development"),
        ("K02_ADDRESS", kernel.revoked.address()),
        ("K13_ADDRESS", kernel.chain.address()),
        ("K14_ADDRESS", kernel.halts.address()),
    ];
    let values = changes.iter().chain(&standard);
    let values = values.map(|(name, value)| (*name, (*value).to_owned()));
    let values: Vec<(&'static str, String)> = values.collect();
    let settings = Settings::new("k09", move |name| {
        let name = name.strip_prefix("MYCELVION_K09_")?;
        let found = values.iter().find(|(other, _)| *other == name);
        found.map(|(_, value)| value.into())
    });
    let catalogue = generated_catalogue("k09").leak().as_bytes();
    let build = async |base: &mut Base| connect(base);
    let authority = Arc::clone(kernel.installation.authority());
    let unit = Component::new("k09", "1.0.0", catalogue, build).enrolled_by(move |name| {
        let authority = Arc::clone(&authority);
        Box::pin(async move { authority.identity(name.component()).await })
    });
    let stop = CancellationToken::new();
    let looking = async {
        look().await;
        stop.cancel();
    };
    let (ended, ()) = join!(run(unit, settings, stop.clone()), looking);
    ended
}

/// Returns an address on which nobody listens.
async fn free() -> String {
    let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
    listener.local_addr().unwrap().to_string()
}

/// Asks until the error of the answer has an origin; an empty one means success.
async fn eventually(calls: &Client, expected: &str) {
    let call = Call::start("operations");
    let mut last = String::new();
    for _ in 0..500 {
        let answer = calls.call::<Value>(&call, "prove", Input::new()).await;
        last = answer.map_or_else(|problem| problem.origin().code, |_| String::new());
        if last == expected {
            return;
        }
        sleep(Duration::from_millis(20)).await;
    }
    panic!("the call gets {last:?}, expected {expected:?}");
}

#[tokio::test]
async fn a_unit_works_only_with_evidence_and_without_a_halt() {
    let kernel = LocalKernel::start().await.unwrap();
    let address = free().await;
    let url = format!("https://{address}");
    let provider = Provider::new("k09", &url, CONTRACT.as_bytes()).unwrap();
    let calls = kernel.installation.client("k05", provider).await.unwrap();
    let changes = [
        ("LISTEN", address.as_str()),
        ("HEALTH_LISTEN", "127.0.0.1:0"),
    ];
    let ended = watch(&kernel, &changes, async || {
        eventually(&calls, "").await;
        let entries = kernel.chain.entries(KIND);
        assert_eq!(entries[0].source, "k09");
        kernel.chain.fail(Some("halted.provider"));
        eventually(&calls, "k13.halted.provider").await;
        kernel.chain.fail(None);
        kernel.halts.set(&[(Scope::Installation, "")]);
        eventually(&calls, "k09.halted.halt").await;
    });
    ended.await.unwrap();
}

/// Asks for the readiness until the answer holds a text.
async fn report(address: &str, wanted: &str) -> String {
    for _ in 0..500 {
        let mut answer = String::new();
        if let Ok(mut stream) = TcpStream::connect(address).await {
            let request = b"GET /readyz HTTP/1.1\r\nhost: unit\r\nconnection: close\r\n\r\n";
            stream.write_all(request).await.unwrap();
            stream.read_to_string(&mut answer).await.unwrap();
        }
        if answer.contains(wanted) {
            return answer;
        }
        sleep(Duration::from_millis(20)).await;
    }
    panic!("the unit never reported {wanted}");
}

#[tokio::test]
async fn a_unit_is_not_ready_without_a_halt_state() {
    let kernel = LocalKernel::start().await.unwrap();
    kernel.halts.silence();
    let address = free().await;
    let changes = [
        ("LISTEN", "127.0.0.1:0"),
        ("HEALTH_LISTEN", address.as_str()),
    ];
    let ended = watch(&kernel, &changes, async || {
        let report = report(&address, "no halt state from k14 yet").await;
        assert!(report.starts_with("HTTP/1.1 503"), "{report}");
        let missing = r#"{"component":"k14","code":"k09.halted.halt_state"}"#;
        assert!(report.contains(missing), "{report}");
    });
    ended.await.unwrap();
}

#[tokio::test]
async fn a_missing_address_ends_the_start() {
    let kernel = LocalKernel::start().await.unwrap();
    let changes = [
        ("LISTEN", "127.0.0.1:0"),
        ("HEALTH_LISTEN", "127.0.0.1:0"),
        ("K13_ADDRESS", ""),
        ("K14_ADDRESS", "http://k14"),
    ];
    let ended = watch(&kernel, &changes, async || {}).await;
    let reason = with_causes(ended.unwrap_err().as_ref());
    for fault in [
        "K13_ADDRESS is not set",
        "K14_ADDRESS is not an https address",
    ] {
        assert!(reason.contains(fault), "{reason}");
    }
}

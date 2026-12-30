//! Writing evidence to a stand-in that checks every entry as K13 does.

use std::sync::Arc;

use mycelvion_callctx::Call;
use mycelvion_contract::Problem;
use mycelvion_service::local_installation::catalogue;
use mycelvion_service::{Input, Parts, Provided, Server};
use mycelvion_trust::evidence::{self, Entry, Writer};
use mycelvion_trust::halt;
use mycelvion_trust::local_kernel::{LocalKernel, parts};
use serde_json::{Value, json};

use crate::HALTS;

const KIND: &str = "k18.journal.section";

/// Returns the evidence writer of a component.
async fn writer(kernel: &LocalKernel, component: &str) -> Writer {
    let provider = evidence::provider(kernel.chain.address()).unwrap();
    let calls = kernel.installation.client(component, provider).await;
    Writer::new(component, calls.unwrap(), catalogue(component).unwrap()).unwrap()
}

/// Returns an entry about a section of K18's journal.
fn section(last: u32) -> Entry {
    let fields = json!({"instance": "k18-1", "from": 1, "to": last});
    Entry::new(KIND, fields)
}

/// Returns the code of a problem and that of its origin.
fn codes(problem: &Problem) -> (String, String) {
    (problem.code().to_owned(), problem.origin().code)
}

#[tokio::test]
async fn an_entry_names_its_source_and_run() {
    let kernel = LocalKernel::start().await.unwrap();
    let (writer, call) = (writer(&kernel, "k18").await, Call::start("operations"));
    let first = writer.write(&call, section(7)).await.unwrap();
    let second = writer.write(&call, section(7)).await.unwrap();
    assert_ne!(first, second, "a new entry has the place of another one");
    let entries = kernel.chain.entries(KIND);
    assert_eq!(entries.len(), 2);
    assert_eq!(entries[0].source, "k18");
    assert_eq!(entries[0].purpose, "operations");
    assert_eq!(entries[0].run, call.run.as_str());
    assert_eq!(entries[0].fields["to"], 7);
}

#[tokio::test]
async fn the_same_name_is_the_same_entry() {
    let kernel = LocalKernel::start().await.unwrap();
    let (writer, call) = (writer(&kernel, "k18").await, Call::start("operations"));
    let named = |last| section(last).named("section-1");
    let first = writer.write(&call, named(7)).await.unwrap();
    let again = writer.write(&call, named(7)).await.unwrap();
    assert_eq!(first, again);
    let other = writer.write(&call, named(8)).await.unwrap_err();
    let expected = ("k18.internal.unexpected", "k13.conflict.idempotency");
    assert_eq!(
        codes(&other),
        (expected.0.to_owned(), expected.1.to_owned())
    );
    assert_eq!(kernel.chain.entries(KIND).len(), 1);
}

#[tokio::test]
async fn a_defect_is_found_before_sending() {
    let kernel = LocalKernel::start().await.unwrap();
    let (writer, call) = (writer(&kernel, "k18").await, Call::start("operations"));
    for (kind, fields) in [
        ("k18.unknown", json!({})),
        ("k13.checkpoint", json!({})),
        (KIND, json!({"question": "x"})),
        (KIND, json!({"instance": "a name with spaces"})),
        (KIND, json!([])),
    ] {
        let defect = writer.write(&call, Entry::new(kind, fields)).await;
        let (code, origin) = codes(&defect.unwrap_err());
        assert_eq!(code, "k18.internal.unexpected", "{kind}");
        assert_eq!(origin, code, "{kind} was sent");
    }
}

#[tokio::test]
async fn without_a_confirmation_the_component_halts() {
    let kernel = LocalKernel::start().await.unwrap();
    let (writer, call) = (writer(&kernel, "k18").await, Call::start("operations"));
    for reason in ["halted.provider", "forbidden.denied"] {
        kernel.chain.fail(Some(reason));
        let halted = writer.write(&call, section(7)).await.unwrap_err();
        let expected = ("k18.halted.evidence".to_owned(), format!("k13.{reason}"));
        assert_eq!(codes(&halted), expected);
    }
    kernel.chain.fail(None);
    writer.write(&call, section(7)).await.unwrap();
}

/// Asks K14 for its state as a component that is not among its consumers, and returns the answer.
async fn ask(kernel: &LocalKernel, address: &str) -> Problem {
    let provider = halt::provider(address).unwrap();
    let calls = kernel.installation.client("k13", provider).await.unwrap();
    let call = Call::start("operations");
    let state = calls.call::<Value>(&call, "getState", Input::new()).await;
    state.unwrap_err()
}

#[tokio::test]
async fn a_refusal_is_written_before_it_leaves() {
    let kernel = LocalKernel::start().await.unwrap();
    let recorder = writer(&kernel, "k14").await;
    let provided = Provided::new(HALTS).unwrap();
    let server = Server::new(Parts {
        recorder: Some(Arc::new(recorder)),
        ..parts("k14", provided).unwrap()
    });
    let server = server.unwrap();
    let address = kernel.installation.serve("k14", server).await.unwrap();
    let problem = ask(&kernel, &address).await;
    let refused = problem.received().unwrap();
    assert_eq!(refused.code(), "k14.forbidden.edge");
    assert!(refused.evidence().is_some());
    let entries = kernel.chain.entries("system.refused");
    let expected = json!({
        "operation": "getState", "caller": "k13", "code": "k14.forbidden.edge"});
    assert_eq!(entries.len(), 1);
    assert_eq!(entries[0].source, "k14");
    assert_eq!(entries[0].fields, expected);
    kernel.chain.fail(Some("halted.provider"));
    let problem = ask(&kernel, &address).await;
    let halted = problem.received().unwrap();
    assert_eq!(halted.code(), "k14.halted.evidence");
}

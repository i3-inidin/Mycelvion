//! The start, the health and the end of a unit.

mod entrances;
mod reception;
#[cfg(feature = "local-installation")]
mod reports;
mod waiting;
mod watched;

use std::cell::Cell;
use std::future::{Ready, ready};
use std::sync::{Arc, Mutex};

use http::StatusCode;
use mycelvion_callctx::local_issuer::LocalIssuer;
use mycelvion_callctx::{Call, Verifier};
use mycelvion_contract::{Catalogue, Cause, with_causes};
use mycelvion_identity::local_ca::LocalAuthority;
use mycelvion_identity::{Identity, Name, Refusal};
use serde_json::{Value, json};
use tokio::sync::Notify;
use tracing::{subscriber, warn};

use super::log::lines;
use super::{Base, Component, health};
use crate::{Answer, Client, Input, Outcome, Parts, Provided, Provider, Request, Server};
use watched::{Log, refusal, watch};

const CONTRACT: &[u8] = include_bytes!("../../tests/service/data/k09.test.v1.json");

/// Returns the shared error codes as the catalogue of a component.
fn catalogue(component: &str) -> String {
    let shared = include_str!("../generated/errors.reasons.v1.json");
    shared.replacen("errors.reasons.v1", &format!("{component}.errors.v1"), 1)
}

/// Answers with a fixed note.
fn hello(_: Arc<()>, _: Request) -> Ready<Outcome> {
    ready(Ok(Answer::json(StatusCode::OK, &json!({"text": "hello"}))))
}

fn server(base: &Base) -> Result<Server, Cause> {
    let issuer = Arc::new(LocalIssuer::new()?);
    let (keys, cutoffs) = (Arc::clone(&issuer), Arc::clone(&issuer));
    let provided = Provided::new(CONTRACT)?;
    let server = Server::new(Parts {
        catalogue: Arc::clone(&base.catalogue),
        provided: vec![provided.handle("readNote", &Arc::new(()), hello)],
        verifier: Some(Verifier::new("https://k02.test", "k09", keys, cutoffs)?),
        gate: None,
        recorder: None,
    });
    Ok(server?)
}

fn authority() -> Arc<LocalAuthority> {
    LocalAuthority::new("test", "https://k22.test").unwrap()
}

/// Returns a unit that is enrolled at a test authority.
fn component<B>(authority: &Arc<LocalAuthority>, build: B) -> Component<B>
where
    B: AsyncFnOnce(&mut Base) -> Result<Server, Cause>,
{
    let authority = Arc::clone(authority);
    let catalogue = catalogue("k09").leak().as_bytes();
    Component::new("k09", "1.2.3", catalogue, build).enrolled_by(move |name| {
        let authority = Arc::clone(&authority);
        Box::pin(async move { authority.identity(name.component()).await })
    })
}

/// Returns the client with which another component calls the unit behind an address.
async fn client(
    authority: &Arc<LocalAuthority>,
    caller: &str,
    address: &str,
    contract: &[u8],
) -> Client {
    let identity = authority.identity(caller).await.unwrap();
    let provider = Provider::new("k09", &format!("https://{address}"), contract);
    let number = identity.name().number();
    let own = Catalogue::load(number, catalogue(number).as_bytes());
    Client::new(
        provider.unwrap(),
        identity.transport("k09").unwrap(),
        Arc::new(own.unwrap()),
    )
}

/// Calls the unit behind an address as k05.
async fn read(authority: &Arc<LocalAuthority>, address: &str) -> Value {
    let client = client(authority, "k05", address, CONTRACT).await;
    let (call, input) = (Call::start("operations"), Input::new().path("note", "1"));
    client.call(&call, "readNote", input).await.unwrap()
}

#[tokio::test]
async fn a_unit_serves_and_ends_in_order() {
    let authority = authority();
    let kept = Cell::new(Log::default());
    let unit = component(&authority, async |base: &mut Base| server(base));
    let ended = watch(unit, async |log: &Log| {
        let report = log.report(r#""ready":true"#).await;
        assert_eq!(report["component"], "k09");
        assert_eq!(report["version"], "1.2.3");
        log.probe().await.unwrap();
        let note = read(&authority, &log.address("ready").await).await;
        assert_eq!(note["text"], "hello");
        kept.set(log.clone());
    });
    ended.await.unwrap();
    let ended = kept.take().probe().await;
    assert!(ended.is_err(), "an ended unit is healthy");
}

#[tokio::test]
async fn a_notice_does_not_end_readiness() {
    let is_reachable = Arc::new(Mutex::new(true));
    let database = Arc::clone(&is_reachable);
    let unit = component(&authority(), async move |base: &mut Base| {
        let notice = || Some("not connected".to_owned());
        base.health.add_notice("events", notice);
        let check = move || (!*database.lock().unwrap()).then(|| "not reachable".to_owned());
        base.health.add("database", check);
        server(base)
    });
    let ended = watch(unit, async |log: &Log| {
        let report = log.report(r#""ready":true"#).await;
        let nobody = "telemetry: no collector is set (K15_COLLECTOR_ADDRESS)";
        assert_eq!(report["notices"], json!([nobody, "events: not connected"]));
        *is_reachable.lock().unwrap() = false;
        let report = log.report(r#""ready":false"#).await;
        assert_eq!(report["reasons"], json!(["database: not reachable"]));
        assert!(report.get("waits_for").is_none(), "{report}");
        let refused = log.probe().await.unwrap_err().to_string();
        assert!(refused.starts_with("not ready: {"), "{refused}");
    });
    ended.await.unwrap();
}

#[tokio::test]
async fn a_unit_waits_for_a_missing_component_and_says_so() {
    let (authority, is_there) = (authority(), Arc::new(Mutex::new(false)));
    let unit = component(&authority, async |base: &mut Base| server(base));
    let answers = Arc::clone(&is_there);
    let unit = unit.enrolled_by(move |name| {
        let authority = Arc::clone(&authority);
        let refusal = (!*answers.lock().unwrap()).then(|| "connection refused".to_owned());
        Box::pin(async move {
            match refusal {
                Some(reason) => Err(Refusal::Unreachable(reason)),
                None => authority.identity(name.component()).await,
            }
        })
    });
    let ended = watch(unit, async |log: &Log| {
        let report = log.report("starting k22").await;
        assert_eq!(report["ready"], false);
        assert!(log.probe().await.is_err(), "a waiting unit is healthy");
        *is_there.lock().unwrap() = true;
        log.report(r#""ready":true"#).await;
    });
    ended.await.unwrap();
}

#[tokio::test]
async fn a_refused_start_ends_at_once() {
    let authority = authority();
    let unknown = component(&authority, async |base: &mut Base| server(base));
    let unknown = unknown.enrolled_by(|_| {
        let refusal = Refusal::Authority("unknown credential".to_owned());
        Box::pin(ready::<Result<Identity, _>>(Err(refusal)))
    });
    let unknown = refusal(unknown).await;
    let expected = "k22 is needed to start: ";
    assert!(unknown.starts_with(expected), "{unknown}");
    let without = component(&authority, async |base: &mut Base| {
        base.settings.text("SOMETHING");
        Err("the build went on with an empty setting".into())
    });
    let expected = "start k09: MYCELVION_K09_SOMETHING is not set";
    assert_eq!(refusal(without).await, expected);
    let broken = component(&authority, async |_: &mut Base| Err("no database".into()));
    assert_eq!(refusal(broken).await, "start k09: no database");
}

/// Gives a unit a part that ends as soon as it is told to.
fn with_part(base: &mut Base, broken: Arc<Notify>, panics: bool) -> Result<Server, Cause> {
    base.run("forwarder", async move {
        broken.notified().await;
        assert!(!panics, "as the test wants it");
        "lost its queue".into()
    });
    server(base)
}

#[tokio::test]
async fn a_unit_ends_when_one_of_its_parts_ends() {
    let broken = Arc::new(Notify::new());
    for (panics, expected) in [(false, "lost its queue"), (true, "it panicked")] {
        let told = Arc::clone(&broken);
        let build = async move |base: &mut Base| with_part(base, told, panics);
        let ended = watch(component(&authority(), build), async |log: &Log| {
            log.report(r#""ready":true"#).await;
            broken.notify_one();
            log.end().await;
        });
        let reason = with_causes(ended.await.unwrap_err().as_ref());
        let expected = format!("a part of the unit ended: forwarder: {expected}");
        assert_eq!(reason, expected);
    }
}

#[tokio::test]
async fn health_stays_on_the_loopback_interface() {
    for address in ["0.0.0.0:0", "192.0.2.1:80", "localhost:0", "8081", ":8081"] {
        assert!(health::open(Some(address)).await.is_err(), "{address}");
    }
    health::open(Some("127.0.0.1:0")).await.unwrap();
}

/// Returns the line that a part of a unit logs.
fn logged(event: impl FnOnce()) -> Value {
    let log = Log::default();
    let writer = log.clone();
    let lines = lines("k09", "1.2.3", move || writer.clone()).unwrap();
    subscriber::with_default(lines, event);
    let [line]: [Value; 1] = log.lines().try_into().unwrap();
    line
}

#[test]
fn a_log_line_is_one_object_in_a_fixed_form() {
    let line = logged(|| warn!(status = 403_u16, run = "a \"b\"\n", "request answered"));
    assert!(line["time"].as_str().unwrap().starts_with('2'), "{line}");
    assert_eq!(line["level"], "WARN");
    assert_eq!(line["msg"], "request answered");
    assert_eq!(line["component"], "k09");
    assert_eq!(line["version"], "1.2.3");
    assert_eq!(line["status"], 403);
    assert_eq!(line["run"], "a \"b\"\n");
}

#[test]
fn a_log_line_keeps_to_the_list_and_names_nobody() {
    let error = "nobody like p-01hv5w7q3k8y2m4n6r9t0b1c2d, ask jo.doe@example.org";
    let log = || warn!(question = "private", answer = 42, error, "request answered");
    let line = logged(log);
    assert_eq!(line["error"], "nobody like [person], ask [person]");
    assert_eq!(line["left_out"], "question,answer");
    let is_silent = line.get("question").is_none() && line.get("answer").is_none();
    assert!(is_silent, "{line}");
    let line = logged(|| warn!(error = "é".repeat(5000), "request answered"));
    let error = line["error"].as_str().unwrap();
    assert_eq!(
        error.chars().count(),
        4097,
        "a text of 10 KB was not shortened"
    );
}

#[test]
fn a_unit_has_the_number_of_its_component() {
    let build = async |base: &mut Base| server(base);
    let unit = Component::new("k09-connector-graph", "1", CONTRACT, build);
    assert_eq!(unit.number(), "k09");
    let name = Name::new("test", unit.workload).unwrap();
    assert_eq!(name.component(), "k09-connector-graph");
}

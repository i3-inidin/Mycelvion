//! What other components learn from a unit that does not work yet, and who may ask.

use std::sync::{Arc, Mutex};

use http::Uri;
use http_body_util::BodyExt;
use mycelvion_callctx::Call;
use mycelvion_contract::{Cause, Problem};
use mycelvion_identity::local_ca::LocalAuthority;
use mycelvion_wire::Timestamp;
use serde::Deserialize;
use serde_json::Value;

use super::watched::{Log, watch};
use super::{CONTRACT, authority, client, component, server};
use crate::unit::reception;
use crate::{Base, Input, Server};

/// The health of a unit as its callers read it.
#[derive(Debug, Deserialize)]
struct Health {
    ready: bool,
    since: Timestamp,
    #[serde(default)]
    waits_for: Vec<Missing>,
}

#[derive(Debug, PartialEq, Eq, Deserialize)]
struct Missing {
    component: String,
    code: String,
}

/// Asks the unit behind an address for its health, and returns the code of its refusal instead.
async fn health(
    authority: &Arc<LocalAuthority>,
    caller: &str,
    address: &str,
) -> Result<Health, String> {
    let client = client(authority, caller, address, reception::CONTRACT).await;
    let call = Call::start("system.component-state");
    let answer = client.call(&call, "getUnitHealth", Input::new()).await;
    answer.map_err(|problem| problem.origin().code)
}

/// Builds a component that waits for its database until the database is there.
async fn late(base: &mut Base, there: &Mutex<bool>) -> Result<Server, Cause> {
    let waited = base.wait_for("database", async || {
        if *there.lock().unwrap() {
            return Ok(());
        }
        let problem = base.catalogue.problem("unavailable.provider");
        Err(problem.with_provider("k18-database").into())
    });
    waited.await?;
    server(base)
}

#[tokio::test]
async fn a_unit_says_whom_it_waits_for_at_its_start() {
    let (authority, there) = (authority(), Mutex::new(false));
    let unit = component(&authority, async |base: &mut Base| late(base, &there).await);
    let ended = watch(unit, async |log: &Log| {
        log.report("starting database").await;
        let address = log.address("answering other components").await;
        let waiting = health(&authority, "k18-installer", &address).await;
        let waiting = waiting.unwrap();
        let missing = Missing {
            component: "k18-database".to_owned(),
            code: "k09.unavailable.provider".to_owned(),
        };
        assert!(!waiting.ready);
        assert_eq!(waiting.waits_for, [missing]);
        *there.lock().unwrap() = true;
        log.report(r#""ready":true"#).await;
        let working = health(&authority, "k15-anomaly", &address).await;
        let working = working.unwrap();
        assert!(working.ready && working.waits_for.is_empty(), "{working:?}");
        assert!(working.since > waiting.since, "{working:?}, {waiting:?}");
    });
    ended.await.unwrap();
}

#[tokio::test]
async fn nobody_gets_through_before_the_component_is_there() {
    let (authority, there) = (authority(), Mutex::new(false));
    let unit = component(&authority, async |base: &mut Base| late(base, &there).await);
    let ended = watch(unit, async |log: &Log| {
        let address = log.address("answering other components").await;
        let calls = client(&authority, "k05", &address, CONTRACT).await;
        let (call, input) = (Call::start("operations"), Input::new().path("note", "1"));
        let early = calls.call::<Value>(&call, "readNote", input).await;
        let early = early.unwrap_err();
        assert_eq!(early.origin().code, "k09.unavailable.starting");
        let stranger = authority.stranger("k09").await.unwrap();
        let open: Uri = format!("https://{address}/v1/open").parse().unwrap();
        let early = stranger.get(open.clone()).await;
        assert!(early.is_err(), "somebody without a certificate got in");
        *there.lock().unwrap() = true;
        log.report(r#""ready":true"#).await;
        let (head, body) = stranger.get(open).await.unwrap().into_parts();
        let body = body.collect().await.unwrap().to_bytes();
        let answer = Problem::read(head.status, &head.headers, &body).unwrap();
        assert_eq!(answer.code(), "k09.unavailable.not_built");
    });
    ended.await.unwrap();
}

#[tokio::test]
async fn only_installer_and_monitoring_learn_the_health() {
    let authority = authority();
    let unit = component(&authority, async |base: &mut Base| server(base));
    let ended = watch(unit, async |log: &Log| {
        let address = log.address("ready").await;
        for caller in ["k05", "k09", "k18"] {
            let refused = health(&authority, caller, &address).await;
            assert_eq!(refused.unwrap_err(), "k09.forbidden.edge", "{caller}");
        }
    });
    ended.await.unwrap();
}

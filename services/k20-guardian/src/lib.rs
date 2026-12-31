//! A guardian of K20: the last barrier before one tool. It can only block (K20 LLD). Here is only
//! what connects its parts.

pub mod adapters;
pub mod api;
pub mod config;
pub mod domain;

use std::sync::Arc;
use std::time::Duration;

use mycelvion_contract::Cause;
use mycelvion_events::Outbox;
use mycelvion_service::{Base, Component, Name, Parts, Server};
use mycelvion_store::Database;
use mycelvion_trust::Kernel;
use mycelvion_trust::evidence::Writer;
use mycelvion_trust::keys::Keys;
use mycelvion_wire::Timestamp;
use tracing::{info, warn};

use crate::adapters::blocks::{self, Announcer};
use crate::adapters::chain::Chain;
use crate::adapters::ledger::{self, TokenStates};
use crate::adapters::memory::{AWAY, STEPS, UsedTokens};
use crate::adapters::recipients::HiddenRecipients;
use crate::adapters::rulebook::{self, Rulebook};
use crate::adapters::tool::{Connector, Destination};
use crate::api::proxy::{Proxy, Senders};
use crate::config::{Config, Document, Rest};
use crate::domain::detect::Detector;
use crate::domain::guard::{Guard, Knowledge, Ports};
use crate::domain::limits::{Allowance, Domains};
use crate::domain::receipt::Receipts;
use crate::domain::token::{Tokens, Tool};

/// The version of the program; the build of the image sets it.
const VERSION: &str = match option_env!("MYCELVION_VERSION") {
    Some(version) => version,
    None => "development",
};

/// Describes the unit. It has the number of the component, because it answers its main contract.
#[must_use]
pub fn component() -> Component<impl AsyncFnOnce(&mut Base) -> Result<Server, Cause>> {
    Component::new("k20", VERSION, api::ERRORS, build)
}

/// Connects the unit.
async fn build(base: &mut Base) -> Result<Server, Cause> {
    let config = Config::read(&mut base.settings);
    let mut kernel = Kernel::new(base);
    let (evidence, halts) = (Arc::new(kernel.evidence()?), kernel.halts(true)?);
    let keys = kernel.keys()?;
    let outbox = Outbox::new(base, blocks::CONTRACT)?;
    base.settings.check()?;
    let document = Document::read(&config.document)?;
    let (tool, routes) = (document.tool.id.as_str(), document.rest.routes.len());
    info!(tool, routes, "the guardian knows its tool");
    let types = document.without_limits();
    if !types.is_empty() {
        warn!(
            ?types,
            "no limits for recipients apply to these action types"
        );
    }

    let tokens = base.client(ledger::provider(&config.ledger)?)?;
    let database = Database::start(base, config.database, &STEPS, AWAY).await?;
    let ports = Ports {
        halts: halts.clone(),
        keys: keys.clone(),
        ledger: Arc::new(TokenStates::new(tokens)),
        prohibitions: prohibitions(base, &config.rulebook, keys.clone(), &document).await?,
        recipients: recipients(base, Arc::clone(&database), keys),
        memory: memory(base, Arc::clone(&database), document.limits.hours),
        way: Arc::new(connector(base, &document.rest)?),
        evidence: Arc::new(Chain::new(evidence.clone(), base.name.component())),
        blocks: announcer(base, database, outbox, document.tool.clone())?,
    };
    let proxy = proxy(base, document, ports, evidence.clone())?;
    base.listen(&config.listen, Arc::new(proxy)).await?;
    let server = Server::new(Parts {
        catalogue: Arc::clone(&base.catalogue),
        provided: vec![api::provided()?],
        // Every operation is for components, which come with a certificate and without a token.
        verifier: None,
        gate: Some(halts),
        recorder: Some(evidence),
    });
    Ok(server?)
}

/// Follows the prohibitions of K11. The unit starts without them, but it is not ready then.
async fn prohibitions(
    base: &Base,
    address: &str,
    keys: Arc<Keys>,
    document: &Document,
) -> Result<Arc<Rulebook>, Cause> {
    let calls = base.client(rulebook::provider(address)?)?;
    let detector = Detector::new(document.domains.iter().cloned());
    let rulebook = Rulebook::new(calls, keys, detector, Arc::clone(&base.catalogue));
    let rulebook = Arc::new(rulebook);
    let pause = rulebook.renew().await;
    base.run("prohibitions", Arc::clone(&rulebook).follow(pause));
    let (known, noted) = (Arc::clone(&rulebook), Arc::clone(&rulebook));
    base.health.add("prohibitions", move || known.outdated());
    base.health
        .add_notice("prohibitions", move || noted.notice());
    Ok(rulebook)
}

/// Prepares the key with which recipients are hidden. The first request that needs it opens it.
fn recipients(base: &Base, database: Arc<Database>, keys: Arc<Keys>) -> Arc<HiddenRecipients> {
    let catalogue = Arc::clone(&base.catalogue);
    let recipients = Arc::new(HiddenRecipients::new(database, keys, catalogue));
    let watched = Arc::clone(&recipients);
    base.health
        .add_notice("recipients", move || watched.failure());
    recipients
}

/// Opens the memory of used tokens and of what counts for the limits.
fn memory(base: &Base, database: Arc<Database>, hours: i32) -> Arc<UsedTokens> {
    let catalogue = Arc::clone(&base.catalogue);
    let memory = Arc::new(UsedTokens::new(database, catalogue, hours));
    base.run("used tokens", Arc::clone(&memory).forget());
    let watched = Arc::clone(&memory);
    base.health
        .add_notice("used tokens", move || watched.failure());
    let watched = Arc::clone(&memory);
    base.health
        .add_notice("limits", move || watched.other_key());
    memory
}

/// Sends the events about blocks. The unit works without the event transport, and they wait in the
/// database then.
fn announcer(
    base: &Base,
    database: Arc<Database>,
    outbox: Outbox,
    tool: Tool,
) -> Result<Arc<Announcer>, Cause> {
    let (source, guardian) = (base.name.to_string(), base.name.component());
    let announcer = Announcer::new(Arc::clone(&database), source, guardian, tool)?;
    let announcer = Arc::new(announcer);
    base.run("blocks", Arc::clone(&announcer).follow());
    let watched = Arc::clone(&announcer);
    base.health.add_notice("blocks", move || watched.notice());
    outbox.start(base, database);
    Ok(announcer)
}

/// Prepares the way to the tool. Every connection that is not post-quantum throughout is counted
/// (guideline 7.6).
fn connector(base: &Base, rest: &Rest) -> Result<Connector, Cause> {
    let telemetry = &base.telemetry;
    let name = "tls.classical_handshakes";
    let handshakes = telemetry.counter(name, "{handshake}", &[Name::Kind]);
    let destination = Destination {
        address: &rest.address,
        trust_anchor: &rest.trust_anchor,
        classical_tls: rest.classical_tls,
    };
    let note = Box::new(move |part| handshakes.add(1, &[part]));
    Connector::new(destination, Arc::clone(&base.catalogue), note)
}

/// Puts the checks behind the listener for the requests to the tool.
fn proxy(
    base: &Base,
    document: Document,
    ports: Ports,
    evidence: Arc<Writer>,
) -> Result<Proxy, Cause> {
    let senders = Senders::new(&document)?;
    let translator = document.translator()?;
    let places: Vec<_> = translator.unchecked_places().into_iter().collect();
    if !places.is_empty() {
        let notice = format!("not compared with the target: {}", places.join(", "));
        warn!("{notice}");
        base.health
            .add_notice("places", move || Some(notice.clone()));
    }
    let own = Knowledge {
        translator,
        tokens: Tokens::new()?,
        receipts: Receipts::new()?,
        allowance: Allowance::new(document.limits, Domains::new(document.domains)),
        catalogue: Arc::clone(&base.catalogue),
        patience: Duration::from_secs(document.rest.answer_seconds),
        clock: Box::new(Timestamp::now),
        tool: document.tool,
    };
    Ok(Proxy::new(
        Guard::new(own, ports),
        senders,
        Arc::clone(&base.catalogue),
        base.accounts(Some(evidence)),
        base.telemetry.clone(),
    ))
}

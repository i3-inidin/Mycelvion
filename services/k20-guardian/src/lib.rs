//! A guardian of K20: the last barrier before one tool. It can only block (K20 LLD). Here is only
//! what connects its parts.

pub mod adapters;
pub mod api;
pub mod config;
pub mod domain;

use std::sync::Arc;
use std::time::Duration;

use mycelvion_contract::Cause;
use mycelvion_service::{Base, Component, Name, Parts, Server};
use mycelvion_trust::Kernel;
use mycelvion_trust::evidence::Writer;
use tracing::info;

use crate::adapters::chain::Chain;
use crate::adapters::ledger::{self, TokenStates};
use crate::adapters::not_built::NotBuilt;
use crate::adapters::tool::{Connector, Destination};
use crate::api::proxy::Proxy;
use crate::config::{Config, Document, Rest};
use crate::domain::guard::{Guard, Knowledge, Ports};
use crate::domain::receipt::Receipts;
use crate::domain::token::Tokens;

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
    base.settings.check()?;
    let document = Document::read(&config.document)?;
    let (tool, routes) = (document.tool.id.as_str(), document.rest.routes.len());
    info!(tool, routes, "the guardian knows its tool");

    let missing = Arc::new(NotBuilt::new(Arc::clone(&base.catalogue)));
    let tokens = base.client(ledger::provider(&config.ledger)?)?;
    let ports = Ports {
        halts: halts.clone(),
        keys,
        ledger: Arc::new(TokenStates::new(tokens)),
        prohibitions: missing.clone(),
        memory: missing,
        way: Arc::new(connector(base, &document.rest)?),
        evidence: Arc::new(Chain::new(evidence.clone(), base.name.component())),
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
    let own = Knowledge {
        translator: document.translator()?,
        tokens: Tokens::new()?,
        receipts: Receipts::new()?,
        catalogue: Arc::clone(&base.catalogue),
        patience: Duration::from_secs(document.rest.answer_seconds),
        tool: document.tool,
    };
    Ok(Proxy::new(
        Guard::new(own, ports),
        document.senders,
        Arc::clone(&base.catalogue),
        base.accounts(Some(evidence)),
    ))
}

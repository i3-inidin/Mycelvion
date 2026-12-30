//! A guardian of K20: the last barrier before one tool. It can only block (K20 LLD). Here is only
//! what connects its parts.

pub mod api;
pub mod config;
pub mod domain;

use std::sync::Arc;

use mycelvion_contract::Cause;
use mycelvion_service::{Base, Component, Parts, Server};
use mycelvion_trust::Kernel;
use tracing::info;

use crate::config::{Config, Document};

/// The version of the program; the build of the image sets it.
const VERSION: &str = match option_env!("MYCELVION_VERSION") {
    Some(version) => version,
    None => "development",
};

/// Describes the unit. It has the number of the component, because it answers its main contract.
#[must_use]
pub fn component() -> Component<impl AsyncFnOnce(&mut Base) -> Result<Server, Cause>> {
    Component::new("k20", VERSION, api::ERRORS, async |base: &mut Base| {
        build(base)
    })
}

/// Connects the unit.
fn build(base: &mut Base) -> Result<Server, Cause> {
    let config = Config::read(&mut base.settings);
    let mut kernel = Kernel::new(base);
    let (evidence, halts) = (kernel.evidence()?, kernel.halts(true)?);
    base.settings.check()?;
    let document = Document::read(&config.document)?;
    // Nothing is forwarded yet, but a document that contradicts itself has to show at once.
    document.translator()?;
    let (tool, routes) = (document.tool.id.as_str(), document.rest.routes.len());
    info!(tool, routes, "the guardian knows its tool");
    let server = Server::new(Parts {
        catalogue: Arc::clone(&base.catalogue),
        provided: vec![api::provided()?],
        // Every operation is for components, which come with a certificate and without a token.
        verifier: None,
        gate: Some(halts),
        recorder: Some(Arc::new(evidence)),
    });
    Ok(server?)
}

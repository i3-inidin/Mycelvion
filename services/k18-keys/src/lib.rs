//! The key service of K18: the only way to the keys of an installation (K18 LLD, sections 1 to 4).
//! Here is only what connects its parts.

pub mod api;
pub mod domain;

use std::sync::Arc;

use mycelvion_callctx::{Pending, TokenKeys, Verifier};
use mycelvion_contract::Cause;
use mycelvion_jose_pq::KeySet;
use mycelvion_service::{Base, Component, Parts, Server};
use mycelvion_trust::Kernel;

/// The version of the program; the build of the image sets it.
const VERSION: &str = match option_env!("MYCELVION_VERSION") {
    Some(version) => version,
    None => "development",
};

/// Describes the unit. It carries the number of the component, because it answers its main contract.
#[must_use]
pub fn component() -> Component<impl AsyncFnOnce(&mut Base) -> Result<Server, Cause>> {
    Component::new("k18", VERSION, api::ERRORS, build)
}

/// Connects the unit.
async fn build(base: &mut Base) -> Result<Server, Cause> {
    let issuer = base.settings.text("ISSUER");
    let cutoffs = Kernel::new(base).revocations()?;
    let verifier = Verifier::new(&issuer, base.name.number(), Arc::new(NoKeys), cutoffs)?;
    let server = Server::new(Parts {
        catalogue: Arc::clone(&base.catalogue),
        provided: vec![api::provided()?],
        verifier: Some(verifier),
        gate: None,
        recorder: None,
    });
    Ok(server?)
}

/// The verification keys of access tokens are keys of this unit, and it has none yet. So a token can
/// be neither accepted nor refused.
struct NoKeys;

impl TokenKeys for NoKeys {
    fn token_keys(&self) -> Pending<'_, Result<KeySet, Cause>> {
        Box::pin(async { Err("k18 has no keys yet".into()) })
    }
}

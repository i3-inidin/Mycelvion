//! The installation the tests run in, with the contract of the component under test.

use std::sync::Arc;

use mycelvion_callctx::Verifier;
use mycelvion_callctx::local_issuer::LocalIssuer;
use mycelvion_contract::Catalogue;
use mycelvion_service::local_installation;

/// The contract of the component under test.
pub const CONTRACT: &[u8] = include_bytes!("data/k09.test.v1.json");

/// The issuer of access tokens.
pub const ISSUER: &str = "https://k02.test";

/// Returns the shared error codes as the catalogue of a component.
pub fn catalogue(component: &str) -> Arc<Catalogue> {
    local_installation::catalogue(component).unwrap()
}

/// Returns a verifier of k09 for the tokens of an issuer.
pub fn verifier(issuer: &Arc<LocalIssuer>) -> Verifier {
    let (keys, cutoffs) = (Arc::clone(issuer), Arc::clone(issuer));
    Verifier::new(ISSUER, "k09", keys, cutoffs).unwrap()
}

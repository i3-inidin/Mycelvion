//! The contract `k18.key-service.v1` and the operations behind it.

mod confirming;
mod destructions;
mod keys;
mod publishing;
mod refusals;
mod signing;
mod wrapping;

use std::future::ready;
use std::sync::Arc;

use base64::Engine;
use base64::engine::general_purpose::{STANDARD, URL_SAFE_NO_PAD};
use mycelvion_contract::{Catalogue, Problem, Unusable};
use mycelvion_service::{Provided, Request};
use serde::de::DeserializeOwned;

use crate::domain::Refusal;
use crate::domain::facade::Facade;

pub use refusals::Refusals;

/// The generated contract.
pub const CONTRACT: &[u8] = include_bytes!("api/generated/k18.key-service.v1.json");

/// The generated error catalogue.
pub const ERRORS: &[u8] = include_bytes!("api/generated/k18.errors.v1.json");

/// The generated key rules, which every use of a key is checked with.
pub const RULES: &[u8] = include_bytes!("api/generated/k18.key-rules.v1.json");

/// The facade as callers see it over HTTP.
pub struct Api {
    facade: Arc<Facade>,
    catalogue: Arc<Catalogue>,
}

impl Api {
    /// Answers for a facade with the errors of a catalogue.
    #[must_use]
    pub fn new(facade: Arc<Facade>, catalogue: Arc<Catalogue>) -> Self {
        Self { facade, catalogue }
    }

    /// Reads a body that fits the contract. If it cannot be read then, program and contract do not
    /// fit together.
    fn read<T: DeserializeOwned>(&self, request: &Request) -> Result<T, Problem> {
        let body = request.read();
        body.map_err(|error| self.catalogue.unexpected(error))
    }

    /// Turns a refusal into the problem the caller gets.
    fn told<T>(&self, done: Result<T, Refusal>) -> Result<T, Problem> {
        done.map_err(|refusal| problem(&self.catalogue, refusal))
    }
}

/// Returns the contract with the handlers of its operations.
///
/// # Errors
///
/// Returns [`Unusable`] when the generated contract cannot be read.
pub fn provided(api: &Arc<Api>) -> Result<Provided, Unusable> {
    let provided = Provided::new(CONTRACT)?
        .handle("sign", api, signing::sign)
        .handle("wrap", api, wrapping::wrap)
        .handle("unwrap", api, wrapping::unwrap)
        .handle("createKey", api, keys::create)
        .handle("getKey", api, keys::describe)
        .handle("rotateKey", api, keys::rotate)
        .handle("destroy", api, destructions::destroy)
        .handle("getDestructionCertificate", api, destructions::certificate)
        .handle("health", api, |api, _| ready(Ok(publishing::health(&api))))
        .handle("jwksForPurpose", api, publishing::keys_of_purpose)
        .handle("jwksAll", api, publishing::all_keys)
        .handle("getLockedKeys", api, confirming::locked_keys)
        .handle("confirmSignatures", api, confirming::confirm);
    Ok(provided)
}

/// Turns a refusal into the problem the caller gets. The reason goes to the log only, except for a
/// request that contradicts itself.
#[must_use]
pub fn problem(catalogue: &Catalogue, refusal: Refusal) -> Problem {
    match refusal {
        Refusal::Problem(problem) => problem,
        Refusal::Invalid(text) => catalogue.problem("invalid.request").with_detail(text),
        other => {
            let problem = catalogue.problem(other.code());
            problem.because(other)
        }
    }
}

/// Reads a value in Base64, as the contract writes data keys.
fn from_base64(text: &str, fault: &'static str) -> Result<Vec<u8>, Refusal> {
    STANDARD.decode(text).map_err(|_| Refusal::Invalid(fault))
}

/// Reads a value in Base64 for URLs, as the contract writes signatures and what they are made of.
fn from_base64_url(text: &str, fault: &'static str) -> Result<Vec<u8>, Refusal> {
    let value = URL_SAFE_NO_PAD.decode(text);
    value.map_err(|_| Refusal::Invalid(fault))
}

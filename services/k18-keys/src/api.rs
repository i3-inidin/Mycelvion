//! The contract `k18.key-service.v1` and the operations behind it.

use mycelvion_contract::{Catalogue, Problem, Unusable};
use mycelvion_service::Provided;

use crate::domain::Refusal;

/// The generated contract.
pub const CONTRACT: &[u8] = include_bytes!("api/generated/k18.key-service.v1.json");

/// The generated error catalogue.
pub const ERRORS: &[u8] = include_bytes!("api/generated/k18.errors.v1.json");

/// The generated key rules, which every use of a key is checked with.
pub const RULES: &[u8] = include_bytes!("api/generated/k18.key-rules.v1.json");

/// Returns the contract with what is built of it. An operation without a handler answers that it is
/// not built yet.
///
/// # Errors
///
/// Returns [`Unusable`] when the generated contract cannot be read.
pub fn provided() -> Result<Provided, Unusable> {
    Provided::new(CONTRACT)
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

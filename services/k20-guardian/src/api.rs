//! The contract `k20.guardian.v1` and the operations behind it.

use mycelvion_contract::Unusable;
use mycelvion_service::Provided;

/// The generated contract.
pub const CONTRACT: &[u8] = include_bytes!("api/generated/k20.guardian.v1.json");

/// The generated error catalogue.
pub const ERRORS: &[u8] = include_bytes!("api/generated/k20.errors.v1.json");

/// Returns the contract with what is built of it. An operation without a handler answers that it is
/// not built yet. What a guardian detects and whether its probes were blocked can be read during a
/// halt, because people want to know it just then.
///
/// # Errors
///
/// Returns [`Unusable`] when the generated contract cannot be read.
pub fn provided() -> Result<Provided, Unusable> {
    let provided = Provided::new(CONTRACT)?;
    Ok(provided
        .during_halt("getProfile")
        .during_halt("listProbes"))
}

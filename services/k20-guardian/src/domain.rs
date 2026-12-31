//! What a guardian decides (K20 LLD 2), without any input or output.

pub mod action_type;
pub mod block;
pub mod detect;
pub mod guard;
pub mod limits;
pub mod parameters;
pub mod ports;
pub mod receipt;
pub mod rest;
pub mod route;
pub mod rulebook;
#[cfg(test)]
pub(crate) mod sample;
pub mod token;

/// What the operator has written about a guardian contradicts itself or the contracts. The guardian
/// does not start.
#[derive(Debug, thiserror::Error)]
#[error("{0}")]
pub struct Contradiction(String);

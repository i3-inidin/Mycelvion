//! Makes the contracts in `contracts/` executable (I-21, ADR-0042): which operation a request is
//! for, who may call it, whether requests and answers match their schemas, and errors as they
//! travel between components. Everything is read from the files that `tools/contracts/generate.py`
//! writes, so nothing here is maintained by hand.

mod answer;
mod catalogue;
mod causes;
mod check;
mod contract;
mod described;
mod event;
mod evidence;
mod messages;
mod operation;
pub mod percent;
mod problem;

pub use answer::NotAProblem;
pub use catalogue::{Alert, Catalogue, Entry, Reaction};
pub use causes::{lacking, with_causes};
pub use check::Fault;
pub use contract::Contract;
pub use event::EventType;
pub use evidence::EvidenceType;
pub use operation::{Callers, Operation};
pub use percent::query;
pub use problem::{Cause, Class, Hop, Origin, Problem};

/// A generated file cannot be used. That is a mistake in the build of a unit, never one of a caller.
#[derive(Debug, thiserror::Error)]
#[error("{0}")]
pub struct Unusable(String);

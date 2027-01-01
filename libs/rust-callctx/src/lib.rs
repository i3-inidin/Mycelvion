//! The mandatory context of every call between components (I-01; interface catalogue 3): purpose,
//! run, trace and deadline, and the offline check of K02 access tokens with their proof of
//! possession (K02 LLD 4).

mod call;
#[cfg(feature = "local-issuer")]
pub mod local_issuer;
mod proof;
mod replays;
mod token;
mod verifier;

use std::pin::Pin;

pub use call::{Call, ContextFault, DEADLINE, PURPOSE, RUN, TRACE, Trace};
pub use token::{Actor, Step, Token};
pub use verifier::{Cutoffs, TokenFault, TokenKeys, Verifier};

/// An answer that is not there yet.
pub type Pending<'a, T> = Pin<Box<dyn Future<Output = T> + Send + 'a>>;

//! Stand-ins for K02, K13, K14 and K18 inside one process, so that tests can let a component write
//! evidence, follow halts and revocations, check signatures and use data keys over real
//! connections. The module exists only behind the feature `local-kernel`; a running installation
//! has the real ones.

mod chain;
mod halts;
mod key_service;
mod local_keys;
mod revoked;
mod wrapping;

use std::sync::Arc;

use mycelvion_callctx::Verifier;
use mycelvion_callctx::local_issuer::LocalIssuer;
use mycelvion_contract::Cause;
use mycelvion_service::local_installation::{Installation, catalogue};
use mycelvion_service::{Parts, Provided};

pub use chain::{Chain, Written};
pub use halts::Halts;
pub use key_service::KeyService;
pub use local_keys::LocalKeys;
pub use revoked::Revoked;

/// The stand-ins of one installation: no entries, no halts, nothing revoked. A component that
/// checks signatures or uses data keys starts a [`KeyService`] of its own.
pub struct LocalKernel {
    /// Where they run and every other component can join.
    pub installation: Installation,
    /// Plays K13.
    pub chain: Chain,
    /// Plays K14.
    pub halts: Halts,
    /// Plays K02.
    pub revoked: Revoked,
}

impl LocalKernel {
    /// Starts all of them.
    ///
    /// # Errors
    ///
    /// Returns why one of them cannot start.
    pub async fn start() -> Result<Self, Cause> {
        Self::start_in(Installation::new()?).await
    }

    /// Starts all of them in an installation that is there already.
    ///
    /// # Errors
    ///
    /// Returns why one of them cannot start.
    pub async fn start_in(installation: Installation) -> Result<Self, Cause> {
        Ok(Self {
            chain: Chain::start(&installation).await?,
            halts: Halts::start(&installation).await?,
            revoked: Revoked::start(&installation).await?,
            installation,
        })
    }
}

/// Returns the parts of a component that provides one contract. Nobody has a token for it, no halt
/// stops it, and it records no refusals.
///
/// # Errors
///
/// Returns why the parts cannot be made.
pub fn parts(component: &str, provided: Provided) -> Result<Parts, Cause> {
    let issuer = Arc::new(LocalIssuer::new()?);
    let (keys, cutoffs) = (Arc::clone(&issuer), issuer);
    Ok(Parts {
        catalogue: catalogue(component)?,
        provided: vec![provided],
        verifier: Some(Verifier::new("https://k02.test", component, keys, cutoffs)?),
        gate: None,
        recorder: None,
    })
}

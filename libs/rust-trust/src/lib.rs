//! Connects a unit with the trust kernel: evidence (K13), halts (K14) and revocations (K02). Every
//! part is connected by its own method, so that the components of the kernel take only what exists
//! before them (I-23).

pub mod evidence;
pub mod halt;
#[cfg(feature = "local-kernel")]
pub mod local_kernel;
pub mod revocations;

use std::sync::Arc;

use mycelvion_contract::Cause;
use mycelvion_service::{Base, Client, Provider};

use crate::evidence::Writer;
use crate::halt::Follower;
use crate::revocations::Revocations;

/// The components that are ready without K02, because K02 or the way to halt the platform depends
/// on them. Their health only mentions what is missing.
const BEFORE_IDENTITY: [&str; 4] = ["k13", "k14", "k18", "k22"];

/// Makes the connections of one unit. Each method reads the address it needs from the settings; a
/// missing one ends the start together with every other fault of the settings.
pub struct Kernel<'a> {
    base: &'a mut Base,
}

impl<'a> Kernel<'a> {
    /// Prepares the connections of a unit.
    #[must_use]
    pub fn new(base: &'a mut Base) -> Self {
        Self { base }
    }

    /// Returns the writer for the evidence chain. It is also the recorder of refusals. The setting
    /// is `K13_ADDRESS`.
    ///
    /// # Errors
    ///
    /// Returns why no client for K13 can be made.
    pub fn evidence(&mut self) -> Result<Writer, Cause> {
        let provider = evidence::provider(&self.base.settings.address("K13_ADDRESS"))?;
        let (calls, workload) = (self.client(provider)?, self.base.name.component());
        let catalogue = Arc::clone(&self.base.catalogue);
        Ok(Writer::new(workload, calls, catalogue)?)
    }

    /// Follows the halt state as long as the unit runs; without a current state the unit is not
    /// ready. The setting is `K14_ADDRESS`. A component that takes part in actions (K11, K19, K20)
    /// says so.
    ///
    /// # Errors
    ///
    /// Returns why no client for K14 can be made.
    pub fn halts(&mut self, takes_actions: bool) -> Result<Arc<Follower>, Cause> {
        let provider = halt::provider(&self.base.settings.address("K14_ADDRESS"))?;
        let catalogue = Arc::clone(&self.base.catalogue);
        let follower = Follower::new(self.client(provider)?, catalogue, takes_actions);
        let follower = Arc::new(follower);
        self.base.run("halt state", Arc::clone(&follower).run());
        let watched = Arc::clone(&follower);
        let is_known = move || watched.outdated();
        self.base.health.add("halt state", is_known);
        Ok(follower)
    }

    /// Follows K02's list of revocations as long as the unit runs; without a current list the unit
    /// is not ready, unless K02 needs it first. The setting is `K02_ADDRESS`.
    ///
    /// # Errors
    ///
    /// Returns why no client for K02 can be made.
    pub fn revocations(&mut self) -> Result<Arc<Revocations>, Cause> {
        let provider = revocations::provider(&self.base.settings.address("K02_ADDRESS"))?;
        let list = Arc::new(Revocations::new(self.client(provider)?));
        self.base.run("revocations", Arc::clone(&list).run());
        let watched = Arc::clone(&list);
        let is_known = move || watched.outdated();
        if BEFORE_IDENTITY.contains(&self.base.name.number()) {
            self.base.health.add_notice("revocations", is_known);
        } else {
            self.base.health.add("revocations", is_known);
        }
        Ok(list)
    }

    fn client(&self, provider: Provider) -> Result<Client, Cause> {
        Ok(self.base.client(provider)?)
    }
}

//! Connects a unit with the trust kernel: evidence (K13), halts (K14), revocations (K02) and
//! verification and data keys (K18). Every part is connected by its own method, so that the
//! components of the kernel take only what exists before them (I-23).

pub mod evidence;
pub mod halt;
pub mod keys;
#[cfg(feature = "local-kernel")]
pub mod local_kernel;
pub mod revocations;

use std::sync::Arc;

use mycelvion_contract::{Cause, Problem};
use mycelvion_service::{Base, Client, Provider};

use crate::evidence::Writer;
use crate::halt::Follower;
use crate::keys::Keys;
use crate::revocations::Revocations;

/// The components that are ready without K02 and K14, because these two or the way to halt the
/// platform depend on them. Their health only mentions what is missing.
const BEFORE_THE_REST: [&str; 4] = ["k13", "k14", "k18", "k22"];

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
    /// ready, unless K14 needs it first. The setting is `K14_ADDRESS`. A component that takes part
    /// in actions (K11, K19, K20) says so.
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
        self.watch("halt state", move || watched.missing());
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
        self.watch("revocations", move || watched.missing());
        Ok(list)
    }

    /// Returns the verification keys of K18, which are read when they are needed, and the way to
    /// data keys. The setting is `K18_ADDRESS`.
    ///
    /// # Errors
    ///
    /// Returns why no client for K18 can be made.
    pub fn keys(&mut self) -> Result<Arc<Keys>, Cause> {
        let provider = keys::provider(&self.base.settings.address("K18_ADDRESS"))?;
        let catalogue = Arc::clone(&self.base.catalogue);
        Ok(Arc::new(Keys::new(self.client(provider)?, catalogue)))
    }

    /// Shows in the health of the unit what is missing.
    fn watch(
        &self,
        name: &'static str,
        missing: impl Fn() -> Option<Problem> + Send + Sync + 'static,
    ) {
        if BEFORE_THE_REST.contains(&self.base.name.number()) {
            self.base.health.add_notice(name, missing);
        } else {
            self.base.health.add(name, missing);
        }
    }

    fn client(&self, provider: Provider) -> Result<Client, Cause> {
        Ok(self.base.client(provider)?)
    }
}

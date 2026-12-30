//! The order in which the addresses of a host are tried.

use std::net::SocketAddr;
use std::sync::{Mutex, MutexGuard, PoisonError};

/// The addresses that were tried without success, the last one at the end. An attempt ends with the
/// time of its caller, often before it is known whether an address answers at all. The next attempt
/// must not wait for the same address again.
#[derive(Default)]
pub(super) struct Tried(Mutex<Vec<SocketAddr>>);

impl Tried {
    /// Puts the addresses that were tried behind the others, the last one at the end. Addresses
    /// that the host no longer has are forgotten.
    pub(super) fn sort(&self, places: &mut [SocketAddr]) {
        let mut tried = self.lock();
        tried.retain(|place| places.contains(place));
        places.sort_by_key(|place| tried.iter().position(|one| one == place));
    }

    /// Remembers that an address is tried now.
    pub(super) fn begin(&self, place: SocketAddr) {
        self.forget(place);
        self.lock().push(place);
    }

    /// Forgets an address at which the component has proven its name.
    pub(super) fn forget(&self, place: SocketAddr) {
        self.lock().retain(|one| *one != place);
    }

    fn lock(&self) -> MutexGuard<'_, Vec<SocketAddr>> {
        self.0.lock().unwrap_or_else(PoisonError::into_inner)
    }
}

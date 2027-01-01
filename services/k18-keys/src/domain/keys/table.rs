//! What the facade needs from the table of key versions.

use mycelvion_callctx::Pending;
use mycelvion_wire::{KeyRef, Timestamp};

use super::KeyVersion;
use crate::domain::Refusal;

/// The verification keys that somebody asks for.
#[derive(Debug, Clone, Copy)]
pub enum Published<'a> {
    /// Those of the installation for some purposes.
    Purposes(&'a [&'a str]),
    /// Those of one key, e.g. of a ring.
    Key(&'a str),
}

/// Keeps the versions of all keys. Every instance reads it for every use, so that a change counts
/// everywhere at once.
pub trait KeyTable: Send + Sync {
    /// Tells why the table cannot be read at the moment, or nothing when it can.
    fn outage(&self) -> Option<String>;

    /// Finds a version.
    fn version<'a>(
        &'a self,
        reference: &'a KeyRef,
    ) -> Pending<'a, Result<Option<KeyVersion>, Refusal>>;

    /// Finds the version of a key that is active at a time or, when there is none, the newest one.
    fn current<'a>(
        &'a self,
        key: &'a str,
        now: Timestamp,
    ) -> Pending<'a, Result<Option<KeyVersion>, Refusal>>;

    /// Finds the newest version of a key, also one that still waits for its time.
    fn newest<'a>(&'a self, key: &'a str) -> Pending<'a, Result<Option<KeyVersion>, Refusal>>;

    /// Lists versions of signing keys that are not destroyed, the newest of each key first.
    fn published<'a>(
        &'a self,
        wanted: Published<'a>,
    ) -> Pending<'a, Result<Vec<KeyVersion>, Refusal>>;

    /// Adds the version that follows another one, or none (0). It replaces the one before it as
    /// soon as it is active. Returns `false` when there is such a version already, because another
    /// instance was faster.
    fn add<'a>(
        &'a self,
        version: &'a KeyVersion,
        follows: u32,
    ) -> Pending<'a, Result<bool, Refusal>>;

    /// Lists the newest versions that need a successor: of each purpose those that took over
    /// before a time, and those that are locked, but none of a ring whose destruction has begun.
    /// They are sorted by purpose and age; of many only the first ones are there.
    fn due<'a>(
        &'a self,
        latest: &'a [(&'a str, Timestamp)],
    ) -> Pending<'a, Result<Vec<KeyVersion>, Refusal>>;

    /// Lists the versions of a key that are not destroyed.
    fn left<'a>(&'a self, key: &'a str) -> Pending<'a, Result<Vec<KeyVersion>, Refusal>>;

    /// Lists all versions that a key ever had here, the oldest first.
    fn all<'a>(&'a self, key: &'a str) -> Pending<'a, Result<Vec<KeyRef>, Refusal>>;

    /// Finds the version with the highest number of all keys.
    fn highest(&self) -> Pending<'_, Result<Option<KeyRef>, Refusal>>;

    /// Lists versions that were replaced before a time, which every purpose has of its own, and
    /// whose destruction has not begun. Of many only the first ones are there.
    fn expired<'a>(
        &'a self,
        latest: &'a [(&'a str, Timestamp)],
    ) -> Pending<'a, Result<Vec<KeyVersion>, Refusal>>;

    /// Locks a version for good.
    fn lock<'a>(
        &'a self,
        reference: &'a KeyRef,
        now: Timestamp,
    ) -> Pending<'a, Result<(), Refusal>>;

    /// Reports whether an instance has begun to create a version, as the journal says. It has not
    /// when it was refused before.
    fn has_begun<'a>(&'a self, version: &'a KeyRef) -> Pending<'a, Result<bool, Refusal>>;

    /// Reports whether this instance keeps house for all of them. It takes this duty when nobody
    /// has it, and keeps it as long as it is connected.
    fn keeps_house(&self) -> Pending<'_, Result<bool, Refusal>>;
}

//! The keys that are locked for good (K18 LLD 4.7 and 6.2). Nobody can tell which signatures of a
//! halted key are its own, so it must not come back with an older database. The evidence chain
//! knows it, like the destroyed keys.

use mycelvion_callctx::Pending;
use mycelvion_wire::{Hash, KeyRef, Timestamp};

use super::Refusal;

/// A version that is locked.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Lock {
    /// The version.
    pub version: KeyRef,
    /// Since when.
    pub at: Timestamp,
}

/// Keeps beside the table of keys what the evidence chain knows about locks.
pub trait LockList: Send + Sync {
    /// Keeps the hashes of versions that the chain calls locked.
    fn add<'a>(&'a self, locked: &'a [Hash]) -> Pending<'a, Result<(), Refusal>>;

    /// Lists the versions that work here although the list has them, or these hashes, which it does
    /// not keep.
    fn returned<'a>(&'a self, also: &'a [Hash]) -> Pending<'a, Result<Vec<KeyRef>, Refusal>>;

    /// Lists the first signing keys that are locked here and of which the chain does not know.
    /// Those that are being destroyed are not there, because the chain gets to know that.
    fn unproven(&self) -> Pending<'_, Result<Vec<Lock>, Refusal>>;

    /// Reports whether the list has a version.
    fn has<'a>(&'a self, version: &'a KeyRef) -> Pending<'a, Result<bool, Refusal>>;
}

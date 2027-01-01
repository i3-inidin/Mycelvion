//! The versions of keys as the facade knows them (K18 LLD 2 and 4.7). The keys themselves are in
//! the key store and never here.

mod table;

use std::time::Duration;

use mycelvion_jose_pq::{Algorithm, PublicKey, Refusal};
use mycelvion_wire::{KeyRef, Malformed, Timestamp};

pub use table::{KeyTable, Published};

/// How long a replaced version still signs for a caller that names it: callers read the
/// verification keys at most this late.
const OVERLAP: Duration = Duration::from_mins(5);

/// The name of the algorithm of wrapping keys: AES-256 with GCM.
const WRAPPING: &str = "A256GCM";

/// What a key can do.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Kind {
    /// Signs with this algorithm.
    Signing(Algorithm),
    /// Wraps data keys and opens them again.
    Wrapping,
}

impl Kind {
    /// Returns the name of the algorithm.
    #[must_use]
    pub const fn algorithm(self) -> &'static str {
        match self {
            Self::Signing(algorithm) => algorithm.name(),
            Self::Wrapping => WRAPPING,
        }
    }

    /// Finds the kind with an algorithm.
    #[must_use]
    pub fn parse(algorithm: &str) -> Option<Self> {
        if algorithm == WRAPPING {
            return Some(Self::Wrapping);
        }
        Algorithm::parse(algorithm).map(Self::Signing)
    }

    /// Returns the name of the key of this kind that belongs to the installation, e.g.
    /// `post-quantum` in `k13.checkpoint/post-quantum@1`. The key of a ring is named after its
    /// holder.
    #[must_use]
    pub const fn key_name(self) -> &'static str {
        match self {
            Self::Signing(algorithm) if algorithm.is_post_quantum() => "post-quantum",
            Self::Signing(_) => "classical",
            Self::Wrapping => "main",
        }
    }
}

/// Where a version is in its life.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum State {
    /// Signs or wraps.
    Active,
    /// Waits for its time or was replaced: it only verifies or opens.
    VerifyOnly,
    /// Can do nothing until somebody has decided about it.
    Locked,
    /// Is gone for good.
    Destroyed,
}

impl State {
    /// Returns the name in the contract.
    #[must_use]
    pub const fn name(self) -> &'static str {
        match self {
            Self::Active => "active",
            Self::VerifyOnly => "verify_only",
            Self::Locked => "locked",
            Self::Destroyed => "destroyed",
        }
    }
}

/// One version of a key.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct KeyVersion {
    /// Its reference, e.g. `k02.access-token/post-quantum@3`.
    pub reference: KeyRef,
    /// What it can do.
    pub kind: Kind,
    /// The key store that has it.
    pub store: String,
    /// Its name there.
    pub store_id: String,
    /// The public half of a signing key.
    pub public_key: Option<Vec<u8>>,
    /// When it was created.
    pub created: Timestamp,
    /// When it takes over.
    pub active_from: Timestamp,
    /// When the next version takes over.
    pub replaced_at: Option<Timestamp>,
    /// Set while it is locked.
    pub locked_at: Option<Timestamp>,
    /// Set when it is gone.
    pub destroyed_at: Option<Timestamp>,
}

/// Returns the reference of a version of a key, which is named `<purpose>/<name>`.
///
/// # Errors
///
/// Returns [`Malformed`] when the key is not named like this.
pub fn reference(key: &str, version: u32) -> Result<KeyRef, Malformed> {
    KeyRef::parse(format!("{key}@{version}"))
}

/// Returns the lowest number that a new version may have: the minutes since 1970, which no restore
/// can repeat (K18 LLD 4.7). Whatever the clock says, a version gets one more than the last at
/// least.
#[must_use]
pub fn number_at(now: Timestamp) -> u32 {
    let minutes = now.time().unix_timestamp() / 60;
    // A clock from before 1970 has nothing to say about it.
    u32::try_from(minutes).unwrap_or(1).max(1)
}

impl KeyVersion {
    /// Returns where the version is in its life.
    #[must_use]
    pub fn state(&self, now: Timestamp) -> State {
        let is_replaced = self.replaced_at.is_some_and(|time| time <= now);
        if self.destroyed_at.is_some() {
            State::Destroyed
        } else if self.locked_at.is_some() {
            State::Locked
        } else if is_replaced || self.active_from > now {
            State::VerifyOnly
        } else {
            State::Active
        }
    }

    /// Reports whether the version signs for a caller that names it. One that was replaced does so
    /// for a few minutes, or as long as it exists when the callers rotate the key themselves.
    #[must_use]
    pub fn signs_when_named(&self, now: Timestamp, callers_rotate: bool) -> bool {
        match (self.state(now), self.replaced_at) {
            (State::Active, _) => true,
            (State::VerifyOnly, Some(end)) => callers_rotate || now < end.after(OVERLAP),
            _ => false,
        }
    }

    /// Reports whether the version still opens what it has wrapped.
    #[must_use]
    pub fn opens(&self, now: Timestamp) -> bool {
        matches!(self.state(now), State::Active | State::VerifyOnly)
    }

    /// Returns the public key as others get it, or `None` when nobody should trust it any more.
    ///
    /// # Errors
    ///
    /// Returns [`Refusal`] when the recorded key is not one of its algorithm.
    pub fn verification_key(&self, now: Timestamp) -> Result<Option<PublicKey>, Refusal> {
        match self.state(now) {
            State::Active => self.public(),
            State::VerifyOnly => Ok(self.public()?.map(PublicKey::verify_only)),
            State::Locked | State::Destroyed => Ok(None),
        }
    }

    /// Returns the public key whatever its state is, or `None` when the version does not sign.
    ///
    /// # Errors
    ///
    /// Returns [`Refusal`] when the recorded key is not one of its algorithm.
    pub fn public(&self) -> Result<Option<PublicKey>, Refusal> {
        let (Kind::Signing(algorithm), Some(raw)) = (self.kind, &self.public_key) else {
            return Ok(None);
        };
        let key = PublicKey::new(algorithm, Some(self.reference.as_str()), raw);
        key.map(Some)
    }
}

#[cfg(test)]
mod tests {
    use std::time::Duration;

    use mycelvion_jose_pq::Algorithm;
    use mycelvion_wire::Timestamp;

    use super::{KeyVersion, Kind, State, number_at, reference};

    const HOUR: Duration = Duration::from_hours(1);
    const MINUTE: Duration = Duration::from_mins(1);

    fn version(now: Timestamp) -> KeyVersion {
        KeyVersion {
            reference: reference("k03.policy/classical", 1).unwrap(),
            kind: Kind::Signing(Algorithm::EdDsa),
            store: "test".to_owned(),
            store_id: "1".to_owned(),
            public_key: Some(vec![7; 32]),
            created: now,
            active_from: now.after(HOUR),
            replaced_at: None,
            locked_at: None,
            destroyed_at: None,
        }
    }

    #[test]
    fn a_version_waits_signs_and_verifies() {
        let now = Timestamp::now();
        let mut key = version(now);
        let (start, end) = (now.after(HOUR), now.after(2 * HOUR));
        assert_eq!(key.state(now), State::VerifyOnly);
        assert!(!key.signs_when_named(now, true));
        assert_eq!(key.state(start), State::Active);
        key.replaced_at = Some(end);
        assert_eq!(key.state(end.before(MINUTE)), State::Active);
        assert_eq!(key.state(end), State::VerifyOnly);
        for (time, callers_rotate, signs) in [
            (end.after(4 * MINUTE), false, true),
            (end.after(5 * MINUTE), false, false),
            (end.after(5 * MINUTE), true, true),
        ] {
            assert_eq!(key.signs_when_named(time, callers_rotate), signs);
        }
        assert!(key.opens(end.after(HOUR)));
    }

    #[test]
    fn a_locked_or_destroyed_version_does_nothing() {
        let start = Timestamp::now();
        let now = start.after(2 * HOUR);
        let mut key = version(start);
        key.locked_at = Some(now);
        for state in [State::Locked, State::Destroyed] {
            assert_eq!(key.state(now), state);
            assert!(!key.signs_when_named(now, true) && !key.opens(now));
            assert!(key.verification_key(now).unwrap().is_none());
            key.destroyed_at = Some(now);
        }
    }

    #[test]
    fn others_see_which_key_signs() {
        let now = Timestamp::now();
        let key = version(now);
        let shown = |time| key.verification_key(time).unwrap().unwrap();
        assert!(!shown(now).is_active());
        assert!(shown(now.after(HOUR)).is_active());
        assert_eq!(shown(now).key_id(), "k03.policy/classical@1");
        let wrapping = KeyVersion {
            kind: Kind::Wrapping,
            public_key: None,
            ..key
        };
        assert!(wrapping.verification_key(now).unwrap().is_none());
    }

    #[test]
    fn a_number_is_the_minute() {
        let number = |time| number_at(Timestamp::parse(time).unwrap());
        assert_eq!(number("2026-12-31T23:59:59.999Z"), 29_979_359);
        assert_eq!(number("2027-01-01T00:00:00.000Z"), 29_979_360);
        // A clock that was never set.
        assert_eq!(number("1970-01-01T00:00:30.000Z"), 1);
        assert_eq!(number("1969-12-31T00:00:00.000Z"), 1);
    }

    #[test]
    fn a_kind_has_the_name_of_its_algorithm() {
        for name in ["ES256", "EdDSA", "ML-DSA-65", "A256GCM"] {
            assert_eq!(Kind::parse(name).unwrap().algorithm(), name);
        }
        assert_eq!(Kind::parse("RS256"), None);
    }
}

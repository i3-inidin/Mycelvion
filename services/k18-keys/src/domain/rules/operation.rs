//! What callers do with keys.

/// What is done with a key.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Operation {
    /// Make a signature.
    Sign,
    /// Wrap a data key.
    Wrap,
    /// Open a wrapped data key.
    Unwrap,
    /// Create a ring, or a key that exists only on request.
    Create,
    /// Create a new version.
    Rotate,
    /// Destroy a ring or a version of its key.
    Destroy,
}

impl Operation {
    /// Every operation.
    pub const ALL: [Self; 6] = [
        Self::Sign,
        Self::Wrap,
        Self::Unwrap,
        Self::Create,
        Self::Rotate,
        Self::Destroy,
    ];

    /// Returns the name of the operation, as the contract calls it.
    #[must_use]
    pub const fn name(self) -> &'static str {
        match self {
            Self::Sign => "sign",
            Self::Wrap => "wrap",
            Self::Unwrap => "unwrap",
            Self::Create => "createKey",
            Self::Rotate => "rotateKey",
            Self::Destroy => "destroy",
        }
    }

    /// Reports whether the person of a user-bound ring has to be behind the call. Wrapping opens
    /// nothing, and to destroy a ring is not only the person's own decision.
    #[must_use]
    pub const fn needs_person(self) -> bool {
        matches!(self, Self::Sign | Self::Unwrap | Self::Create)
    }
}

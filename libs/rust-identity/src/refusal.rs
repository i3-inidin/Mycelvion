//! Why a certificate, a peer or trust material is not accepted.

use std::error::Error;
use std::fmt::Write as _;
use std::iter::successors;

/// How much of a foreign text an error repeats.
const EXCERPT: usize = 80;

/// Why a certificate, a peer or trust material is not accepted.
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
pub enum Refusal {
    /// A text or a certificate has no valid component name.
    #[error("not a component name: {0}")]
    Name(String),
    /// A trust bundle must not be used.
    #[error("trust bundle refused: {0}")]
    Bundle(String),
    /// The certificate of a peer is not one of this installation.
    #[error("peer certificate is not trusted: {0}")]
    Untrusted(String),
    /// The certificate of a peer was revoked or withdrawn.
    #[error("peer certificate is revoked")]
    Revoked,
    /// A new peer cannot be checked, because no revocation list younger than one hour is
    /// available. The peer is refused, never accepted unchecked.
    #[error("no fresh revocation list: {0}")]
    NoFreshList(String),
    /// The peer is a component of the installation, but not the one called.
    #[error("{got} answered instead of {wanted}")]
    WrongPeer {
        /// The component that was called.
        wanted: String,
        /// The component in the certificate of the peer.
        got: String,
    },
    /// K22 refused a call or gave an answer that cannot be used.
    #[error("certificate authority refused: {0}")]
    Authority(String),
    /// The own certificate or key cannot be made, read or kept.
    #[error("own certificate: {0}")]
    Own(String),
    /// A connection could not be opened, or it broke.
    #[error("not reachable: {0}")]
    Unreachable(String),
}

impl Refusal {
    /// Finds the refusal behind an error of a stack that was given a connection of this crate, for
    /// example the HTTP client. Every other error means that the peer could not be reached.
    #[must_use]
    pub fn behind(error: &(dyn Error + 'static)) -> Self {
        causes(error)
            .find_map(|cause| cause.downcast_ref::<Self>())
            .cloned()
            .unwrap_or_else(|| Self::Unreachable(describe(error)))
    }
}

/// Returns an error and everything that caused it.
fn causes<'a>(error: &'a (dyn Error + 'static)) -> impl Iterator<Item = &'a (dyn Error + 'static)> {
    successors(Some(error), |cause| (**cause).source())
}

/// Describes an error with its causes, because many stacks say only in the last one what happened.
pub(crate) fn describe(error: &(dyn Error + 'static)) -> String {
    let mut text = error.to_string();
    for cause in causes(error).skip(1) {
        // Writing to a text cannot fail.
        let _ = write!(text, ": {cause}");
    }
    text
}

/// Returns the start of a foreign text, quoted, for an error message.
pub(crate) fn excerpt(text: &str) -> String {
    let start: String = text.chars().take(EXCERPT).collect();
    format!("{start:?}")
}

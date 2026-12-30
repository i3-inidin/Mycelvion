//! The Rust form of the common contract types in `contracts/common.yaml` (interface catalogue,
//! section 4), and JSON that two parties never read or hash differently.
//!
//! A value of one of these types is always well-formed, because every way to make one checks its
//! form. No component defines its own variant.

mod identifier;
mod json;
mod timestamp;

pub use identifier::{Area, EvidenceRef, Hash, Id, KeyRef, Pseudonym};
pub use json::{canonical, read};
pub use timestamp::Timestamp;

/// A value does not have the form its contract gives it. The text never quotes the value, because
/// a malformed value can be anything, also content or a name.
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
#[error("{what} does not have the form of its contract{detail}")]
pub struct Malformed {
    what: &'static str,
    detail: String,
}

impl Malformed {
    /// Names what was malformed.
    #[must_use]
    pub fn new(what: &'static str) -> Self {
        Self {
            what,
            detail: String::new(),
        }
    }

    /// Names what was malformed and why, without the value.
    #[must_use]
    pub fn because(what: &'static str, reason: &str) -> Self {
        Self {
            what,
            detail: format!(": {reason}"),
        }
    }
}

//! Why a guardian does not let a request through (K20 LLD 2.4).

use std::error::Error;
use std::fmt;

/// The reason, as the sender, the evidence chain and the event `k20.blocked` name it.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Reason {
    /// The action token is missing, not valid, or used up.
    TokenInvalid,
    /// The action token is for something else.
    TokenMismatch,
    /// The receipt is missing, not valid, or for something else.
    ReceiptInvalid,
    /// What arrived is not what was decided.
    ContentMismatch,
    /// A prohibition has spoken.
    ProhibitedContent,
    /// The agent has sent too much to one recipient or domain.
    Limit,
    /// The guardian does not know the request, or it can be read in more than one way.
    UnsupportedRequest,
}

impl Reason {
    /// Returns the word of the contracts for it.
    #[must_use]
    pub fn word(self) -> &'static str {
        match self {
            Self::TokenInvalid => "token_invalid",
            Self::TokenMismatch => "token_mismatch",
            Self::ReceiptInvalid => "receipt_invalid",
            Self::ContentMismatch => "content_mismatch",
            Self::ProhibitedContent => "prohibited_content",
            Self::Limit => "limit",
            Self::UnsupportedRequest => "unsupported_request",
        }
    }
}

/// A decision against a request.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Block {
    /// The reason for the sender.
    pub reason: Reason,
    /// The exact check, for the evidence chain and the log.
    pub check: &'static str,
    /// What an administrator needs to find the fault, only for the log. It names places and never
    /// what stands there.
    pub detail: Option<String>,
    /// The prohibitions that have spoken, as `id@version`.
    pub rules: Vec<String>,
    /// Whether the key of a signature can be newer than the keys that the guardian has. Then
    /// nothing is decided yet: with newer keys the message may be in order.
    pub needs_keys: bool,
}

impl Block {
    /// Blocks for a reason because of one check.
    #[must_use]
    pub fn new(reason: Reason, check: &'static str) -> Self {
        Self {
            reason,
            check,
            detail: None,
            rules: Vec::new(),
            needs_keys: false,
        }
    }

    /// Blocks a request that the guardian does not know or that can be read in more than one way.
    #[must_use]
    pub fn unsupported(check: &'static str) -> Self {
        Self::new(Reason::UnsupportedRequest, check)
    }

    /// Adds what an administrator needs to find the fault.
    #[must_use]
    pub fn because(mut self, detail: &impl ToString) -> Self {
        self.detail = Some(detail.to_string());
        self
    }
}

impl fmt::Display for Block {
    /// Writes the line for the log.
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(formatter, "{}: {}", self.reason.word(), self.check)?;
        for rule in &self.rules {
            write!(formatter, " {rule}")?;
        }
        match &self.detail {
            Some(detail) => write!(formatter, " ({detail})"),
            None => Ok(()),
        }
    }
}

impl Error for Block {}

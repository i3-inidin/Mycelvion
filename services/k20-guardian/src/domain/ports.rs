//! What the guardian needs from others to decide, and the way to the tool. Whatever is missing
//! stops a request.

use std::sync::Arc;
use std::time::{Duration, Instant};

use bytes::Bytes;
use http::Response;
use mycelvion_callctx::{Call, Pending};
use mycelvion_contract::Problem;
use mycelvion_jose_pq::KeySet;
use mycelvion_trust::halt::Use;
use mycelvion_wire::{EvidenceRef, Id, Pseudonym};

use super::block::Block;
use super::limits::{Counts, Reached};
use super::rest::{Asked, Onward};
use super::token::{Claims, Token};

/// Why a request goes no further.
#[derive(Debug)]
pub enum Stop {
    /// It must not reach the tool.
    Blocked(Block),
    /// The platform halts, or something is missing without which nothing may go on.
    Missing(Problem),
}

impl From<Block> for Stop {
    fn from(block: Block) -> Self {
        Self::Blocked(block)
    }
}

impl From<Problem> for Stop {
    fn from(problem: Problem) -> Self {
        Self::Missing(problem)
    }
}

/// Follows the halts of K14.
pub trait Halts: Send + Sync {
    /// Checks a call and what it uses.
    ///
    /// # Errors
    ///
    /// Returns a problem of class `halted` when a halt covers it, or when nobody knows.
    fn check(&self, call: &Call, uses: &[Use<'_>]) -> Result<(), Problem>;
}

/// Has the public keys that K18 publishes.
pub trait KeySource: Send + Sync {
    /// Returns the keys of a purpose, or `halted.keys`.
    fn of<'a>(&'a self, purpose: &'a str) -> Pending<'a, Result<Arc<KeySet>, Problem>>;

    /// Returns the keys of a purpose as they were at a time or later, or `halted.keys`. It is for a
    /// block that needs newer keys.
    fn since<'a>(
        &'a self,
        purpose: &'a str,
        time: Instant,
    ) -> Pending<'a, Result<Arc<KeySet>, Problem>>;
}

/// Knows the state of action tokens: K19.
pub trait Ledger: Send + Sync {
    /// Returns the state of a token, or `halted.provider`.
    fn state<'a>(&'a self, call: &'a Call, token: &'a Id) -> Pending<'a, Result<State, Problem>>;
}

/// The state of an action token at K19.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum State {
    /// K11 has not consumed it, or K19 does not know it.
    Open,
    /// K11 has consumed it and may execute the action.
    Consumed {
        /// The epoch in which it counts.
        epoch: u64,
    },
    /// It was revoked.
    Revoked,
    /// Its time was over before K11 consumed it.
    Expired,
}

/// Has the prohibitions of the rulebook.
pub trait Prohibitions: Send + Sync {
    /// Checks what a request asks for. It is blocked when a prohibition speaks, and halted
    /// (`halted.rules`) when they are not there or cannot be evaluated.
    fn check<'a>(
        &'a self,
        call: &'a Call,
        asked: &'a Asked,
        token: &'a Token,
    ) -> Pending<'a, Result<(), Stop>>;
}

/// Keeps from the memory whom an agent sends to.
pub trait Recipients: Send + Sync {
    /// Returns what to count in place of the domains and addresses, or `halted.keys`.
    fn hide<'a>(
        &'a self,
        sender: &'a Pseudonym,
        reached: &'a [Reached],
    ) -> Pending<'a, Result<Counts, Problem>>;
}

/// Remembers which tokens are used up, and how often an agent has sent to whom.
pub trait Memory: Send + Sync {
    /// Marks a token as used and counts its request, both or nothing. It is blocked when somebody
    /// has used the token before or when one of the counts is at its limit, and halted when nobody
    /// can say: `halted.memory`, or `halted.keys` when earlier requests were counted with another
    /// key.
    fn use_once<'a>(
        &'a self,
        token: &'a Token,
        counts: &'a Counts,
    ) -> Pending<'a, Result<(), Stop>>;
}

/// The way to the tool.
pub trait Way: Send + Sync {
    /// Opens a connection to a server that has proven to be the tool, or returns
    /// `unavailable.target`.
    fn open(&self) -> Pending<'_, Result<Box<dyn Connection>, Problem>>;
}

/// An open connection to the tool, for one request.
pub trait Connection: Send {
    /// Sends the request and returns the complete answer. It never sends twice, and every error
    /// means that nobody knows whether the tool has acted (`unavailable.no_answer`).
    fn send(
        self: Box<Self>,
        request: Onward,
        within: Duration,
    ) -> Pending<'static, Result<Response<Bytes>, Problem>>;
}

/// Writes into the evidence chain why a request was stopped.
pub trait Evidence: Send + Sync {
    /// Returns the entry when K13 has confirmed it, or `halted.evidence`.
    fn stopped<'a>(
        &'a self,
        call: &'a Call,
        record: Record<'a>,
    ) -> Pending<'a, Result<EvidenceRef, Problem>>;
}

/// Tells the other components about blocks (`k20.blocked`).
pub trait Blocks: Send + Sync {
    /// Uses up the token of a request that was blocked and sees to it that others learn of the
    /// block. The block holds whatever becomes of that, so nobody waits for more than one attempt,
    /// and a failure is told to the administrators alone.
    fn tell<'a>(
        &'a self,
        record: Record<'a>,
        token: Option<&'a Claims>,
        entry: &'a EvidenceRef,
    ) -> Pending<'a, ()>;
}

/// What the evidence chain learns about a request that was stopped (K20 LLD 2.4).
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct Record<'a> {
    /// The reason.
    pub reason: &'a str,
    /// The exact check behind it.
    pub check: &'a str,
    /// The ID of the action token, only when its signature is valid.
    pub token: Option<&'a Id>,
    /// The prohibitions that have spoken.
    pub rules: &'a [String],
}

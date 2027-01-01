//! Why the facade does not do what it was asked (K18 LLD 4.10). The caller learns only the code;
//! the reason is for the journal and the log.

use mycelvion_contract::{Cause, Class, Problem};

use super::journal::Outcome;

/// Why the facade does not do what it was asked.
#[derive(Debug, thiserror::Error)]
pub enum Refusal {
    /// The request contradicts itself. This text is for the caller.
    #[error("{0}")]
    Invalid(&'static str),
    /// There is no such key, ring, purpose or certificate.
    #[error("{0} does not exist")]
    Unknown(String),
    /// The key rules do not allow it.
    #[error("{0}")]
    Rule(String),
    /// A halt names the key itself.
    #[error("{0} is halted")]
    Halt(String),
    /// The key cannot be used like this now or any more.
    #[error("{0}")]
    State(String),
    /// The key is destroyed, so nothing that it has wrapped can ever be opened again.
    #[error("{0} is destroyed")]
    Destroyed(String),
    /// A component uses a purpose too often.
    #[error("{0}")]
    Rate(String),
    /// The key or ring exists already.
    #[error("{0} exists already")]
    Exists(String),
    /// A legal hold keeps the ring.
    #[error("{0}")]
    LegalHold(String),
    /// K13 has not taken over the journal in time.
    #[error("{0}")]
    Evidence(String),
    /// A halt, or a component that is needed for the answer.
    #[error(transparent)]
    Problem(#[from] Problem),
    /// The key store does not answer or cannot do what the purpose needs.
    #[error("the key store does not serve this")]
    Store(#[source] Cause),
    /// The journal, or the table of keys beside it, cannot be read or written.
    #[error("the database of the journal does not serve this")]
    Journal(#[source] Cause),
    /// The program or its data have a mistake.
    #[error("this cannot be, so the program or its data have a mistake")]
    Defect(#[source] Cause),
}

impl Refusal {
    /// Returns the code of the error catalogue, without the component.
    #[must_use]
    pub fn code(&self) -> &str {
        match self {
            Self::Invalid(_) => "invalid.request",
            Self::Unknown(_) => "invalid.not_found",
            Self::Rule(_) => "forbidden.rule",
            Self::Halt(_) => "halted.halt",
            Self::State(_) => "forbidden.state",
            Self::Destroyed(_) => "forbidden.destroyed",
            Self::Rate(_) => "halted.rate",
            Self::Exists(_) => "conflict.exists",
            Self::LegalHold(_) => "conflict.legal_hold",
            Self::Evidence(_) => "halted.evidence",
            Self::Problem(problem) => {
                let code = problem.code().split_once('.');
                code.map_or(problem.code(), |(_, code)| code)
            }
            Self::Store(_) => "halted.store",
            Self::Journal(_) => "halted.journal",
            Self::Defect(_) => "internal.unexpected",
        }
    }

    /// Reports whether a component that was asked has said nothing: it did not answer, or it cannot
    /// say anything now. A refusal, or an answer that makes no sense, is not silence.
    #[must_use]
    pub fn is_silence(&self) -> bool {
        let Self::Problem(problem) = self else {
            return false;
        };
        let answer = problem.received().unwrap_or(problem);
        matches!(answer.class(), Class::Halted | Class::Unavailable)
    }

    /// Reports whether K13 has something else under the same name.
    #[must_use]
    pub fn is_other(&self) -> bool {
        let Self::Problem(problem) = self else {
            return false;
        };
        let answer = problem.received().unwrap_or(problem);
        answer.has_reason("conflict.idempotency")
    }

    /// Returns what the journal says about the call.
    #[must_use]
    pub fn outcome(&self) -> Outcome {
        match self {
            Self::Invalid(_)
            | Self::Unknown(_)
            | Self::Rule(_)
            | Self::State(_)
            | Self::Destroyed(_)
            | Self::Exists(_)
            | Self::LegalHold(_) => Outcome::Denied,
            Self::Halt(_)
            | Self::Rate(_)
            | Self::Evidence(_)
            | Self::Problem(_)
            | Self::Store(_)
            | Self::Journal(_)
            | Self::Defect(_) => Outcome::Halted,
        }
    }
}

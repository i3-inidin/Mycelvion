//! Why a database did not do what it was asked to, and whether that can pass.

use std::error::Error as _;
use std::io;

use mycelvion_contract::{Catalogue, Cause, Problem};
use mycelvion_identity::Refusal;
use thiserror::Error;
use tokio_postgres::Error;

/// The classes of SQLSTATE that describe the state of the server and not a mistake of the program:
/// connection lost, transactions in each other's way, resources exhausted, shut down.
const PASSING: [&str; 5] = ["08", "40", "53", "57", "58"];

/// Why the database did not do what it was asked to.
#[derive(Debug, Error)]
pub enum Fault {
    /// It cannot be reached, gives no answer, or is busy. That can pass by itself.
    #[error("the database is away")]
    Away(#[source] Cause),
    /// It refuses the unit or a statement, or does not fit the program. Somebody has to act.
    #[error("the database does not fit the program")]
    Defect(#[source] Cause),
}

impl Fault {
    /// Says that the server gave no answer in time.
    pub(crate) fn silent() -> Self {
        Self::Away("no answer in time".into())
    }

    /// Returns the error of a component for this: the given reason, e.g. `halted.journal`, while
    /// the database is away, and an unexpected error for a defect.
    #[must_use]
    pub fn into_problem(self, catalogue: &Catalogue, away: &str) -> Problem {
        match self {
            Self::Away(_) => catalogue.problem(away).because(self),
            Self::Defect(_) => catalogue.unexpected(self),
        }
    }
}

impl From<Error> for Fault {
    fn from(error: Error) -> Self {
        if can_pass(&error) {
            Self::Away(error.into())
        } else {
            Self::Defect(error.into())
        }
    }
}

/// Tells an error that can pass by itself from a mistake.
fn can_pass(error: &Error) -> bool {
    if let Some(state) = error.code() {
        let mut classes = PASSING.iter();
        return classes.any(|class| state.code().starts_with(class));
    }
    let Some(cause) = error.source() else {
        return error.is_closed();
    };
    match cause.downcast_ref::<Refusal>() {
        Some(refusal) => matches!(refusal, Refusal::Unreachable(_) | Refusal::NoFreshList(_)),
        None => cause.is::<io::Error>(),
    }
}

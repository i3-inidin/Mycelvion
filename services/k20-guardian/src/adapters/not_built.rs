//! Stands where a part of the guardian is not built yet, and stops every request there. Nothing
//! reaches the tool as long as one check is missing.

use std::sync::Arc;

use mycelvion_callctx::{Call, Pending};
use mycelvion_contract::{Catalogue, Problem};

use crate::domain::ports::{Connection, Memory, Prohibitions, Stop, Way};
use crate::domain::rest::Asked;
use crate::domain::token::Token;

/// Says of every part that it is not built yet.
pub struct NotBuilt(Arc<Catalogue>);

impl NotBuilt {
    /// Takes the errors of the component.
    #[must_use]
    pub fn new(catalogue: Arc<Catalogue>) -> Self {
        Self(catalogue)
    }

    fn problem(&self, part: &str) -> Problem {
        let problem = self.0.problem("unavailable.not_built");
        problem.because(format!("{part}: not built yet"))
    }
}

impl Prohibitions for NotBuilt {
    fn check<'a>(
        &'a self,
        _: &'a Call,
        _: &'a Asked,
        _: &'a Token,
    ) -> Pending<'a, Result<(), Stop>> {
        Box::pin(async { Err(self.problem("prohibitions").into()) })
    }
}

impl Memory for NotBuilt {
    fn use_once<'a>(&'a self, _: &'a Token) -> Pending<'a, Result<(), Stop>> {
        Box::pin(async { Err(self.problem("memory of used tokens").into()) })
    }
}

impl Way for NotBuilt {
    fn open(&self) -> Pending<'_, Result<Box<dyn Connection>, Problem>> {
        Box::pin(async { Err(self.problem("connection to the tool")) })
    }
}

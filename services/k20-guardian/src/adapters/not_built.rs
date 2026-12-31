//! Stands where a check of the guardian is not built yet, and stops every request there. Nothing
//! reaches the tool as long as one check is missing.

use std::sync::Arc;

use mycelvion_callctx::{Call, Pending};
use mycelvion_contract::Catalogue;

use crate::domain::ports::{Prohibitions, Stop};
use crate::domain::rest::Asked;
use crate::domain::token::Token;

/// Says of a check that it is not built yet.
pub struct NotBuilt(Arc<Catalogue>);

impl NotBuilt {
    /// Takes the errors of the component.
    #[must_use]
    pub fn new(catalogue: Arc<Catalogue>) -> Self {
        Self(catalogue)
    }
}

impl Prohibitions for NotBuilt {
    fn check<'a>(
        &'a self,
        _: &'a Call,
        _: &'a Asked,
        _: &'a Token,
    ) -> Pending<'a, Result<(), Stop>> {
        let problem = self.0.problem("unavailable.not_built");
        let problem = problem.because("the prohibitions are not built yet");
        Box::pin(async { Err(problem.into()) })
    }
}

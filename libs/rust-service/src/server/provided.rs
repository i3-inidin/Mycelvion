//! Contracts with the operations that are built.

use std::collections::HashMap;
use std::sync::Arc;

use mycelvion_callctx::Pending;
use mycelvion_contract::{Contract, Problem, Unusable};

use super::{Answer, Mismatch, Request};

/// What a handler returns. A problem that is not from the component's own catalogue becomes
/// `internal.unexpected`.
pub type Outcome = Result<Answer, Problem>;

/// Does the work of one operation.
type Handler = Box<dyn Fn(Request) -> Pending<'static, Outcome> + Send + Sync>;

/// A contract with the operations that are built.
pub struct Provided {
    pub(super) contract: Contract,
    handlers: HashMap<&'static str, Handler>,
    during_halt: Vec<&'static str>,
}

impl Provided {
    /// Reads a generated contract. Nothing of it is built yet.
    ///
    /// # Errors
    ///
    /// Returns [`Unusable`] when the contract cannot be read.
    pub fn new(contract: &[u8]) -> Result<Self, Unusable> {
        Ok(Self {
            contract: Contract::load(contract)?,
            handlers: HashMap::new(),
            during_halt: Vec::new(),
        })
    }

    /// Lets a method of a service do the work of an operation.
    #[must_use]
    pub fn handle<S, H, W>(mut self, operation: &'static str, service: &Arc<S>, handler: H) -> Self
    where
        S: Send + Sync + 'static,
        H: Fn(Arc<S>, Request) -> W + Send + Sync + 'static,
        W: Future<Output = Outcome> + Send + 'static,
    {
        let (service, handler) = (Arc::clone(service), Arc::new(handler));
        let start = move |request| -> Pending<'static, Outcome> {
            let (service, handler) = (Arc::clone(&service), Arc::clone(&handler));
            Box::pin(async move { handler(service, request).await })
        };
        self.handlers.insert(operation, Box::new(start));
        self
    }

    /// Names an operation that also runs during a halt, because people need it to see or to end
    /// the halt.
    #[must_use]
    pub fn during_halt(mut self, operation: &'static str) -> Self {
        self.during_halt.push(operation);
        self
    }

    /// Reports whether an operation runs during a halt.
    pub(super) fn runs_during_halt(&self, operation: &str) -> bool {
        self.during_halt.contains(&operation)
    }

    /// Returns the work for a request, or `None` when its operation is not built.
    pub(super) fn start(&self, request: Request) -> Option<Pending<'static, Outcome>> {
        let handler = self.handlers.get(request.operation.as_str())?;
        Some(handler(request))
    }

    /// Checks that everything named here is an operation of the contract.
    pub(super) fn check(&self) -> Result<(), Mismatch> {
        for named in self.handlers.keys().chain(&self.during_halt) {
            if self.contract.operation(named).is_none() {
                let contract = self.contract.name();
                return Err(Mismatch(format!("{named} is not in {contract}")));
            }
        }
        Ok(())
    }
}

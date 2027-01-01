//! Calls other components by contract (ADR-0042). A client sends the mandatory context, checks
//! every answer against the provider's contract, keeps the origin of an error when it passes one
//! on, and shows the one predefined reaction: at most one repeat, only when the provider says after
//! which time a repeat can succeed. It never answers in place of the provider.

mod attempt;
mod events;
mod failure;
mod input;

use std::sync::Arc;
use std::time::Duration;

use bytes::Bytes;
use http::header::CONTENT_TYPE;
use http::{HeaderMap, Method, Response, StatusCode};
use http_body_util::{BodyExt, Full, LengthLimitError, Limited};
use hyper::body::Incoming;
use mycelvion_callctx::Call;
use mycelvion_contract::{Callers, Catalogue, Contract, Operation, Problem, Unusable};
use mycelvion_identity::{Refusal, Transport};
use mycelvion_wire::{Timestamp, read};
use serde::de::DeserializeOwned;
use tokio::time::{sleep, timeout};

use crate::telemetry::Telemetry;

pub use events::{Event, Events};
pub use input::Input;

/// How long one call may take when the provider has no limit of its own.
const TIMEOUT: Duration = Duration::from_secs(10);

/// The largest answer that is read.
const MAX_ANSWER: usize = 16 << 20;

/// The component that is called.
pub struct Provider {
    workload: String,
    address: String,
    contract: Contract,
    failure: &'static str,
    refusal: &'static str,
    timeout: Duration,
}

impl Provider {
    /// Describes a provider: the name in its certificate, e.g. `k13`, its https address without a
    /// path, and its generated contract.
    ///
    /// # Errors
    ///
    /// Returns [`Unusable`] when the contract cannot be read.
    pub fn new(workload: &str, address: &str, contract: &[u8]) -> Result<Self, Unusable> {
        Ok(Self {
            workload: workload.to_owned(),
            address: address.to_owned(),
            contract: Contract::load(contract)?,
            failure: failure::PROVIDER,
            refusal: failure::REFUSAL,
            timeout: TIMEOUT,
        })
    }

    /// Sets the reason the caller reports when this provider fails, e.g. `halted.evidence` for
    /// K13.
    #[must_use]
    pub fn failing_as(self, failure: &'static str) -> Self {
        Self { failure, ..self }
    }

    /// Sets the reason the caller reports when this provider refuses the call. Normally that is
    /// `forbidden.denied`, because the refusal concerns the person or agent behind the call.
    #[must_use]
    pub fn refusing_as(self, refusal: &'static str) -> Self {
        Self { refusal, ..self }
    }

    /// Limits the time of one call. The deadline of the run can be earlier.
    #[must_use]
    pub fn within(self, timeout: Duration) -> Self {
        Self { timeout, ..self }
    }

    /// Returns the name in the provider's certificate.
    #[must_use]
    pub fn workload(&self) -> &str {
        &self.workload
    }
}

/// Calls one provider.
pub struct Client {
    provider: Provider,
    transport: Transport,
    catalogue: Arc<Catalogue>,
    telemetry: Telemetry,
}

impl Client {
    /// Creates a client. The transport proves the caller's identity and checks the provider's
    /// name; the catalogue is the caller's own.
    #[must_use]
    pub fn new(provider: Provider, transport: Transport, catalogue: Arc<Catalogue>) -> Self {
        Self {
            provider,
            transport,
            catalogue,
            telemetry: Telemetry::default(),
        }
    }

    /// Measures every call from now on.
    pub(crate) fn reporting_to(self, telemetry: Telemetry) -> Self {
        Self { telemetry, ..self }
    }

    /// Sends a request and reads the answer.
    ///
    /// # Errors
    ///
    /// Every error is a problem of the caller's own catalogue; the provider's code is its origin or
    /// its newest hop.
    pub async fn call<T: DeserializeOwned>(
        &self,
        call: &Call,
        operation: &str,
        input: Input,
    ) -> Result<T, Problem> {
        let operation = self.operation(call, operation)?;
        let answer = match self.once(call, operation, &input).await {
            Err(problem) => match pause(call, operation, &input, &problem) {
                Some(wait) => {
                    sleep(wait).await;
                    self.once(call, operation, &input).await?
                }
                None => return Err(problem),
            },
            Ok(answer) => answer,
        };
        read(&answer).map_err(|error| self.bad_answer(operation, error))
    }

    /// Finds an operation that can be called without a person or agent: this client proves no
    /// access tokens.
    fn operation(&self, call: &Call, id: &str) -> Result<&Operation, Problem> {
        let mistake = |reason| Err(self.catalogue.unexpected(format!("{id} {reason}")));
        let Some(operation) = self.provider.contract.operation(id) else {
            return mistake("is not in the contract of its provider");
        };
        let needs_token = match operation.callers() {
            Callers::PersonOrAgent => true,
            Callers::ComponentOrPerson => call.token.is_some(),
            _ => false,
        };
        if needs_token {
            return mistake("needs an access token, but there is no source of tokens");
        }
        Ok(operation)
    }

    /// Sends a request one time and checks the answer.
    async fn once(
        &self,
        call: &Call,
        operation: &Operation,
        input: &Input,
    ) -> Result<Bytes, Problem> {
        let end = self.end(call);
        let ends_with_run = call.deadline == Some(end);
        let attempt = self.attempt(call, operation);
        let call = attempt.call();
        let exchange = async {
            let answer = self.send(call, operation, input, Some(end)).await?;
            let (head, body) = answer.into_parts();
            let body = self.collect(call, operation, body).await?;
            if is_error(head.status) {
                return Err(self.pass_on(operation, &head, &body, ends_with_run));
            }
            let media_type = media_type(&head.headers);
            let checked = operation.check_response(head.status, media_type, &body);
            checked.map_err(|fault| self.bad_answer(operation, fault))?;
            Ok(body)
        };
        let ended = timeout(end.since(Timestamp::now()), exchange).await;
        let ended = ended.unwrap_or_else(|_| Err(self.no_answer(call, "no answer in time")));
        attempt.end(ended)
    }

    /// Returns the time at which one call ends: never later than the caller's own deadline.
    fn end(&self, call: &Call) -> Timestamp {
        let own = Timestamp::now().after(self.provider.timeout);
        call.deadline.map_or(own, |end| end.min(own))
    }

    /// Builds and sends the request. The deadline tells the provider how long its answer is of
    /// use.
    async fn send(
        &self,
        call: &Call,
        operation: &Operation,
        input: &Input,
        deadline: Option<Timestamp>,
    ) -> Result<Response<Incoming>, Problem> {
        let request = input.request(&self.provider.address, operation);
        let request = request.map_err(|error| self.catalogue.unexpected(error))?;
        let mut request = request.map(Full::new);
        let limited = Call {
            deadline,
            ..call.clone()
        };
        let written = limited.write(request.headers_mut());
        written.map_err(|fault| self.catalogue.unexpected(fault))?;
        let answer = self.transport.request(request).await;
        answer.map_err(|error| self.no_answer(call, Refusal::behind(&error)))
    }

    /// Reads the body of an answer.
    async fn collect(
        &self,
        call: &Call,
        operation: &Operation,
        body: Incoming,
    ) -> Result<Bytes, Problem> {
        match Limited::new(body, MAX_ANSWER).collect().await {
            Ok(collected) => Ok(collected.to_bytes()),
            Err(error) if error.is::<LengthLimitError>() => {
                Err(self.bad_answer(operation, format!("more than {MAX_ANSWER} bytes")))
            }
            Err(error) => Err(self.no_answer(call, error)),
        }
    }
}

/// Returns the time before the one predefined repeat when it is due: the provider named a time
/// after which it can succeed, repeating the request cannot do anything twice, and the caller has
/// the time.
fn pause(call: &Call, operation: &Operation, input: &Input, problem: &Problem) -> Option<Duration> {
    let received = problem.received()?;
    let is_safe = *operation.method() == Method::GET || input.has_key();
    if !is_safe || !received.is_retryable() {
        return None;
    }
    let wait = received.retry_after()?;
    let is_enough = call.time_left().is_none_or(|left| left > wait);
    is_enough.then_some(wait)
}

/// Returns the media type an answer states.
fn media_type(headers: &HeaderMap) -> Option<&str> {
    headers.get(CONTENT_TYPE)?.to_str().ok()
}

/// Reports whether an answer is an error.
fn is_error(status: StatusCode) -> bool {
    status.as_u16() >= 400
}

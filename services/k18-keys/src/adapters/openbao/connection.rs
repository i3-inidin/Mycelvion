//! The way to `OpenBao`: requests of its HTTP interface with the token of the unit.

use std::fs;
use std::path::PathBuf;
use std::sync::{Mutex, PoisonError};
use std::time::Duration;

use bytes::Bytes;
use http::{HeaderValue, Method, Request, StatusCode};
use http_body_util::{BodyExt as _, Full, Limited};
use mycelvion_contract::{Cause, with_causes};
use mycelvion_identity::{Refusal, Transport};
use serde::Deserialize;
use serde::de::DeserializeOwned;
use serde_json::{Value, json};
use thiserror::Error;
use tokio::time::timeout;
use tracing::warn;

/// The time for an answer. The caller has five seconds for the whole operation, which may need two
/// requests.
const TIMEOUT: Duration = Duration::from_secs(2);

/// The largest answer that is read. The longest one describes a key with its public half.
const MAX_ANSWER: usize = 64 << 10;

/// The most characters that a reason of `OpenBao` keeps.
const MAX_REASON: usize = 200;

/// Why there is no result.
#[derive(Debug, Error)]
pub enum Fault {
    /// `OpenBao` does not answer, or with something else than an answer.
    #[error("OpenBao gives no answer that can be used")]
    Away(#[source] Cause),
    /// There is nothing under this path. `OpenBao` gives no reason for that. When a whole engine is
    /// missing, it answers with the same status and a reason.
    #[error("OpenBao has nothing there")]
    Missing,
    /// `OpenBao` answers with an error.
    #[error("OpenBao answers {status}: {reason}")]
    Refused {
        /// The status of the answer.
        status: StatusCode,
        /// What `OpenBao` says about it.
        reason: String,
    },
}

impl Fault {
    /// Reports whether `OpenBao` has answered with this status.
    pub fn is(&self, expected: StatusCode) -> bool {
        matches!(self, Self::Refused { status, .. } if *status == expected)
    }
}

/// The part of an answer that differs.
#[derive(Deserialize)]
struct Answer<T> {
    data: T,
}

/// An answer with an error.
#[derive(Deserialize)]
struct Errors {
    errors: Vec<String>,
}

/// How long the token of the unit still works, in seconds. A token without an end has only zeros.
#[derive(Deserialize)]
struct Lifetime {
    ttl: u64,
    creation_ttl: u64,
    renewable: bool,
}

/// Asks one `OpenBao`.
pub struct Connection {
    address: String,
    /// Read again for every request, so whoever replaces the token need not restart the unit.
    token: PathBuf,
    transport: Transport,
    /// Why the token could not be renewed the last time.
    unrenewed: Mutex<Option<String>>,
}

impl Connection {
    /// Prepares the way to an address with the token in a file.
    pub fn new(address: String, token: PathBuf, transport: Transport) -> Self {
        Self {
            address,
            token,
            transport,
            unrenewed: Mutex::default(),
        }
    }

    /// Asks for something and returns the data of the answer.
    pub async fn ask<T: DeserializeOwned>(
        &self,
        method: Method,
        path: &str,
        order: Option<&Value>,
    ) -> Result<T, Fault> {
        let body = self.send(method, path, order).await?;
        let answer = serde_json::from_slice(&body);
        let answer: Answer<T> = answer.map_err(|error| Fault::Away(error.into()))?;
        Ok(answer.data)
    }

    /// Sends a request and returns the body of the answer, which is empty when there is nothing to
    /// say.
    pub async fn send(
        &self,
        method: Method,
        path: &str,
        order: Option<&Value>,
    ) -> Result<Bytes, Fault> {
        let request = self.request(method, path, order).map_err(Fault::Away)?;
        let answer = timeout(TIMEOUT, self.exchange(request)).await;
        let answer = answer.map_err(|_| Fault::Away("no answer in time".into()))?;
        let (status, body) = answer.map_err(Fault::Away)?;
        if status.is_success() {
            Ok(body)
        } else if status == StatusCode::NOT_FOUND && says_nothing(&body) {
            Err(Fault::Missing)
        } else {
            let reason = reason(&body);
            Err(Fault::Refused { status, reason })
        }
    }

    fn request(
        &self,
        method: Method,
        path: &str,
        order: Option<&Value>,
    ) -> Result<Request<Full<Bytes>>, Cause> {
        let token = fs::read(&self.token)
            .map_err(|error| format!("the file with the token cannot be read: {error}"))?;
        let mut token = HeaderValue::from_bytes(token.trim_ascii())?;
        token.set_sensitive(true);
        let body = order.map_or_default(Value::to_string);
        let request = Request::builder()
            .method(method)
            .uri(format!("{}/v1/{path}", self.address))
            .header("x-vault-token", token)
            .body(Full::from(body));
        Ok(request?)
    }

    async fn exchange(&self, request: Request<Full<Bytes>>) -> Result<(StatusCode, Bytes), Cause> {
        let answer = self.transport.request(request).await;
        let answer = answer.map_err(|error| Refusal::behind(&error))?;
        let (head, body) = answer.into_parts();
        let body = Limited::new(body, MAX_ANSWER).collect().await?;
        Ok((head.status, body.to_bytes()))
    }

    /// Checks that `OpenBao` answers and knows the token of the unit, and looks after the token.
    pub async fn check(&self) -> Result<(), Fault> {
        let path = "auth/token/lookup-self";
        let token: Lifetime = self.ask(Method::GET, path, None).await?;
        let failure = if token.ttl >= token.creation_ttl / 2 {
            None
        } else if token.renewable {
            let path = "auth/token/renew-self";
            let renewed = self.send(Method::POST, path, Some(&json!({}))).await;
            renewed.err().map(|fault| with_causes(&fault))
        } else {
            Some("it is not renewable".to_owned())
        };
        self.note(failure);
        Ok(())
    }

    /// Tells once when the token cannot be renewed. It still works, so nothing stops yet.
    fn note(&self, failure: Option<String>) {
        let known = self.unrenewed.lock();
        let mut known = known.unwrap_or_else(PoisonError::into_inner);
        if let Some(error) = &failure
            && *known != failure
        {
            warn!(error, "the token for the key store cannot be renewed");
        }
        *known = failure;
    }
}

/// Reports whether `OpenBao` itself has answered and names no error. Whatever stands in between,
/// such as a proxy, answers in another form.
fn says_nothing(body: &[u8]) -> bool {
    serde_json::from_slice(body).is_ok_and(|answer: Errors| answer.errors.is_empty())
}

/// Returns what an answer says about an error.
fn reason(body: &[u8]) -> String {
    let errors = serde_json::from_slice(body).map(|errors: Errors| errors.errors.join("; "));
    let reason = errors.unwrap_or_default();
    reason.chars().take(MAX_REASON).collect()
}

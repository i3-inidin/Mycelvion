//! Problems as HTTP answers (`application/problem+json`, RFC 9457).

use std::time::Duration;

use bytes::Bytes;
use http::header::{CACHE_CONTROL, CONTENT_TYPE, RETRY_AFTER, X_CONTENT_TYPE_OPTIONS};
use http::{HeaderMap, HeaderValue, Response, StatusCode};
use mycelvion_wire::read;

use crate::problem::{Class, Content, Sent};
use crate::{Alert, Problem};

/// The media type of a problem.
pub(crate) const PROBLEM: &str = "application/problem+json";

/// The size of an error answer that is read.
const MAX_BODY: usize = 64 << 10;

/// An error answer is not a well-formed problem, so nobody can act on it.
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
#[error("the answer with status {status} is not a problem: {reason}")]
pub struct NotAProblem {
    status: StatusCode,
    reason: String,
}

impl Problem {
    /// Returns the problem as the answer to a request.
    #[must_use]
    pub fn answer(&self) -> Response<Bytes> {
        // The body consists of texts, numbers and truth values, so writing it cannot fail.
        let body = serde_json::to_vec(&self.0.sent).unwrap_or_default();
        let mut answer = Response::new(Bytes::from(body));
        *answer.status_mut() = self.status();
        let headers = answer.headers_mut();
        headers.insert(CONTENT_TYPE, HeaderValue::from_static(PROBLEM));
        headers.insert(CACHE_CONTROL, HeaderValue::from_static("no-store"));
        headers.insert(X_CONTENT_TYPE_OPTIONS, HeaderValue::from_static("nosniff"));
        if let Some(wait) = self.retry_after() {
            // Never fewer seconds than asked for.
            let seconds = wait.as_secs() + u64::from(wait.subsec_nanos() > 0);
            headers.insert(RETRY_AFTER, HeaderValue::from(seconds));
        }
        answer
    }

    /// Reports whether an answer says that it is a problem.
    #[must_use]
    pub fn is_announced(headers: &HeaderMap) -> bool {
        let content_type = text(headers, &CONTENT_TYPE).and_then(|text| text.split(';').next());
        content_type.is_some_and(|text| text.trim().eq_ignore_ascii_case(PROBLEM))
    }

    /// Reads the problem in an answer.
    ///
    /// # Errors
    ///
    /// Returns [`NotAProblem`] for every other answer. The caller treats that as an answer that
    /// breaks the contract, never as success.
    pub fn read(status: StatusCode, headers: &HeaderMap, body: &[u8]) -> Result<Self, NotAProblem> {
        let refused = |reason: &str| NotAProblem {
            status,
            reason: reason.to_owned(),
        };
        if !Self::is_announced(headers) {
            return Err(refused("its content type is another one"));
        }
        if body.len() > MAX_BODY {
            return Err(refused("it is too long"));
        }
        let sent: Sent = read(body).map_err(|error| refused(&error.to_string()))?;
        let class = class_of(&sent.code).ok_or_else(|| refused("its code has another form"))?;
        if sent.status != status.as_u16() {
            return Err(refused("it names another status"));
        }
        let seconds = text(headers, &RETRY_AFTER).and_then(|text| text.parse().ok());
        Ok(Self(Box::new(Content {
            sent,
            status,
            class,
            retry_after: seconds.filter(|wait| *wait > 0).map(Duration::from_secs),
            cause: None,
            provider: None,
            alert: Alert::Page,
        })))
    }
}

/// Reads the class out of a code `<component>.<class>.<reason>`.
fn class_of(code: &str) -> Option<Class> {
    let (component, own) = code.split_once('.')?;
    let number = component.strip_prefix('k')?;
    let is_number = number.len() == 2 && number.bytes().all(|octet| octet.is_ascii_digit());
    Class::of(own).filter(|_| is_number)
}

/// Returns a header that consists of visible ASCII characters.
fn text<'a>(headers: &'a HeaderMap, name: &http::HeaderName) -> Option<&'a str> {
    headers.get(name)?.to_str().ok()
}

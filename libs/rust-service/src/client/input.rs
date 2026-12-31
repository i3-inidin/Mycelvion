//! The parts of a request to another component.

use bytes::Bytes;
use http::header::CONTENT_TYPE;
use http::{HeaderName, HeaderValue, Request};
use mycelvion_contract::{Cause, Operation};
use serde::Serialize;

/// Names a request, so that a repeat of it does nothing twice.
const KEY: HeaderName = HeaderName::from_static("idempotency-key");

/// The parts of a request.
#[derive(Debug, Default)]
pub struct Input {
    path: Vec<(&'static str, String)>,
    query: Vec<(&'static str, String)>,
    key: Option<String>,
    body: Option<Result<Bytes, serde_json::Error>>,
}

impl Input {
    /// Returns a request without parameters and body.
    #[must_use]
    pub fn new() -> Self {
        Self::default()
    }

    /// Sets a value in the path.
    #[must_use]
    pub fn path(mut self, name: &'static str, value: impl Into<String>) -> Self {
        self.path.push((name, value.into()));
        self
    }

    /// Adds a query parameter.
    #[must_use]
    pub fn query(mut self, name: &'static str, value: impl Into<String>) -> Self {
        self.query.push((name, value.into()));
        self
    }

    /// Names the request, so that a repeat of it does nothing twice.
    #[must_use]
    pub fn named(mut self, key: impl Into<String>) -> Self {
        self.key = Some(key.into());
        self
    }

    /// Sets the body. It is written once, so that a repeat sends the same bytes.
    #[must_use]
    pub fn json(mut self, value: &impl Serialize) -> Self {
        self.body = Some(serde_json::to_vec(value).map(Bytes::from));
        self
    }

    /// Reports whether the request has a name.
    pub(super) fn has_key(&self) -> bool {
        self.key.is_some()
    }

    /// Returns the request for an operation of the provider at an address.
    pub(super) fn request(
        &self,
        address: &str,
        operation: &Operation,
    ) -> Result<Request<Bytes>, Cause> {
        let path: Vec<_> = self.path.iter().map(borrowed).collect();
        let query: Vec<_> = self.query.iter().map(borrowed).collect();
        let target = operation.address(&path, &query)?;
        let mut request = Request::new(Bytes::new());
        *request.method_mut() = operation.method().clone();
        *request.uri_mut() = format!("{address}{target}").parse()?;
        if let Some(key) = &self.key {
            let key = HeaderValue::from_str(key)?;
            request.headers_mut().insert(KEY, key);
        }
        match &self.body {
            None => {}
            Some(Ok(body)) => {
                let json = HeaderValue::from_static("application/json");
                request.headers_mut().insert(CONTENT_TYPE, json);
                *request.body_mut() = body.clone();
            }
            Some(Err(error)) => return Err(format!("request cannot be written: {error}").into()),
        }
        Ok(request)
    }
}

fn borrowed<'a>((name, value): &'a (&'static str, String)) -> (&'a str, &'a str) {
    (name, value)
}

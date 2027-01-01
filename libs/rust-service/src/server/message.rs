//! Requests as handlers see them, answers as they return them, and the checks at both ends.

use std::collections::HashMap;
use std::time::Duration;

use bytes::Bytes;
use http::header::{CACHE_CONTROL, CONTENT_TYPE, X_CONTENT_TYPE_OPTIONS};
use http::request::Parts;
use http::{HeaderMap, HeaderName, HeaderValue, Response, StatusCode};
use http_body::Body;
use http_body_util::{BodyExt, Full, LengthLimitError, Limited};
use mycelvion_callctx::Call;
use mycelvion_contract::{Catalogue, Cause, Operation, Problem, query};
use mycelvion_wire::{Malformed, read as parse};
use serde::Serialize;
use serde::de::DeserializeOwned;
use serde_json::Value;
use tokio::time::timeout;

/// The limits of a request; every server has limits (guideline 6, interface catalogue 3).
const MAX_BODY: usize = 1 << 20;
const MAX_HEADER: usize = 16 << 10;
const READ: Duration = Duration::from_secs(30);

/// The number of places that an answer names at most.
const MAX_PLACES: usize = 5;

/// Why a body could not be read although it matches its contract.
#[derive(Debug, thiserror::Error)]
pub enum Unread {
    /// Whole numbers are written like `2.0` or `2e0`, here with their places as JSON pointers. JSON
    /// Schema takes them for integers, the types of Rust do not. That is a mistake of the caller.
    #[error("a value in the body is malformed: {0}")]
    Number(String),
    /// The type asks for more than the contract promises. That is a defect of the component.
    #[error(transparent)]
    Type(#[from] Malformed),
}

impl Unread {
    /// Returns the problem for the caller.
    #[must_use]
    pub fn problem(self, catalogue: &Catalogue) -> Problem {
        match self {
            Self::Number(_) => {
                let problem = catalogue.problem("invalid.request");
                problem.with_detail(self.to_string())
            }
            Self::Type(error) => catalogue.unexpected(error),
        }
    }
}

/// A request that passed every check. Its parameters and its body match the contract.
#[derive(Debug, Clone)]
pub struct Request {
    /// The `operationId`.
    pub operation: String,
    /// Who calls, why, and in which run.
    pub call: Call,
    /// The headers.
    pub headers: HeaderMap,
    /// The body as it was sent.
    pub body: Bytes,
    path: HashMap<String, String>,
    query: Vec<(String, String)>,
}

impl Request {
    /// Reads the JSON body.
    ///
    /// # Errors
    ///
    /// Returns [`Unread`], which [`Unread::problem`] turns into the problem for the caller.
    pub fn read<T: DeserializeOwned>(&self) -> Result<T, Unread> {
        let body: Value = parse(&self.body)?;
        // The text of the error could quote the value, so it is left out.
        T::deserialize(&body).map_err(|_| {
            // The error does not say which value it is about. So a defect of ours is taken for a
            // mistake of the caller if the same body also has a number such as 2.0.
            let mut places = Vec::new();
            fractions(&body, "", &mut places);
            if places.is_empty() {
                Unread::Type(Malformed::new("JSON value"))
            } else {
                Unread::Number(places.join(", "))
            }
        })
    }

    /// Returns a value from the path. The contract says which there are.
    #[must_use]
    pub fn path(&self, name: &str) -> Option<&str> {
        self.path.get(name).map(String::as_str)
    }

    /// Returns the first query parameter with a name.
    #[must_use]
    pub fn query(&self, name: &str) -> Option<&str> {
        let found = self.query.iter().find(|(other, _)| other == name);
        found.map(|(_, value)| value.as_str())
    }
}

/// Collects the places of whole numbers that are written with a fraction or an exponent.
fn fractions(value: &Value, place: &str, found: &mut Vec<String>) {
    if found.len() == MAX_PLACES {
        return;
    }
    match value {
        Value::Number(number) => {
            let size = number.as_f64().filter(|_| number.is_f64());
            if size.is_some_and(|size| size.fract() == 0.0) {
                found.push(place.to_owned());
            }
        }
        Value::Array(items) => {
            for (index, item) in items.iter().enumerate() {
                fractions(item, &format!("{place}/{index}"), found);
            }
        }
        Value::Object(members) => {
            for (name, member) in members {
                let name = name.replace('~', "~0").replace('/', "~1");
                fractions(member, &format!("{place}/{name}"), found);
            }
        }
        _ => {}
    }
}

/// Checks headers, parameters and body of a request against the contract. The error is a text for
/// the caller; it names what does not fit, never its value.
pub(super) async fn read<B>(
    operation: &Operation,
    head: Parts,
    body: B,
    path: HashMap<String, String>,
    call: Call,
) -> Result<Request, String>
where
    B: Body<Data = Bytes> + Send,
    B::Error: Into<Cause>,
{
    let headers = head.headers;
    let mut too_long = headers.iter().filter(|(_, value)| value.len() > MAX_HEADER);
    if let Some((name, _)) = too_long.next() {
        return Err(format!("header {name} is longer than 16 KB"));
    }
    let given = query(head.uri.query().unwrap_or_default());
    let query = given.ok_or_else(|| "query cannot be read".to_owned())?;
    let parameters = operation.check_parameters(&path, &query, &headers);
    parameters.map_err(|fault| fault.to_string())?;
    let body = collect(body).await?;
    let content_type = headers.get(CONTENT_TYPE);
    let content_type = content_type.and_then(|value| value.to_str().ok());
    let checked = operation.check_request(content_type, &body);
    checked.map_err(|fault| fault.to_string())?;
    Ok(Request {
        operation: operation.id().to_owned(),
        call,
        headers,
        body,
        path,
        query,
    })
}

/// Reads a body within the limits of size and time.
async fn collect<B>(body: B) -> Result<Bytes, String>
where
    B: Body<Data = Bytes> + Send,
    B::Error: Into<Cause>,
{
    match timeout(READ, Limited::new(body, MAX_BODY).collect()).await {
        Ok(Ok(collected)) => Ok(collected.to_bytes()),
        Ok(Err(error)) if error.is::<LengthLimitError>() => {
            Err(format!("body is larger than {MAX_BODY} bytes"))
        }
        Ok(Err(_)) => Err("body cannot be read".to_owned()),
        Err(_) => Err("body did not arrive in time".to_owned()),
    }
}

/// What a handler returns when it could do its work.
#[derive(Debug)]
pub struct Answer {
    status: StatusCode,
    headers: HeaderMap,
    body: Result<Bytes, serde_json::Error>,
}

impl Answer {
    /// Answers with a value as JSON.
    #[must_use]
    pub fn json(status: StatusCode, value: &impl Serialize) -> Self {
        Self::of(status, "application/json", value)
    }

    /// Answers with a value as JSON of a media type of its own, e.g.
    /// `application/jwk-set+json`.
    #[must_use]
    pub fn of(status: StatusCode, media_type: &'static str, value: &impl Serialize) -> Self {
        let body = serde_json::to_vec(value).map(Bytes::from);
        let content_type = HeaderValue::from_static(media_type);
        Self {
            headers: HeaderMap::from_iter([(CONTENT_TYPE, content_type)]),
            status,
            body,
        }
    }

    /// Answers without a body.
    #[must_use]
    pub fn empty(status: StatusCode) -> Self {
        Self {
            status,
            headers: HeaderMap::new(),
            body: Ok(Bytes::new()),
        }
    }

    /// Adds a header.
    #[must_use]
    pub fn with_header(mut self, name: HeaderName, value: HeaderValue) -> Self {
        self.headers.insert(name, value);
        self
    }

    /// Returns the HTTP status.
    #[must_use]
    pub fn status(&self) -> StatusCode {
        self.status
    }

    /// Checks the answer against the contract. A provider that breaks its own contract is an error
    /// here, before any caller sees it.
    pub(super) fn check(&self, operation: &Operation) -> Result<(), String> {
        let id = operation.id();
        let body = self.body.as_ref();
        let body = body.map_err(|error| format!("answer of {id} cannot be written: {error}"))?;
        let content_type = self.headers.get(CONTENT_TYPE);
        let content_type = content_type.and_then(|value| value.to_str().ok());
        let checked = operation.check_response(self.status, content_type, body);
        checked.map_err(|fault| format!("answer of {id}: {fault}"))
    }

    /// Returns a checked answer in the form the connection sends. The component's own headers win
    /// over the general ones.
    pub(super) fn into_response(self) -> Response<Full<Bytes>> {
        let mut response = Response::new(Full::new(self.body.unwrap_or_default()));
        *response.status_mut() = self.status;
        let headers = response.headers_mut();
        headers.insert(CACHE_CONTROL, HeaderValue::from_static("no-store"));
        headers.insert(X_CONTENT_TYPE_OPTIONS, HeaderValue::from_static("nosniff"));
        for (name, value) in &self.headers {
            headers.insert(name, value.clone());
        }
        response
    }
}

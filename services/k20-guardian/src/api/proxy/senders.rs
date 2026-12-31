//! Who may send requests to the tool, and what they have to know to write one (K20 LLD 2.3;
//! contract k20.routes.v1).

use bytes::Bytes;
use http::header::CONTENT_TYPE;
use http::request::Parts;
use http::{HeaderMap, HeaderValue, Method, Response};
use http_body_util::Full;
use mycelvion_service::Visit;
use serde::Serialize;

use super::{HEADER, Proxy, Told, told};
use crate::config::Document;
use crate::domain::route;
use crate::domain::token::Tool;

/// The name of the question in log, evidence and measurements.
const OPERATION: &str = "routes";

/// The units that may send, and the answer to their question.
pub struct Senders {
    /// The names in their certificates.
    names: Vec<String>,
    /// The JSON text of the answer. It stays the same as long as the unit runs.
    guide: Bytes,
}

/// What a sender has to know. Where the tool is and what it calls its targets is not among it.
#[derive(Serialize)]
struct Guide<'a> {
    tool: &'a Tool,
    credential_header: &'a str,
    #[serde(skip_serializing_if = "Option::is_none")]
    idempotency_header: Option<&'a str>,
    #[serde(skip_serializing_if = "Option::is_none")]
    correlation_header: Option<&'a str>,
    routes: &'a [route::Description],
}

impl Senders {
    /// Takes from the document who may send and what they have to know.
    ///
    /// # Errors
    ///
    /// Returns an error when the answer cannot be written as JSON.
    pub fn new(document: &Document) -> Result<Self, serde_json::Error> {
        let rest = &document.rest;
        let guide = Guide {
            tool: &document.tool,
            credential_header: &rest.credential_header,
            idempotency_header: rest.idempotency_header.as_deref(),
            correlation_header: rest.correlation_header.as_deref(),
            routes: &rest.routes,
        };
        Ok(Self {
            names: document.senders.clone(),
            guide: serde_json::to_vec(&guide)?.into(),
        })
    }

    /// Reports whether a unit may send.
    pub(super) fn has(&self, name: &str) -> bool {
        self.names.iter().any(|known| known == name)
    }

    /// Returns the answer to the question.
    pub(super) fn guide(&self) -> Told {
        let mut answer = Response::new(Full::new(self.guide.clone()));
        for (name, value) in [(CONTENT_TYPE, "application/json"), (HEADER, "routes")] {
            let value = HeaderValue::from_static(value);
            answer.headers_mut().insert(name, value);
        }
        answer
    }
}

/// Reports whether somebody asks for the routes. No route has the method GET or an empty path, so
/// this is never a request for the tool.
pub(super) fn is_question(head: &Parts) -> bool {
    head.method == Method::GET && head.uri.path() == "/" && head.uri.query().is_none()
}

impl Proxy {
    /// Tells a sender which requests the guardian takes. A halt stops this like everything else.
    pub(super) async fn tell(&self, caller: Option<&str>, headers: &HeaderMap) -> Told {
        let mut visit = Visit::new(OPERATION, caller);
        let admitted = self.admit(&mut visit, headers);
        match admitted.and_then(|(call, _place)| self.guard.is_open(&call)) {
            Ok(()) => {
                let answer = self.senders.guide();
                self.accounts.answered(&visit, answer.status());
                answer
            }
            Err(problem) => {
                let problem = self.accounts.record(&visit, problem).await;
                self.accounts.failed(&visit, &problem);
                told(&problem, None, "stopped")
            }
        }
    }
}

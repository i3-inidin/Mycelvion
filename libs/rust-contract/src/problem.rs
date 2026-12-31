//! Errors as they travel between components, with the chain back to their origin (ADR-0042, 1).

use std::error::Error;
use std::fmt;
use std::time::Duration;

use http::StatusCode;
use mycelvion_wire::EvidenceRef;
use serde::{Deserialize, Serialize};

use crate::{Alert, Entry};

/// The length of a chain; a longer one means that components call in a circle.
const MAX_HOPS: usize = 16;

/// The exact reason of an error. It stays in the component.
pub type Cause = Box<dyn Error + Send + Sync>;

/// The only part of an error that leaves the installation (interface catalogue 5).
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum Class {
    /// A right, a rule or a decision does not allow the call.
    Forbidden,
    /// Something a safe answer needs is missing, so the component gives none.
    Halted,
    /// The request is not one the operation takes.
    Invalid,
    /// The answer may be possible later.
    Unavailable,
    /// The request does not fit the state.
    Conflict,
    /// The component is at fault.
    Internal,
}

impl Class {
    /// Reads the class out of a code `<class>.<reason>`.
    pub(crate) fn of(code: &str) -> Option<Self> {
        let (class, reason) = code.split_once('.')?;
        let is_word =
            |octet: u8| octet.is_ascii_lowercase() || octet.is_ascii_digit() || octet == b'_';
        if reason.is_empty() || !reason.bytes().all(is_word) {
            return None;
        }
        match class {
            "forbidden" => Some(Self::Forbidden),
            "halted" => Some(Self::Halted),
            "invalid" => Some(Self::Invalid),
            "unavailable" => Some(Self::Unavailable),
            "conflict" => Some(Self::Conflict),
            "internal" => Some(Self::Internal),
            _ => None,
        }
    }
}

/// The first cause of an error that was passed on.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct Origin {
    /// The code of the component where the error began.
    pub code: String,
    /// The entry in the evidence chain that holds the reason.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub evidence: Option<EvidenceRef>,
}

/// One component that failed on the way back, as its caller saw it.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct Hop {
    /// The name in the certificate of the component that was called.
    pub component: String,
    /// The `operationId` that was called.
    pub operation: String,
    /// The code the component answered with.
    pub code: String,
}

/// An error as it travels between components (common.yaml, `Problem`). It is made by a
/// [`Catalogue`](crate::Catalogue) or read from an answer. As a text it is meant for logs.
#[derive(Debug)]
pub struct Problem(pub(crate) Box<Content>);

/// A problem with what stays in the component.
#[derive(Debug)]
pub(crate) struct Content {
    pub(crate) sent: Sent,
    pub(crate) status: StatusCode,
    pub(crate) class: Class,
    /// Travels as the header `Retry-After`.
    pub(crate) retry_after: Option<Duration>,
    pub(crate) cause: Option<Cause>,
    pub(crate) provider: Option<String>,
    pub(crate) alert: Alert,
}

/// The body of an error answer.
#[derive(Debug, Serialize, Deserialize)]
pub(crate) struct Sent {
    #[serde(rename = "type")]
    pub(crate) kind: String,
    pub(crate) title: String,
    pub(crate) status: u16,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub(crate) detail: Option<String>,
    pub(crate) code: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub(crate) class: Option<Class>,
    pub(crate) retryable: bool,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub(crate) evidence: Option<EvidenceRef>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub(crate) origin: Option<Origin>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub(crate) hops: Vec<Hop>,
}

impl Problem {
    /// Makes the problem of a component for an entry of its catalogue.
    pub(crate) fn new(component: &str, entry: &Entry) -> Self {
        let class = entry.code.split('.').next().unwrap_or_default();
        let sent = Sent {
            kind: format!("urn:mycelvion:problem:{class}"),
            title: entry.title.clone(),
            status: entry.status.as_u16(),
            detail: None,
            code: format!("{component}.{}", entry.code),
            class: Some(entry.class),
            retryable: entry.is_retryable,
            evidence: None,
            origin: None,
            hops: Vec::new(),
        };
        Self(Box::new(Content {
            sent,
            status: entry.status,
            class: entry.class,
            retry_after: entry.wait,
            cause: None,
            provider: None,
            alert: entry.alert,
        }))
    }

    /// Records the exact cause for the log. It is never sent.
    #[must_use]
    pub fn because(mut self, cause: impl Into<Cause>) -> Self {
        self.0.cause = Some(cause.into());
        self
    }

    /// Names the component whose failure led to the problem, by the name in its certificate. It is
    /// never sent: the caller learns the way of an error from its hops.
    #[must_use]
    pub fn with_provider(mut self, component: &str) -> Self {
        self.0.provider = Some(component.to_owned());
        self
    }

    /// Sets a text for the caller. It must not contain content, names, or the reason of a denial
    /// (interface catalogue 5).
    #[must_use]
    pub fn with_detail(mut self, detail: impl Into<String>) -> Self {
        self.0.sent.detail = Some(detail.into());
        self
    }

    /// Refers to the entry that records the error in the evidence chain.
    #[must_use]
    pub fn with_evidence(mut self, evidence: EvidenceRef) -> Self {
        self.0.sent.evidence = Some(evidence);
        self
    }

    /// Tells the caller how long to wait before a repeat can succeed.
    #[must_use]
    pub fn with_retry_after(mut self, wait: Duration) -> Self {
        self.0.retry_after = Some(wait);
        self
    }

    /// Records that the problem exists because a provider answered with another one: the origin
    /// stays, and the provider's operation and code become the newest hop.
    #[must_use]
    pub fn via(mut self, component: &str, operation: &str, received: Self) -> Self {
        let mut hops = received.0.sent.hops.clone();
        hops.push(Hop {
            component: component.to_owned(),
            operation: operation.to_owned(),
            code: received.code().to_owned(),
        });
        hops.truncate(MAX_HOPS);
        self.0.sent.hops = hops;
        self.0.sent.origin = Some(received.origin());
        self.with_provider(component).because(received)
    }

    /// Returns the HTTP status.
    #[must_use]
    pub fn status(&self) -> StatusCode {
        self.0.status
    }

    /// Returns the code, e.g. `k18.halted.store`.
    #[must_use]
    pub fn code(&self) -> &str {
        &self.0.sent.code
    }

    /// Returns the class of the code.
    #[must_use]
    pub fn class(&self) -> Class {
        self.0.class
    }

    /// Reports whether the code is `<class>.<reason>`, whatever the component.
    #[must_use]
    pub fn has_reason(&self, reason: &str) -> bool {
        let own = self.code().split_once('.').map(|(_, own)| own);
        own == Some(reason)
    }

    /// Returns the text for the caller.
    #[must_use]
    pub fn detail(&self) -> Option<&str> {
        self.0.sent.detail.as_deref()
    }

    /// Reports whether the same request can succeed later.
    #[must_use]
    pub fn is_retryable(&self) -> bool {
        self.0.sent.retryable
    }

    /// Returns what K15 does with the error. An answer of another component does not say it, and
    /// an error without a level needs somebody who looks at it.
    #[must_use]
    pub fn alert(&self) -> Alert {
        self.0.alert
    }

    /// Returns the time after which a repeat can succeed.
    #[must_use]
    pub fn retry_after(&self) -> Option<Duration> {
        self.0.retry_after
    }

    /// Returns the entry in the evidence chain that records the error.
    #[must_use]
    pub fn evidence(&self) -> Option<&EvidenceRef> {
        self.0.sent.evidence.as_ref()
    }

    /// Returns the origin of the error: the recorded one, or this problem itself.
    #[must_use]
    pub fn origin(&self) -> Origin {
        self.0.sent.origin.clone().unwrap_or_else(|| Origin {
            code: self.code().to_owned(),
            evidence: self.evidence().cloned(),
        })
    }

    /// Returns the way back from the origin, nearest to the origin first. It is empty when the
    /// error began in the component that reports it.
    #[must_use]
    pub fn hops(&self) -> &[Hop] {
        &self.0.sent.hops
    }

    /// Returns the component whose failure led to the problem, or `None` when the reason is the
    /// component's own.
    #[must_use]
    pub fn provider(&self) -> Option<&str> {
        self.0.provider.as_deref()
    }

    /// Returns the provider's own answer behind this problem, for callers that handle a refusal
    /// such as a conflict themselves.
    #[must_use]
    pub fn received(&self) -> Option<&Self> {
        self.source()?.downcast_ref()
    }
}

impl fmt::Display for Problem {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter.write_str(self.code())?;
        match self.detail() {
            Some(detail) => write!(formatter, " ({detail})"),
            None => Ok(()),
        }
    }
}

impl Error for Problem {
    fn source(&self) -> Option<&(dyn Error + 'static)> {
        let cause: &(dyn Error + 'static) = self.0.cause.as_deref()?;
        Some(cause)
    }
}

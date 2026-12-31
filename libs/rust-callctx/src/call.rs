//! Purpose, run, trace and deadline of a call: reading, writing and passing on.

use std::fmt;
use std::sync::Arc;
use std::time::Duration;

use http::{HeaderMap, HeaderName, HeaderValue};
use mycelvion_wire::{Id, Timestamp};

use crate::Token;

/// Why a component calls, e.g. `answer-question`.
pub const PURPOSE: HeaderName = HeaderName::from_static("mycelvion-purpose");
/// The question, action or background job a call belongs to.
pub const RUN: HeaderName = HeaderName::from_static("mycelvion-run");
/// The W3C trace context.
pub const TRACE: HeaderName = HeaderName::from_static("traceparent");
/// The time until which the caller can use the answer.
pub const DEADLINE: HeaderName = HeaderName::from_static("mycelvion-deadline");

/// The longest purpose.
const MAX_PURPOSE: usize = 64;

/// The mandatory context is missing or malformed. The text names the header, never its value.
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
#[error("{header} {reason}")]
pub struct ContextFault {
    header: HeaderName,
    reason: &'static str,
}

impl ContextFault {
    fn malformed(header: HeaderName) -> Self {
        Self {
            header,
            reason: "is malformed",
        }
    }
}

/// A W3C trace context without vendor state. It holds no content.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Trace {
    id: String,
    parent: Option<String>,
    step: String,
    flags: String,
}

impl Trace {
    /// Starts a trace.
    fn start() -> Self {
        Self {
            id: digits(),
            parent: None,
            step: new_step(),
            flags: "00".to_owned(),
        }
    }

    /// Reads the header of version 00. The request that carries it is a step of its own.
    fn parse(text: &str) -> Option<Self> {
        let parts: Vec<&str> = text.split('-').collect();
        let ["00", id, parent, flags] = parts[..] else {
            return None;
        };
        let is_hex = |octet: u8| matches!(octet, b'0'..=b'9' | b'a'..=b'f');
        let is_number = |text: &str, length| text.len() == length && text.bytes().all(is_hex);
        let is_set = |text: &str| text.bytes().any(|digit| digit != b'0');
        let is_whole = is_number(id, 32) && is_number(parent, 16) && is_number(flags, 2);
        (is_whole && is_set(id) && is_set(parent)).then(|| Self {
            id: id.to_owned(),
            parent: Some(parent.to_owned()),
            step: new_step(),
            flags: flags.to_owned(),
        })
    }

    /// Returns the identifier that all calls of a trace share.
    #[must_use]
    pub fn id(&self) -> &str {
        &self.id
    }

    /// Returns the step that led to this one. The first step of a trace has none.
    #[must_use]
    pub fn parent(&self) -> Option<&str> {
        self.parent.as_deref()
    }

    /// Returns this step.
    #[must_use]
    pub fn step(&self) -> &str {
        &self.step
    }

    /// Returns the trace of a step that follows from this one, e.g. a call to another component.
    #[must_use]
    pub fn next_step(&self) -> Self {
        Self {
            id: self.id.clone(),
            parent: Some(self.step.clone()),
            step: new_step(),
            flags: self.flags.clone(),
        }
    }
}

impl fmt::Display for Trace {
    /// Writes the header that tells the next component which step has led to it.
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(formatter, "00-{}-{}-{}", self.id, self.step, self.flags)
    }
}

/// Returns the identifier of a new step.
fn new_step() -> String {
    digits().split_off(16)
}

/// Returns 32 hexadecimal digits that nobody has used before. The last 16 are random.
fn digits() -> String {
    Id::generate().as_str().replace('-', "")
}

/// The context of one call.
#[derive(Debug, Clone)]
pub struct Call {
    /// The name in the caller's certificate, e.g. `k09-connector-graph`, or `None` for an
    /// anonymous call. It comes from the connection, never from a header.
    pub caller: Option<String>,
    /// Why the caller calls.
    pub purpose: String,
    /// The question, action or background job the call belongs to.
    pub run: Id,
    /// The trace of the call, and which step of it the call is.
    pub trace: Trace,
    /// The time until which the caller can use the answer.
    pub deadline: Option<Timestamp>,
    /// Set when a person or an agent is behind the call.
    pub token: Option<Arc<Token>>,
}

impl Call {
    /// Starts a run: a question, an action or a background job.
    #[must_use]
    pub fn start(purpose: &str) -> Self {
        Self {
            caller: None,
            purpose: purpose.to_owned(),
            run: Id::generate(),
            trace: Trace::start(),
            deadline: None,
            token: None,
        }
    }

    /// Reads the context in the headers of a request. Purpose, run and trace are mandatory.
    ///
    /// # Errors
    ///
    /// Returns which header is missing, given twice or malformed.
    pub fn read(headers: &HeaderMap) -> Result<Self, ContextFault> {
        let purpose = single(headers, PURPOSE)?;
        if !is_purpose(purpose) {
            return Err(ContextFault::malformed(PURPOSE));
        }
        let run = Id::parse(single(headers, RUN)?);
        let run = run.map_err(|_| ContextFault::malformed(RUN))?;
        let trace = Trace::parse(single(headers, TRACE)?);
        let trace = trace.ok_or_else(|| ContextFault::malformed(TRACE))?;
        let deadline = if headers.contains_key(DEADLINE) {
            let end = Timestamp::parse(single(headers, DEADLINE)?);
            Some(end.map_err(|_| ContextFault::malformed(DEADLINE))?)
        } else {
            None
        };
        Ok(Self {
            caller: None,
            purpose: purpose.to_owned(),
            run,
            trace,
            deadline,
            token: None,
        })
    }

    /// Sets the headers for a call to the next component, which becomes a step below this one. The
    /// token is not passed on: it is bound to its audience and to the caller's key.
    ///
    /// # Errors
    ///
    /// Returns [`ContextFault`] when the program made up a purpose that has not the form of one.
    pub fn write(&self, headers: &mut HeaderMap) -> Result<(), ContextFault> {
        if !is_purpose(&self.purpose) {
            return Err(ContextFault::malformed(PURPOSE));
        }
        let mut set = |header: HeaderName, text: &str| -> Result<(), ContextFault> {
            let value = HeaderValue::from_str(text);
            let value = value.map_err(|_| ContextFault::malformed(header.clone()))?;
            headers.insert(header, value);
            Ok(())
        };
        set(PURPOSE, &self.purpose)?;
        set(RUN, self.run.as_str())?;
        set(TRACE, &self.trace.to_string())?;
        match self.deadline {
            Some(deadline) => set(DEADLINE, &deadline.to_string()),
            None => Ok(()),
        }
    }

    /// Returns the context for a call that a component makes for itself in the same run: without
    /// the token of the person or agent behind it. The callee then decides by the certificate.
    #[must_use]
    pub fn on_own_account(&self) -> Self {
        Self {
            token: None,
            ..self.clone()
        }
    }

    /// Returns the time that is left until the deadline, or `None` when there is no deadline.
    #[must_use]
    pub fn time_left(&self) -> Option<Duration> {
        self.deadline.map(|end| end.since(Timestamp::now()))
    }
}

/// Returns a header that must be there exactly once.
fn single(headers: &HeaderMap, header: HeaderName) -> Result<&str, ContextFault> {
    let mut values = headers.get_all(&header).iter();
    let reason = match (values.next(), values.next()) {
        (Some(value), None) if !value.is_empty() => match value.to_str() {
            Ok(text) => return Ok(text),
            Err(_) => "is malformed",
        },
        (Some(_), Some(_)) => "is given more than once",
        _ => "is missing",
    };
    Err(ContextFault { header, reason })
}

/// Reports whether a text consists of words such as `system.halt-state`.
fn is_purpose(text: &str) -> bool {
    let is_word = |word: &str| {
        word.starts_with(|first: char| first.is_ascii_lowercase())
            && word
                .bytes()
                .all(|octet| matches!(octet, b'a'..=b'z' | b'0'..=b'9' | b'-'))
    };
    text.len() <= MAX_PURPOSE && text.split('.').all(is_word)
}

#[cfg(test)]
mod tests {
    use std::time::Duration;

    use http::{HeaderMap, HeaderName};
    use mycelvion_wire::Timestamp;

    use super::{Call, DEADLINE, PURPOSE, RUN, TRACE};

    fn headers() -> HeaderMap {
        let mut headers = HeaderMap::new();
        Call::start("answer-question").write(&mut headers).unwrap();
        headers
    }

    #[test]
    fn the_context_travels_with_the_call() {
        let mut first = Call::start("system.halt-state");
        first.deadline = Some(Timestamp::now().after(Duration::from_mins(1)));
        let mut headers = HeaderMap::new();
        first.write(&mut headers).unwrap();
        let second = Call::read(&headers).unwrap();
        assert_eq!(second.purpose, first.purpose);
        assert_eq!(second.run, first.run);
        assert_eq!(second.deadline, first.deadline);
        assert_eq!(second.trace.id(), first.trace.id());
        assert_eq!(second.trace.parent(), Some(first.trace.step()));
        assert_ne!(second.trace.step(), first.trace.step());
        assert!(second.time_left().unwrap() > Duration::from_secs(50));
        first.deadline = Some(Timestamp::now().before(Duration::from_mins(1)));
        assert_eq!(first.time_left(), Some(Duration::ZERO));
    }

    #[test]
    fn steps_follow_one_another_in_one_trace() {
        let first = Call::start("answer-question").trace;
        assert_eq!(first.parent(), None);
        let (second, third) = (first.next_step(), first.next_step());
        assert_eq!(second.id(), first.id());
        assert_eq!(second.parent(), Some(first.step()));
        assert_eq!(third.parent(), Some(first.step()));
        assert_ne!(second.step(), third.step());
    }

    #[test]
    fn an_incomplete_context_is_refused() {
        let zeros = "00-00000000000000000000000000000000-0000000000000000-00";
        let cases: [(HeaderName, Option<&str>, &str); 9] = [
            (PURPOSE, None, "mycelvion-purpose is missing"),
            (PURPOSE, Some("Answer"), "mycelvion-purpose is malformed"),
            (PURPOSE, Some("a..b"), "mycelvion-purpose is malformed"),
            (RUN, None, "mycelvion-run is missing"),
            (
                RUN,
                Some("7f8bbd1e-7f3a-4c1c-9f51-3b7d1d9c0a11"),
                "mycelvion-run is malformed",
            ),
            (TRACE, None, "traceparent is missing"),
            (TRACE, Some(zeros), "traceparent is malformed"),
            (DEADLINE, Some("soon"), "mycelvion-deadline is malformed"),
            (
                DEADLINE,
                Some("2026-12-30T10:00:00+02:00"),
                "mycelvion-deadline is malformed",
            ),
        ];
        for (header, value, reason) in cases {
            let mut headers = headers();
            match value {
                Some(value) => drop(headers.insert(header, value.parse().unwrap())),
                None => drop(headers.remove(header)),
            }
            assert_eq!(Call::read(&headers).unwrap_err().to_string(), reason);
        }
        let mut headers = headers();
        headers.append(PURPOSE, "audit".parse().unwrap());
        let fault = Call::read(&headers).unwrap_err();
        assert_eq!(
            fault.to_string(),
            "mycelvion-purpose is given more than once"
        );
    }

    #[test]
    fn a_made_up_purpose_is_not_sent() {
        let mut headers = HeaderMap::new();
        assert!(Call::start("Not a purpose").write(&mut headers).is_err());
        assert!(Call::start(&"a".repeat(65)).write(&mut headers).is_err());
        assert!(headers.is_empty());
    }
}

//! Streams of Server-Sent Events: every event is checked against the contract before the caller
//! sees it, and a stream that falls silent counts as broken.

use std::time::Duration;
use std::{iter, mem};

use bytes::{Buf, BytesMut};
use http_body_util::BodyExt;
use hyper::body::Incoming;
use mycelvion_callctx::Call;
use mycelvion_contract::{Cause, Operation, Problem};
use mycelvion_wire::Timestamp;
use tokio::time::timeout;

use super::{Client, Input, is_error, media_type};

/// The size of one event of a stream.
const MAX_EVENT: usize = 4 << 20;

/// One event of a stream. Its data matches the contract.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Event {
    /// The name of the event.
    pub name: String,
    /// The data, normally JSON.
    pub data: Vec<u8>,
}

/// An open stream of events.
pub struct Events<'a> {
    client: &'a Client,
    call: Call,
    operation: &'a Operation,
    body: Incoming,
    silence: Duration,
    lines: Lines,
}

impl Client {
    /// Opens a stream. Until the answer begins the time limit of the provider counts, afterwards
    /// the longest silence the caller allows. The deadline of the call ends the stream, too.
    ///
    /// # Errors
    ///
    /// Returns a problem as [`Client::call`] does.
    pub async fn watch(
        &self,
        call: &Call,
        operation: &str,
        input: Input,
        silence: Duration,
    ) -> Result<Events<'_>, Problem> {
        let operation = self.operation(call, operation)?;
        let attempt = self.attempt(call, operation);
        let call = attempt.call();
        // The provider of a stream knows only the end of the run.
        let ends_with_run = call.deadline.is_some();
        let opening = async {
            let answer = self.send(call, operation, &input, call.deadline).await?;
            let (head, body) = answer.into_parts();
            if is_error(head.status) {
                let body = self.collect(call, operation, body).await?;
                return Err(self.pass_on(operation, &head, &body, ends_with_run));
            }
            let checked = operation.check_stream(head.status, media_type(&head.headers));
            checked.map_err(|fault| self.bad_answer(operation, fault))?;
            Ok(body)
        };
        let limit = self.end(call).since(Timestamp::now());
        let opened = timeout(limit, opening).await;
        let opened = opened.unwrap_or_else(|_| Err(self.no_answer(call, "no answer in time")));
        let call = call.clone();
        let body = attempt.end(opened)?;
        Ok(Events {
            client: self,
            call,
            operation,
            body,
            silence,
            lines: Lines::default(),
        })
    }
}

impl Events<'_> {
    /// Waits for the next event. An event the contract does not name is skipped, like an unknown
    /// field.
    ///
    /// # Errors
    ///
    /// Returns a problem when the stream breaks, ends or is silent for too long, and for an event
    /// that does not match the contract. No event follows then.
    pub async fn next(&mut self) -> Result<Event, Problem> {
        loop {
            if let Some(event) = self.known() {
                let checked = self.operation.check_event(&event.name, &event.data);
                return match checked {
                    Ok(()) => Ok(event),
                    Err(fault) => Err(self.client.bad_answer(self.operation, fault)),
                };
            }
            if self.lines.size() > MAX_EVENT {
                return Err(self.broken(format!("event of more than {MAX_EVENT} bytes")));
            }
            let limit = self
                .silence
                .min(self.call.time_left().unwrap_or(self.silence));
            let frame = match timeout(limit, self.body.frame()).await {
                Ok(Some(Ok(frame))) => frame,
                Ok(Some(Err(error))) => return Err(self.broken(error)),
                Ok(None) => return Err(self.broken("the stream ended")),
                Err(_) => return Err(self.broken("the stream is silent")),
            };
            if let Ok(data) = frame.into_data() {
                self.lines.text.extend_from_slice(&data);
            }
        }
    }

    /// Returns the next event that is there completely and that the contract names.
    fn known(&mut self) -> Option<Event> {
        let (lines, operation) = (&mut self.lines, self.operation);
        iter::from_fn(|| lines.event()).find(|event| operation.has_event(&event.name))
    }

    fn broken(&self, cause: impl Into<Cause>) -> Problem {
        self.client.no_answer(&self.call, cause)
    }
}

/// Splits a stream into lines and events.
#[derive(Default)]
struct Lines {
    /// What came and is not read yet.
    text: BytesMut,
    /// The event that is not complete yet.
    name: String,
    data: Vec<Vec<u8>>,
}

impl Lines {
    /// Returns the bytes that are kept until an event is complete.
    fn size(&self) -> usize {
        self.text.len() + self.data.iter().map(Vec::len).sum::<usize>()
    }

    /// Returns the next event that is there completely.
    fn event(&mut self) -> Option<Event> {
        while let Some(line) = self.line() {
            if !line.is_empty() {
                self.field(&line);
                continue;
            }
            let (name, data) = (mem::take(&mut self.name), mem::take(&mut self.data));
            // Only an empty line after data ends an event.
            if !data.is_empty() {
                let data = data.join(&b'\n');
                return Some(Event { name, data });
            }
        }
        None
    }

    /// Returns the next complete line without its end.
    fn line(&mut self) -> Option<BytesMut> {
        let end = self.text.iter().position(|octet| *octet == b'\n')?;
        let mut line = self.text.split_to(end);
        self.text.advance(1);
        if line.ends_with(b"\r") {
            line.truncate(line.len() - 1);
        }
        Some(line)
    }

    /// Reads a line that is part of an event.
    fn field(&mut self, line: &[u8]) {
        let colon = line.iter().position(|octet| *octet == b':');
        let (field, value) = line.split_at(colon.unwrap_or(line.len()));
        let value = value.strip_prefix(b":").unwrap_or(value);
        let value = value.strip_prefix(b" ").unwrap_or(value);
        match field {
            b"event" => self.name = String::from_utf8_lossy(value).into_owned(),
            b"data" => self.data.push(value.to_vec()),
            // A comment, which only shows that the stream is alive, or a field without use.
            _ => {}
        }
    }
}

#[cfg(test)]
mod tests {
    use super::{Event, Lines};

    fn events(chunks: &[&str]) -> Vec<Event> {
        let mut lines = Lines::default();
        let mut events = Vec::new();
        for chunk in chunks {
            lines.text.extend_from_slice(chunk.as_bytes());
            while let Some(event) = lines.event() {
                events.push(event);
            }
        }
        events
    }

    fn event(name: &str, data: &str) -> Event {
        Event {
            name: name.to_owned(),
            data: data.as_bytes().to_vec(),
        }
    }

    #[test]
    fn events_may_come_in_pieces() {
        let pieces = ["event: st", "ate\r\ndata: {\"a\":", "1}\r\n\r", "\nevent:"];
        assert_eq!(events(&pieces), [event("state", "{\"a\":1}")]);
    }

    #[test]
    fn comments_and_unknown_fields_are_no_events() {
        let text = ": keep-alive\n\nid: 7\nretry: 5\n\nevent: a\n\ndata: x\n\n";
        assert_eq!(events(&[text]), [event("", "x")]);
    }

    #[test]
    fn data_can_have_several_lines() {
        let text = "event: a\ndata: x\ndata:  y\ndata\n\n";
        assert_eq!(events(&[text]), [event("a", "x\n y\n")]);
    }
}

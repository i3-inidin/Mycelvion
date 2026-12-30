//! The checks of requests, answers and events against the schemas of an operation.

use std::collections::HashMap;

use http::{HeaderMap, StatusCode};
use serde_json::Value;

use crate::answer::PROBLEM;
use crate::check::Fault;
use crate::operation::Operation;

/// The media types with a meaning of their own.
const FORM: &str = "application/x-www-form-urlencoded";
const STREAM: &str = "text/event-stream";

impl Operation {
    /// Checks path, query and header parameters. Parameters the contract does not name are ignored
    /// (interface catalogue 2).
    ///
    /// # Errors
    ///
    /// Returns a [`Fault`] with the name of the first parameter that does not match.
    pub fn check_parameters(
        &self,
        path: &HashMap<String, String>,
        query: &[(String, String)],
        headers: &HeaderMap,
    ) -> Result<(), Fault> {
        for parameter in &self.parameters {
            let name = parameter.name.as_str();
            let (place, values): (_, Vec<&str>) = match parameter.place.as_str() {
                "path" => (
                    "path",
                    path.get(name).map(String::as_str).into_iter().collect(),
                ),
                "query" => {
                    let named = query.iter().filter(|(other, _)| other == name);
                    ("query", named.map(|(_, value)| value.as_str()).collect())
                }
                "header" => {
                    let values = headers.get_all(name).iter().map(|value| value.to_str());
                    let values: Result<_, _> = values.collect();
                    ("header", values.map_err(|_| Fault::new("header", name))?)
                }
                _ => continue,
            };
            if values.is_empty() && parameter.required {
                return Err(Fault::new(place, format!("{name} is missing")));
            }
            if !values.is_empty() && !self.accepts(place, &parameter.schema, &values) {
                return Err(Fault::new(place, name));
            }
        }
        Ok(())
    }

    /// Tries the readings a text can have: a list, the text, a number or a truth value.
    fn accepts(&self, place: &'static str, schema: &str, values: &[&str]) -> bool {
        let matches = |value: Value| self.schemas.check(place, schema, &value).is_ok();
        let single = match values {
            [single] => *single,
            _ => return matches(values.into()),
        };
        matches(values.into())
            || matches(single.into())
            || single
                .parse::<i64>()
                .is_ok_and(|number| matches(number.into()))
            || single
                .parse::<bool>()
                .is_ok_and(|flag| matches(flag.into()))
    }

    /// Checks the body of a request.
    ///
    /// # Errors
    ///
    /// Returns a [`Fault`] when the body is missing, unexpected or does not match its schema.
    pub fn check_request(&self, content_type: Option<&str>, body: &[u8]) -> Result<(), Fault> {
        let fault = |text: &str| Err(Fault::new("body", text));
        let Some(request) = &self.request else {
            return if body.is_empty() {
                Ok(())
            } else {
                fault("is not expected")
            };
        };
        if body.is_empty() {
            return if request.required {
                fault("is missing")
            } else {
                Ok(())
            };
        }
        let media_type = media_type(content_type);
        let Some(schema) = request.content.get(&media_type) else {
            return fault("has a content type the operation does not take");
        };
        match media_type.as_str() {
            json if is_json(json) => self.schemas.check_text("body", schema, body),
            FORM => fault("is a form, which this library does not read"),
            _ => Ok(()),
        }
    }

    /// Checks an answer. Errors are problems and allowed for every operation (ADR-0042).
    ///
    /// # Errors
    ///
    /// Returns a [`Fault`] when the contract has no such answer.
    pub fn check_response(
        &self,
        status: StatusCode,
        content_type: Option<&str>,
        body: &[u8],
    ) -> Result<(), Fault> {
        let fault = |text: &str| Err(Fault::new("answer", text));
        let media_type = media_type(content_type);
        if media_type == PROBLEM && status.as_u16() >= 400 {
            return Ok(());
        }
        let Some(content) = self.responses.get(status.as_str()) else {
            return fault(&format!("status {status} is not in the contract"));
        };
        if body.is_empty() || content.is_empty() {
            return if body.is_empty() && content.is_empty() {
                Ok(())
            } else {
                fault("has a body where none is expected, or none where one is")
            };
        }
        match content.get(&media_type) {
            None => fault("has a content type that is not in the contract"),
            Some(schema) if is_json(&media_type) => self.schemas.check_text("answer", schema, body),
            Some(_) => Ok(()),
        }
    }

    /// Checks that an answer is the stream of events the contract describes.
    ///
    /// # Errors
    ///
    /// Returns a [`Fault`] for every other answer.
    pub fn check_stream(
        &self,
        status: StatusCode,
        content_type: Option<&str>,
    ) -> Result<(), Fault> {
        let declared = self.responses.get(status.as_str());
        let is_stream = declared.is_some_and(|content| content.contains_key(STREAM));
        if is_stream && media_type(content_type) == STREAM {
            return Ok(());
        }
        Err(Fault::new("answer", "is not the stream of the contract"))
    }

    /// Reports whether a stream of the operation can carry an event.
    #[must_use]
    pub fn has_event(&self, name: &str) -> bool {
        self.events.contains_key(name)
    }

    /// Checks the data of one event of a stream.
    ///
    /// # Errors
    ///
    /// Returns a [`Fault`] for an event that is not in the contract or does not match it.
    pub fn check_event(&self, name: &str, data: &[u8]) -> Result<(), Fault> {
        let Some(schema) = self.events.get(name) else {
            return Err(Fault::new(
                "stream",
                "has an event that is not in the contract",
            ));
        };
        self.schemas.check_text("event", schema, data)
    }
}

/// Returns the media type without its parameters, empty when there is none.
fn media_type(content_type: Option<&str>) -> String {
    let text = content_type.unwrap_or_default();
    let essence = text.split(';').next().unwrap_or_default();
    essence.trim().to_ascii_lowercase()
}

fn is_json(media_type: &str) -> bool {
    media_type == "application/json" || media_type.ends_with("+json")
}

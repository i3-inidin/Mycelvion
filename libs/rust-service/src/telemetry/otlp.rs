//! The messages of the OpenTelemetry protocol in their JSON form: whole numbers of 64 bits are
//! texts, and the identifiers of traces and steps are hexadecimal.

use std::fmt::Display;
use std::time::{SystemTime, UNIX_EPOCH};

use serde_json::{Value, json};

/// What a message holds.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(super) enum Kind {
    Measurement,
    Step,
    Line,
}

impl Kind {
    /// Returns the word with which lost ones are counted.
    pub(super) fn word(self) -> &'static str {
        match self {
            Self::Measurement => "measurement",
            Self::Step => "step",
            Self::Line => "line",
        }
    }

    /// Returns where the collector takes these messages.
    pub(super) fn path(self) -> &'static str {
        match self {
            Self::Measurement => "/v1/metrics",
            Self::Step => "/v1/traces",
            Self::Line => "/v1/logs",
        }
    }

    /// Puts what one unit reports into a message.
    pub(super) fn message(self, source: &[Value], entries: &[Value]) -> Vec<u8> {
        let (resources, scopes, name) = match self {
            Self::Measurement => ("resourceMetrics", "scopeMetrics", "metrics"),
            Self::Step => ("resourceSpans", "scopeSpans", "spans"),
            Self::Line => ("resourceLogs", "scopeLogs", "logRecords"),
        };
        let entries = json!({"scope": {"name": "mycelvion"}, name: entries});
        let resource = json!({"attributes": source});
        let message = json!({resources: [{"resource": resource, scopes: [entries]}]});
        message.to_string().into_bytes()
    }
}

/// Returns an attribute with a text.
pub(super) fn named(name: &str, content: &str) -> Value {
    json!({"key": name, "value": text(content)})
}

/// Returns an attribute of a log line. What is neither a number nor a truth value is a text.
pub(super) fn attribute(name: &str, content: &Value) -> Value {
    let value = match content {
        Value::Number(number) if !number.is_f64() => json!({"intValue": whole(number)}),
        Value::Bool(truth) => json!({"boolValue": truth}),
        Value::String(content) => text(content),
        other => text(&other.to_string()),
    };
    json!({"key": name, "value": value})
}

/// Returns a value that is a text.
pub(super) fn text(content: &str) -> Value {
    json!({"stringValue": content})
}

/// Returns a number of 64 bits as the protocol writes it.
pub(super) fn whole(number: impl Display) -> Value {
    Value::String(number.to_string())
}

/// Returns a point in time as the protocol writes it.
pub(super) fn nanoseconds(time: SystemTime) -> Value {
    whole(
        time.duration_since(UNIX_EPOCH)
            .unwrap_or_default()
            .as_nanos(),
    )
}

//! Log lines as JSON on the standard output, in the same form as those of the Go components: one
//! object per line with time, level, message, component, version and the fields of the event.

use std::error::Error;
use std::{fmt, io, panic};

use mycelvion_contract::with_causes;
use mycelvion_wire::Timestamp;
use serde::Serialize;
use serde_json::{Map, Value};
use tracing::field::{Field, Visit};
use tracing::{Event, Level, Subscriber, error, subscriber};
use tracing_subscriber::fmt::format::Writer;
use tracing_subscriber::fmt::{FmtContext, FormatEvent, FormatFields, MakeWriter};
use tracing_subscriber::registry::LookupSpan;

/// Writes log lines from now on, also for panics.
pub(super) fn start(component: &'static str, version: &'static str) {
    // A process runs one unit. In a second one the first form stays, and nothing is lost.
    let _ = subscriber::set_global_default(lines(component, version, io::stdout));
    panic::set_hook(Box::new(|panicked| {
        let place = panicked.location().map(ToString::to_string);
        let reason = panicked.payload_as_str().unwrap_or_default();
        error!(place, reason, "panicked");
    }));
}

/// Returns what turns the events of a unit into lines.
pub(super) fn lines<W>(
    component: &'static str,
    version: &'static str,
    writer: W,
) -> impl Subscriber + Send + Sync
where
    W: for<'a> MakeWriter<'a> + Send + Sync + 'static,
{
    tracing_subscriber::fmt()
        .with_max_level(Level::INFO)
        .event_format(Lines { component, version })
        .with_writer(writer)
        .finish()
}

/// Writes one event as a line.
struct Lines {
    component: &'static str,
    version: &'static str,
}

/// A line in the order in which people read it.
#[derive(Serialize)]
struct Line<'a> {
    time: Timestamp,
    level: &'static str,
    msg: Value,
    component: &'a str,
    version: &'a str,
    #[serde(flatten)]
    fields: Map<String, Value>,
}

impl<S, N> FormatEvent<S, N> for Lines
where
    S: Subscriber + for<'a> LookupSpan<'a>,
    N: for<'a> FormatFields<'a> + 'static,
{
    fn format_event(
        &self,
        _: &FmtContext<'_, S, N>,
        mut writer: Writer<'_>,
        event: &Event<'_>,
    ) -> fmt::Result {
        let mut fields = Fields(Map::new());
        event.record(&mut fields);
        let mut fields = fields.0;
        let line = Line {
            time: Timestamp::now(),
            level: event.metadata().level().as_str(),
            msg: fields.remove("message").unwrap_or_default(),
            component: self.component,
            version: self.version,
            fields,
        };
        let line = serde_json::to_string(&line).map_err(|_| fmt::Error)?;
        writeln!(writer, "{line}")
    }
}

/// Collects the fields of an event.
struct Fields(Map<String, Value>);

impl Fields {
    fn set(&mut self, field: &Field, value: impl Into<Value>) {
        self.0.insert(field.name().to_owned(), value.into());
    }
}

impl Visit for Fields {
    fn record_f64(&mut self, field: &Field, value: f64) {
        self.set(field, value);
    }

    fn record_i64(&mut self, field: &Field, value: i64) {
        self.set(field, value);
    }

    fn record_u64(&mut self, field: &Field, value: u64) {
        self.set(field, value);
    }

    fn record_bool(&mut self, field: &Field, value: bool) {
        self.set(field, value);
    }

    fn record_str(&mut self, field: &Field, value: &str) {
        self.set(field, value);
    }

    fn record_error(&mut self, field: &Field, value: &(dyn Error + 'static)) {
        self.set(field, with_causes(value));
    }

    fn record_debug(&mut self, field: &Field, value: &dyn fmt::Debug) {
        self.set(field, format!("{value:?}"));
    }
}

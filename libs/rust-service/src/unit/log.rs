//! Log lines as JSON on the standard output, in the same form as those of the Go components: one
//! object per line with time, level, message, component, version and the fields of the event. Only
//! names on the list of K15 are written, no text names a person, and the collector gets the same
//! lines (K15 LLD 2).

use std::error::Error;
use std::sync::{Mutex, MutexGuard, PoisonError};
use std::{fmt, io, panic};

use mycelvion_contract::{Cause, with_causes};
use mycelvion_wire::Timestamp;
use serde::Serialize;
use serde_json::{Map, Value};
use tracing::field::{Field, Visit};
use tracing::{Event, Level, Subscriber, dispatcher, error, subscriber};
use tracing_subscriber::fmt::format::Writer;
use tracing_subscriber::fmt::{FmtContext, FormatEvent, FormatFields, MakeWriter};
use tracing_subscriber::registry::LookupSpan;

use crate::telemetry::{List, Telemetry};

/// The longest text of a line, such as the cause of an error.
const MAX_TEXT: usize = 8 << 10;

/// Writes log lines from now on, also for panics.
pub(super) fn start(component: &'static str, version: &'static str) -> Result<(), Cause> {
    let lines = lines(component, version, io::stdout)?;
    // A process runs one unit. In a second one the first form stays, and nothing is lost.
    let _ = subscriber::set_global_default(lines);
    panic::set_hook(Box::new(|panicked| {
        let stack = panicked.location().map(ToString::to_string);
        let reason = panicked.payload_as_str().unwrap_or_default();
        error!(stack, reason, "panicked");
    }));
    Ok(())
}

/// Returns what turns the events of a unit into lines.
pub(super) fn lines<W>(
    component: &'static str,
    version: &'static str,
    writer: W,
) -> Result<impl Subscriber + Send + Sync, Cause>
where
    W: for<'a> MakeWriter<'a> + Send + Sync + 'static,
{
    let lines = Lines {
        component,
        version,
        list: List::load()?,
        telemetry: Mutex::default(),
    };
    Ok(tracing_subscriber::fmt()
        .with_max_level(Level::INFO)
        .event_format(lines)
        .with_writer(writer)
        .finish())
}

/// Lets the lines of the unit go to the collector, too, from now on.
pub(super) fn report_to(telemetry: &Telemetry) {
    dispatcher::get_default(|current| {
        if let Some(lines) = current.downcast_ref::<Lines>() {
            *lines.telemetry() = telemetry.clone();
        }
    });
}

/// Writes one event as a line.
struct Lines {
    component: &'static str,
    version: &'static str,
    list: List,
    telemetry: Mutex<Telemetry>,
}

/// A line in the order in which people read it.
#[derive(Serialize)]
struct Line<'a> {
    time: Timestamp,
    level: &'static str,
    msg: &'a str,
    component: &'a str,
    version: &'a str,
    #[serde(flatten)]
    fields: &'a Map<String, Value>,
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
        let mut found = Fields {
            list: &self.list,
            message: String::new(),
            kept: Map::new(),
            left_out: Vec::new(),
        };
        event.record(&mut found);
        let (message, mut fields) = (found.message, found.kept);
        if !found.left_out.is_empty() {
            let names = found.left_out.join(",");
            fields.insert("left_out".to_owned(), names.into());
        }
        let level = *event.metadata().level();
        let line = Line {
            time: Timestamp::now(),
            level: level.as_str(),
            msg: &message,
            component: self.component,
            version: self.version,
            fields: &fields,
        };
        let line = serde_json::to_string(&line).map_err(|_| fmt::Error)?;
        fields.insert("component".to_owned(), self.component.into());
        fields.insert("version".to_owned(), self.version.into());
        let telemetry = self.telemetry().clone();
        telemetry.line(level, &message, &fields);
        writeln!(writer, "{line}")
    }
}

impl Lines {
    fn telemetry(&self) -> MutexGuard<'_, Telemetry> {
        let telemetry = self.telemetry.lock();
        telemetry.unwrap_or_else(PoisonError::into_inner)
    }
}

/// Collects the fields of an event that may leave the unit, and the names of all others.
struct Fields<'a> {
    list: &'a List,
    message: String,
    kept: Map<String, Value>,
    left_out: Vec<&'static str>,
}

impl Fields<'_> {
    fn set(&mut self, field: &Field, value: impl Into<Value>) {
        let name = field.name();
        if self.list.has(name) {
            self.kept.insert(name.to_owned(), value.into());
        } else {
            self.left_out.push(name);
        }
    }

    /// Takes a text without the people in it.
    fn text(&mut self, field: &Field, text: &str) {
        let mut text = self.list.cover(text).into_owned();
        if text.len() > MAX_TEXT {
            text.truncate(text.floor_char_boundary(MAX_TEXT));
            text.push('…');
        }
        if field.name() == "message" {
            self.message = text;
        } else {
            self.set(field, text);
        }
    }
}

impl Visit for Fields<'_> {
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
        self.text(field, value);
    }

    fn record_error(&mut self, field: &Field, value: &(dyn Error + 'static)) {
        self.text(field, &with_causes(value));
    }

    fn record_debug(&mut self, field: &Field, value: &dyn fmt::Debug) {
        self.text(field, &format!("{value:?}"));
    }
}

//! Measurements: levels, times and counts, each with the attributes it was made with.

use std::collections::BTreeMap;
use std::time::{Duration, SystemTime};

use serde_json::{Value, json};

use super::names::{Form, Instrument};
use super::otlp::{Kind, named, nanoseconds, whole};
use super::{Name, State, Telemetry};

/// The combinations of values that one measurement keeps at most.
const MAX_SERIES: usize = 2000;

/// The limits of the ranges into which times are sorted, in seconds. Among them are the targets for
/// which K15 has an alert (K15 LLD 3), and those of a decision (K03 LLD 8) and of a token (K02 LLD
/// 7.1): only at a limit can it tell whether a time is above the target. Each one more is a series
/// more in K15 for every combination of values.
const BOUNDS: [f64; 19] = [
    0.005, 0.01, 0.015, 0.02, 0.025, 0.03, 0.05, 0.1, 0.25, 0.5, 1.0, 2.5, 3.0, 5.0, 6.0, 10.0,
    15.0, 30.0, 60.0,
];

/// The number with which the protocol says that something is counted since the start of the unit.
const SINCE_START: u32 = 2;

/// What the collector never got.
pub(super) const LOST: Instrument = Instrument {
    name: "telemetry.lost",
    unit: "1",
    form: Form::Count,
    attributes: &[Name::Kind],
};

/// Counts something, e.g. messages. The number only grows.
#[derive(Clone)]
pub struct Counter {
    telemetry: Telemetry,
    of: Instrument,
}

impl Counter {
    /// Adds an amount for the given values: one for each attribute, in the same order.
    pub fn add(&self, amount: u64, values: &[&str]) {
        let change = |series: &mut Series| series.count += amount;
        self.telemetry.record(self.of, values, change);
    }
}

/// Holds how much there is of something, e.g. waiting messages.
#[derive(Clone)]
pub struct Gauge {
    telemetry: Telemetry,
    of: Instrument,
}

impl Gauge {
    /// Replaces the level for the given values: one for each attribute, in the same order.
    pub fn set(&self, amount: f64, values: &[&str]) {
        let change = |series: &mut Series| series.number = amount;
        self.telemetry.record(self.of, values, change);
    }
}

/// Measures how long something takes.
#[derive(Clone)]
pub struct Timer {
    telemetry: Telemetry,
    of: Instrument,
}

impl Timer {
    /// Adds one duration for the given values: one for each attribute, in the same order.
    pub fn record(&self, duration: Duration, values: &[&str]) {
        let seconds = duration.as_secs_f64();
        let range = BOUNDS.partition_point(|bound| *bound < seconds);
        let change = |series: &mut Series| {
            series.ranges[range] += 1;
            series.count += 1;
            series.number += seconds;
        };
        self.telemetry.record(self.of, values, change);
    }
}

impl Telemetry {
    /// Returns the counter `mycelvion.<kNN>.<name>`. The unit names in braces what is counted, e.g.
    /// `{message}`.
    #[must_use]
    pub fn counter(
        &self,
        name: &'static str,
        unit: &'static str,
        attributes: &'static [Name],
    ) -> Counter {
        Counter {
            telemetry: self.clone(),
            of: Instrument {
                name,
                unit,
                form: Form::Count,
                attributes,
            },
        }
    }

    /// Returns the level `mycelvion.<kNN>.<name>`. The unit is one of UCUM, or names in braces what
    /// there is, e.g. `{message}`.
    #[must_use]
    pub fn gauge(
        &self,
        name: &'static str,
        unit: &'static str,
        attributes: &'static [Name],
    ) -> Gauge {
        Gauge {
            telemetry: self.clone(),
            of: Instrument {
                name,
                unit,
                form: Form::Level,
                attributes,
            },
        }
    }

    /// Returns the timer `mycelvion.<kNN>.<name>`; its unit is seconds.
    #[must_use]
    pub fn timer(&self, name: &'static str, attributes: &'static [Name]) -> Timer {
        Timer {
            telemetry: self.clone(),
            of: Instrument {
                name,
                unit: "s",
                form: Form::Time,
                attributes,
            },
        }
    }

    /// Changes the numbers for the given values. Values that are no names, too many of them, a name
    /// that is already in use for something else, and a measurement that is not what the contract
    /// says about it are mistakes in the code; they are counted as lost.
    fn record(&self, of: Instrument, values: &[&str], change: impl FnOnce(&mut Series)) {
        let Some(reporter) = &self.0 else { return };
        let is_permitted = values.len() == of.attributes.len()
            && values.iter().all(|value| reporter.list.is_value(value));
        let values: Vec<String> = values.iter().map(|value| (*value).to_owned()).collect();
        let mut state = reporter.state();
        let measured = state.measured.entry(of.name);
        let is_allowed = || reporter.list.allows(&reporter.component, &of);
        let measured = measured.or_insert_with(|| Measured::new(of, is_allowed()));
        let is_right = measured.of == of && measured.is_allowed;
        if !is_right || !is_permitted || !measured.has_room(&values) {
            state.lose(Kind::Measurement, 1);
            return;
        }
        change(measured.series.entry(values).or_default());
    }
}

/// The numbers of one measurement, for every combination of values.
pub(super) struct Measured {
    of: Instrument,
    /// Whether it agrees with the contract.
    is_allowed: bool,
    series: BTreeMap<Vec<String>, Series>,
}

/// The numbers for one combination of values.
#[derive(Default)]
struct Series {
    /// What was counted, or the durations of all ranges.
    count: u64,
    number: f64,
    ranges: [u64; BOUNDS.len() + 1],
}

impl Measured {
    fn new(of: Instrument, is_allowed: bool) -> Self {
        Self {
            of,
            is_allowed,
            series: BTreeMap::new(),
        }
    }

    fn has_room(&self, values: &[String]) -> bool {
        self.series.len() < MAX_SERIES || self.series.contains_key(values)
    }

    /// Returns the measurement in the form of the protocol, unless nothing was measured.
    pub(super) fn entry(&self, prefix: &str, started: SystemTime) -> Option<Value> {
        if self.series.is_empty() {
            return None;
        }
        let (started, taken) = (nanoseconds(started), nanoseconds(SystemTime::now()));
        let points = self.series.iter().map(|(values, series)| {
            let mut point = series.point(self.of.form);
            let attributes = self.of.attributes.iter().zip(values);
            let attributes = attributes.map(|(name, value)| named(name.text(), value));
            point["attributes"] = attributes.collect();
            point["timeUnixNano"] = taken.clone();
            if self.of.form != Form::Level {
                point["startTimeUnixNano"] = started.clone();
            }
            point
        });
        let points: Value = points.collect();
        let name = format!("{prefix}{}", self.of.name);
        let (form, content) = match self.of.form {
            Form::Count => (
                "sum",
                json!({"dataPoints": points, "aggregationTemporality": SINCE_START,
                    "isMonotonic": true}),
            ),
            Form::Level => ("gauge", json!({"dataPoints": points})),
            Form::Time => (
                "histogram",
                json!({"dataPoints": points, "aggregationTemporality": SINCE_START}),
            ),
        };
        Some(json!({"name": name, "unit": self.of.unit, form: content}))
    }
}

impl Series {
    fn point(&self, form: Form) -> Value {
        match form {
            Form::Count => json!({"asInt": whole(self.count)}),
            Form::Level => json!({"asDouble": self.number}),
            Form::Time => {
                let ranges: Value = self.ranges.iter().map(whole).collect();
                json!({"count": whole(self.count), "sum": self.number, "bucketCounts": ranges,
                    "explicitBounds": BOUNDS})
            }
        }
    }
}

impl State {
    /// Counts what the collector will never see.
    pub(super) fn lose(&mut self, kind: Kind, count: usize) {
        let lost = self.measured.entry(LOST.name);
        let lost = lost.or_insert_with(|| Measured::new(LOST, true));
        let lost = lost.series.entry(vec![kind.word().to_owned()]);
        lost.or_default().count += u64::try_from(count).unwrap_or(u64::MAX);
    }
}

//! `Timestamp` of common.yaml: RFC 3339 in UTC with milliseconds.

use std::fmt;
use std::time::Duration;

use serde::{Deserialize, Serialize};
use time::format_description::well_known::Rfc3339;
use time::{OffsetDateTime, UtcOffset};

use crate::Malformed;

/// A point in time as contracts carry it. Everything below a millisecond is cut off, so that a
/// value survives writing and reading unchanged.
#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Hash, Serialize, Deserialize)]
#[serde(try_from = "String", into = "String")]
pub struct Timestamp(OffsetDateTime);

impl Timestamp {
    /// Returns the current time.
    #[must_use]
    pub fn now() -> Self {
        Self::at(OffsetDateTime::now_utc())
    }

    /// Converts a time.
    #[must_use]
    pub fn at(time: OffsetDateTime) -> Self {
        Self(time.to_offset(UtcOffset::UTC).truncate_to_millisecond())
    }

    /// Reads the contract form. Other offsets than UTC are refused.
    ///
    /// # Errors
    ///
    /// Returns [`Malformed`] when the text is not such a time.
    pub fn parse(text: &str) -> Result<Self, Malformed> {
        let parsed =
            OffsetDateTime::parse(text, &Rfc3339).map_err(|_| Malformed::new("time stamp"))?;
        if !text.ends_with('Z') {
            return Err(Malformed::because("time stamp", "not in UTC"));
        }
        Ok(Self::at(parsed))
    }

    /// Returns the time for calculations and for the database.
    #[must_use]
    pub fn time(self) -> OffsetDateTime {
        self.0
    }

    /// Returns the time a duration later.
    #[must_use]
    pub fn after(self, duration: Duration) -> Self {
        Self::at(self.0 + duration)
    }

    /// Returns the time a duration earlier.
    #[must_use]
    pub fn before(self, duration: Duration) -> Self {
        Self::at(self.0 - duration)
    }

    /// Returns the time that has passed since another point, or zero when that point is not
    /// earlier.
    #[must_use]
    pub fn since(self, other: Self) -> Duration {
        Duration::try_from(self.0 - other.0).unwrap_or(Duration::ZERO)
    }
}

impl fmt::Display for Timestamp {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        let time = self.0;
        write!(
            formatter,
            "{:04}-{:02}-{:02}T{:02}:{:02}:{:02}.{:03}Z",
            time.year(),
            u8::from(time.month()),
            time.day(),
            time.hour(),
            time.minute(),
            time.second(),
            time.millisecond()
        )
    }
}

impl TryFrom<String> for Timestamp {
    type Error = Malformed;

    fn try_from(text: String) -> Result<Self, Malformed> {
        Self::parse(&text)
    }
}

impl From<Timestamp> for String {
    fn from(value: Timestamp) -> Self {
        value.to_string()
    }
}

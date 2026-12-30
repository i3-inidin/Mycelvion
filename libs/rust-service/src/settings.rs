//! Reads the settings of a unit from the environment. Names follow guideline 3:
//! `MYCELVION_<KNN>_<NAME>`. A missing or malformed setting is an error at the start; nothing is
//! replaced by a guess. Reading goes on after an error, so that one start shows every fault.

use std::ffi::OsString;
use std::time::Duration;
use std::{env, fs};

use http::Uri;

/// Settings that are missing or malformed. The text names them, never their values, because a
/// value could be a secret.
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
#[error("{}", .0.join("; "))]
pub struct Faults(Vec<String>);

/// Finds the value of a variable.
type Lookup = Box<dyn Fn(&str) -> Option<OsString> + Send + Sync>;

/// Reads settings with the prefix of one component. After a fault a function returns an empty value
/// or the default; [`Settings::check`] must pass before any value is used.
pub struct Settings {
    prefix: String,
    lookup: Lookup,
    faults: Vec<String>,
}

impl Settings {
    /// Reads from the environment of the process, for a component number such as `k18`.
    #[must_use]
    pub fn from_environment(component: &str) -> Self {
        Self::new(component, |name| env::var_os(name))
    }

    /// Reads from another source, for tests.
    #[must_use]
    pub fn new(
        component: &str,
        lookup: impl Fn(&str) -> Option<OsString> + Send + Sync + 'static,
    ) -> Self {
        Self {
            prefix: format!("MYCELVION_{}_", component.to_ascii_uppercase()),
            lookup: Box::new(lookup),
            faults: Vec::new(),
        }
    }

    /// Checks that there was no fault so far.
    ///
    /// # Errors
    ///
    /// Returns every fault found so far.
    pub fn check(&self) -> Result<(), Faults> {
        if self.faults.is_empty() {
            Ok(())
        } else {
            Err(Faults(self.faults.clone()))
        }
    }

    fn fault(&mut self, name: &str, text: &str) {
        self.faults.push(format!("{}{name} {text}", self.prefix));
    }

    /// Returns a setting that is there.
    fn find(&mut self, name: &str) -> Option<String> {
        let value = (self.lookup)(&format!("{}{name}", self.prefix))?;
        let text = value.into_string().ok();
        if text.is_none() {
            self.fault(name, "is not a text");
        }
        text
    }

    /// Returns a mandatory setting.
    pub fn text(&mut self, name: &str) -> String {
        let before = self.faults.len();
        let value = self.find(name).unwrap_or_default();
        if value.is_empty() && self.faults.len() == before {
            self.fault(name, "is not set");
        }
        value
    }

    /// Returns a setting, or nothing when it is not there.
    pub fn optional(&mut self, name: &str) -> Option<String> {
        self.find(name).filter(|value| !value.is_empty())
    }

    /// Returns a mandatory setting that must be one of the given values.
    pub fn choice(&mut self, name: &str, allowed: &[&'static str]) -> &'static str {
        let value = self.text(name);
        let chosen = allowed.iter().find(|candidate| **candidate == value);
        if chosen.is_none() && !value.is_empty() {
            self.fault(name, &format!("must be one of {}", allowed.join(", ")));
        }
        chosen.copied().unwrap_or_default()
    }

    /// Returns a mandatory https address without a slash at the end.
    pub fn address(&mut self, name: &str) -> String {
        let value = self.text(name);
        let is_https = value.parse::<Uri>().is_ok_and(|address| {
            address.scheme_str() == Some("https")
                && address.host().is_some_and(|host| !host.is_empty())
        });
        if !value.is_empty() && !is_https {
            self.fault(name, "is not an https address");
        }
        value.trim_end_matches('/').to_owned()
    }

    /// Returns a mandatory address of the form host:port, for connections that are not HTTP.
    pub fn endpoint(&mut self, name: &str) -> String {
        let value = self.text(name);
        let parts = value.rsplit_once(':');
        let is_endpoint = parts.is_some_and(|(host, port)| {
            !host.is_empty() && port.parse::<u16>().is_ok_and(|port| port > 0)
        });
        if !value.is_empty() && !is_endpoint {
            self.fault(name, "is not of the form host:port");
        }
        value
    }

    /// Returns a setting such as `30s` or `1h30m` within limits, or its default.
    pub fn duration(
        &mut self,
        name: &str,
        standard: Duration,
        lowest: Duration,
        highest: Duration,
    ) -> Duration {
        let Some(value) = self.optional(name) else {
            return standard;
        };
        let value = duration(&value).filter(|value| (lowest..=highest).contains(value));
        value.unwrap_or_else(|| {
            let text = format!("must be a duration from {lowest:?} to {highest:?}");
            self.fault(name, &text);
            standard
        })
    }

    /// Returns a whole number within limits, or its default.
    pub fn number(&mut self, name: &str, standard: usize, lowest: usize, highest: usize) -> usize {
        let Some(value) = self.optional(name) else {
            return standard;
        };
        let number = value.parse().ok();
        let number = number.filter(|number| (lowest..=highest).contains(number));
        number.unwrap_or_else(|| {
            let text = format!("must be a number from {lowest} to {highest}");
            self.fault(name, &text);
            standard
        })
    }

    /// Returns the content of the file a mandatory setting names. Secrets reach a unit only this
    /// way.
    pub fn file(&mut self, name: &str) -> Vec<u8> {
        let path = self.text(name);
        if path.is_empty() {
            return Vec::new();
        }
        fs::read(path).unwrap_or_else(|_| {
            self.fault(name, "names a file that cannot be read");
            Vec::new()
        })
    }
}

/// Reads a duration of whole numbers with the units h, m, s and ms, the largest unit first.
fn duration(text: &str) -> Option<Duration> {
    let mut rest = text;
    let mut total = Duration::ZERO;
    while !rest.is_empty() {
        let digits = rest.bytes().take_while(u8::is_ascii_digit).count();
        let (number, after) = rest.split_at(digits);
        let letters = after.bytes().take_while(u8::is_ascii_alphabetic).count();
        let (unit, after) = after.split_at(letters);
        let factor = match unit {
            "h" => 3_600_000,
            "m" => 60_000,
            "s" => 1_000,
            "ms" => 1,
            _ => return None,
        };
        let milliseconds = number.parse::<u64>().ok()?.checked_mul(factor)?;
        total = total.checked_add(Duration::from_millis(milliseconds))?;
        rest = after;
    }
    (!text.is_empty()).then_some(total)
}

#[cfg(test)]
mod tests {
    use std::ffi::OsString;
    use std::time::Duration;

    use super::Settings;

    const MINUTE: Duration = Duration::from_mins(1);
    const DAY: Duration = Duration::from_hours(24);

    fn settings(values: &[(&str, &str)]) -> Settings {
        let values: Vec<(String, OsString)> = values
            .iter()
            .map(|(name, value)| (format!("MYCELVION_K18_{name}"), value.into()))
            .collect();
        Settings::new("k18", move |name| {
            let found = values.iter().find(|(other, _)| other == name);
            found.map(|(_, value)| value.clone())
        })
    }

    #[test]
    fn values_are_read_in_their_form() {
        let mut settings = settings(&[
            ("PROFILE", "small"),
            ("K13_ADDRESS", "https://k13:8443/"),
            ("DATABASE_ADDRESS", "database:5432"),
            ("WAIT", "1h30m"),
            ("PLACES", "12"),
            ("EMPTY", ""),
        ]);
        assert_eq!(
            settings.choice("PROFILE", &["development", "small"]),
            "small"
        );
        assert_eq!(settings.address("K13_ADDRESS"), "https://k13:8443");
        assert_eq!(settings.endpoint("DATABASE_ADDRESS"), "database:5432");
        let wait = settings.duration("WAIT", MINUTE, Duration::ZERO, DAY);
        assert_eq!(wait, Duration::from_mins(90));
        assert_eq!(
            settings.duration("OTHER", MINUTE, Duration::ZERO, DAY),
            MINUTE
        );
        assert_eq!(settings.number("PLACES", 10, 1, 20), 12);
        assert_eq!(settings.optional("EMPTY"), None);
        settings.check().unwrap();
    }

    #[test]
    fn one_start_shows_every_fault_and_no_value() {
        let mut settings = settings(&[
            ("PROFILE", "secret-1"),
            ("ADDRESS", "http://secret-2"),
            ("DATABASE_ADDRESS", "secret-3"),
            ("WAIT", "2d"),
            ("PLACES", "-4"),
            ("KEY_FILE", "/secret-5/none"),
        ]);
        settings.text("INSTALLATION");
        settings.choice("PROFILE", &["small", "standard"]);
        settings.address("ADDRESS");
        settings.endpoint("DATABASE_ADDRESS");
        settings.duration("WAIT", MINUTE, Duration::ZERO, DAY);
        settings.number("PLACES", 10, 1, 20);
        settings.file("KEY_FILE");
        let faults = settings.check().unwrap_err().to_string();
        let expected = [
            "MYCELVION_K18_INSTALLATION is not set",
            "MYCELVION_K18_PROFILE must be one of small, standard",
            "MYCELVION_K18_ADDRESS is not an https address",
            "MYCELVION_K18_DATABASE_ADDRESS is not of the form host:port",
            "MYCELVION_K18_WAIT must be a duration from 0ns to 86400s",
            "MYCELVION_K18_PLACES must be a number from 1 to 20",
            "MYCELVION_K18_KEY_FILE names a file that cannot be read",
        ];
        assert_eq!(faults, expected.join("; "));
    }

    #[test]
    fn durations_have_whole_numbers_and_units() {
        for text in ["5", "s", "1.5h", "-3s", "3 s", "9999999999999999999s"] {
            let mut settings = settings(&[("WAIT", text)]);
            settings.duration("WAIT", MINUTE, Duration::ZERO, DAY);
            assert!(settings.check().is_err(), "{text} was accepted");
        }
    }
}

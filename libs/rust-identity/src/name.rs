//! Component names: `spiffe://<installation>/<component>` (K22 LLD 3).

use std::fmt;

use crate::Refusal;
use crate::refusal::excerpt;

/// Says which component of which installation a peer is.
#[derive(Debug, Clone, PartialEq, Eq, Hash)]
pub struct Name {
    installation: String,
    component: String,
}

impl Name {
    /// Takes both parts of a name. The component is a workload name, e.g. `k13` or
    /// `k09-connector-graph`.
    ///
    /// # Errors
    ///
    /// Returns [`Refusal::Name`] when a part does not have its form.
    pub fn new(installation: &str, component: &str) -> Result<Self, Refusal> {
        if !is_installation(installation) || !is_component(component) {
            return Err(Refusal::Name(format!(
                "installation {}, component {}",
                excerpt(installation),
                excerpt(component)
            )));
        }
        Ok(Self {
            installation: installation.to_owned(),
            component: component.to_owned(),
        })
    }

    /// Reads the URI form of a name.
    ///
    /// # Errors
    ///
    /// Returns [`Refusal::Name`] for every other text.
    pub fn parse(uri: &str) -> Result<Self, Refusal> {
        let parts = uri
            .strip_prefix("spiffe://")
            .and_then(|rest| rest.split_once('/'));
        match parts {
            Some((installation, component)) => Self::new(installation, component),
            None => Err(Refusal::Name(excerpt(uri))),
        }
    }

    /// Returns the installation.
    #[must_use]
    pub fn installation(&self) -> &str {
        &self.installation
    }

    /// Returns the workload name.
    #[must_use]
    pub fn component(&self) -> &str {
        &self.component
    }

    /// Returns the component number of a workload, e.g. `k09` for `k09-connector-graph`.
    #[must_use]
    pub fn number(&self) -> &str {
        self.component
            .split_once('-')
            .map_or(self.component.as_str(), |(number, _)| number)
    }
}

impl fmt::Display for Name {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(
            formatter,
            "spiffe://{}/{}",
            self.installation, self.component
        )
    }
}

/// Reports whether a text names an installation: at most 63 lower-case letters, digits, dots and
/// hyphens, with a letter or digit at both ends.
fn is_installation(text: &str) -> bool {
    let octets = text.as_bytes();
    let ends_plain = [octets.first(), octets.last()]
        .into_iter()
        .all(|end| end.is_some_and(|octet| is_plain(*octet)));
    octets.len() <= 63
        && ends_plain
        && octets
            .iter()
            .all(|octet| is_plain(*octet) || b".-".contains(octet))
}

/// Reports whether a text names a workload: `k01` to `k22`, with registered sub-names.
fn is_component(text: &str) -> bool {
    let mut parts = text.split('-');
    let is_number = |digits: &str| {
        digits.len() == 2
            && digits.bytes().all(|octet| octet.is_ascii_digit())
            && matches!(digits.parse(), Ok(1_u8..=22))
    };
    parts
        .next()
        .and_then(|number| number.strip_prefix('k'))
        .is_some_and(is_number)
        && parts.all(|part| !part.is_empty() && part.bytes().all(is_plain))
}

fn is_plain(octet: u8) -> bool {
    octet.is_ascii_digit() || octet.is_ascii_lowercase()
}

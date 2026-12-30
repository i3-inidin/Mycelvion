//! Rings: the keys of one person for a purpose, which are destroyed together (K18 LLD 2 and 4.5).
//! A ring has an identifier in the contract and a name in the references of its keys.

use std::fmt;

use mycelvion_wire::Malformed;
use serde::{Deserialize, Serialize, Serializer};

/// The length of a pseudonym: `p-` or `x-` and 26 characters. So the name of a ring can be taken
/// apart although its parts are joined with the same sign.
const HOLDER: usize = 28;

/// How a purpose divides the keys of a person.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Deserialize)]
#[serde(rename_all = "kebab-case")]
pub enum RingKind {
    /// One ring for each person.
    Person,
    /// One ring for each person, year and retention class.
    PersonYearClass,
}

/// How long the evidence chain keeps what is in a ring (K13 LLD 2.3).
#[derive(Debug, Clone, Copy, PartialEq, Eq, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum Retention {
    /// The shortest class.
    Short,
    /// The class of most entries.
    Standard,
    /// The longest class.
    Long,
}

impl Retention {
    const ALL: [Self; 3] = [Self::Short, Self::Standard, Self::Long];

    /// Returns the name in contracts.
    const fn name(self) -> &'static str {
        match self {
            Self::Short => "short",
            Self::Standard => "standard",
            Self::Long => "long",
        }
    }
}

/// The part of a person's evidence that a ring is for.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct Period {
    /// The year of the entries.
    pub year: u16,
    /// Their retention class.
    pub retention: Retention,
}

/// The ring of a person for one purpose.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Ring {
    purpose: String,
    holder: String,
    period: Option<Period>,
}

impl Ring {
    /// Names the ring of a person or an external party.
    ///
    /// # Errors
    ///
    /// Returns [`Malformed`] when the holder is not a pseudonym of one of them.
    pub fn new(purpose: &str, holder: &str, period: Option<Period>) -> Result<Self, Malformed> {
        let characters = holder
            .strip_prefix("p-")
            .or_else(|| holder.strip_prefix("x-"));
        let is_known = |each: u8| each.is_ascii_digit() || each.is_ascii_lowercase();
        let is_pseudonym = characters.is_some_and(|rest| rest.bytes().all(is_known));
        if holder.len() != HOLDER || !is_pseudonym {
            return Err(Malformed::new("holder of a ring"));
        }
        Ok(Self {
            purpose: purpose.to_owned(),
            holder: holder.to_owned(),
            period,
        })
    }

    /// Reads an identifier, e.g. `k13.person/p-01h2xcejqtf2nbrexx3vqjhp41/2026/standard`.
    ///
    /// # Errors
    ///
    /// Returns [`Malformed`] for every other text.
    pub fn parse(identifier: &str) -> Result<Self, Malformed> {
        let parts = identifier.split_once('/');
        let (purpose, rest) = parts.ok_or_else(|| Malformed::new("ring"))?;
        Self::read(purpose, rest, '/')
    }

    /// Reads the name of a ring in the reference of a key, e.g.
    /// `p-01h2xcejqtf2nbrexx3vqjhp41-2026-standard`.
    ///
    /// # Errors
    ///
    /// Returns [`Malformed`] for the name of a key without a ring.
    pub fn of_key(purpose: &str, name: &str) -> Result<Self, Malformed> {
        Self::read(purpose, name, '-')
    }

    fn read(purpose: &str, text: &str, separator: char) -> Result<Self, Malformed> {
        let malformed = || Malformed::new("ring");
        let (holder, rest) = text.split_at_checked(HOLDER).ok_or_else(malformed)?;
        if rest.is_empty() {
            return Self::new(purpose, holder, None);
        }
        let parts = rest.strip_prefix(separator);
        let parts = parts.and_then(|parts| parts.split_once(separator));
        let (year, class) = parts.ok_or_else(malformed)?;
        let mut classes = Retention::ALL.into_iter();
        let retention = classes.find(|each| each.name() == class);
        let year = year
            .parse()
            .ok()
            .filter(|year| (1000..=9999).contains(year));
        let (Some(year), Some(retention)) = (year, retention) else {
            return Err(malformed());
        };
        Self::new(purpose, holder, Some(Period { year, retention }))
    }

    /// Returns the purpose.
    #[must_use]
    pub fn purpose(&self) -> &str {
        &self.purpose
    }

    /// Returns the pseudonym the ring belongs to.
    #[must_use]
    pub fn holder(&self) -> &str {
        &self.holder
    }

    /// Returns the component whose data the ring protects: its purpose belongs to it.
    #[must_use]
    pub fn component(&self) -> &str {
        let component = self.purpose.split('.').next();
        component.unwrap_or_default()
    }

    /// Returns how the ring divides the keys of its holder.
    #[must_use]
    pub fn kind(&self) -> RingKind {
        match self.period {
            None => RingKind::Person,
            Some(_) => RingKind::PersonYearClass,
        }
    }

    /// Returns the key of the ring, as references name it without a version.
    #[must_use]
    pub fn key(&self) -> String {
        let Self {
            purpose, holder, ..
        } = self;
        match self.period {
            None => format!("{purpose}/{holder}"),
            Some(Period { year, retention }) => {
                format!("{purpose}/{holder}-{year}-{}", retention.name())
            }
        }
    }
}

impl fmt::Display for Ring {
    /// Writes the identifier.
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(formatter, "{}/{}", self.purpose, self.holder)?;
        match self.period {
            None => Ok(()),
            Some(Period { year, retention }) => write!(formatter, "/{year}/{}", retention.name()),
        }
    }
}

impl Serialize for Ring {
    /// Writes the identifier.
    fn serialize<S: Serializer>(&self, serializer: S) -> Result<S::Ok, S::Error> {
        serializer.collect_str(self)
    }
}

#[cfg(test)]
mod tests {
    use super::{Ring, RingKind};

    const PERSON: &str = "p-01h2xcejqtf2nbrexx3vqjhp41";

    #[test]
    fn identifier_and_key_name_the_same_ring() {
        for (identifier, key, kind) in [
            (
                format!("k12.user/{PERSON}"),
                format!("k12.user/{PERSON}"),
                RingKind::Person,
            ),
            (
                format!("k13.person/{PERSON}/2026/standard"),
                format!("k13.person/{PERSON}-2026-standard"),
                RingKind::PersonYearClass,
            ),
        ] {
            let ring = Ring::parse(&identifier).unwrap();
            assert_eq!(ring.to_string(), identifier);
            assert_eq!((ring.key(), ring.kind()), (key.clone(), kind));
            assert_eq!(ring.holder(), PERSON);
            let (purpose, name) = key.split_once('/').unwrap();
            assert_eq!(ring.component(), &purpose[..3]);
            assert_eq!(Ring::of_key(purpose, name).unwrap(), ring);
        }
    }

    #[test]
    fn other_texts_are_no_rings() {
        for text in [
            String::new(),
            PERSON.to_owned(),
            "k12.user/main".to_owned(),
            "k12.user/a-01h2xcejqtf2nbrexx3vqjhp41".to_owned(),
            "k12.user/p-01h2xcejqtf2nbrexx3vqjhp4é".to_owned(),
            format!("k12.user/{PERSON}1"),
            format!("k13.person/{PERSON}/2026"),
            format!("k13.person/{PERSON}/26/standard"),
            format!("k13.person/{PERSON}/2026/forever"),
            format!("k13.person/{PERSON}/2026/standard/"),
            format!("k13.person/{PERSON}-2026-standard"),
        ] {
            assert!(Ring::parse(&text).is_err(), "{text}");
        }
        assert!(Ring::of_key("k02.data", "main").is_err());
    }
}

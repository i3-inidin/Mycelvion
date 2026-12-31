//! Identifiers and hashes of common.yaml: `Id`, `Hash`, `EvidenceRef`, `Area`, `KeyRef` and
//! `Pseudonym`.

use std::fmt;

use aws_lc_rs::digest::{SHA256, digest};
use serde::{Deserialize, Serialize};
use uuid::{Uuid, Variant};

use crate::Malformed;

/// Gives a text type its conversions. Every way to make a value runs the check.
macro_rules! checked_text {
    ($name:ident, $what:literal, $check:path) => {
        impl $name {
            /// Takes a text that has the form of the contract.
            ///
            /// # Errors
            ///
            /// Returns [`Malformed`] for every other text.
            pub fn parse(text: impl Into<String>) -> Result<Self, Malformed> {
                let text = text.into();
                if $check(&text) {
                    Ok(Self(text))
                } else {
                    Err(Malformed::new($what))
                }
            }

            /// Returns the text.
            #[must_use]
            pub fn as_str(&self) -> &str {
                &self.0
            }
        }

        impl fmt::Display for $name {
            fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
                formatter.write_str(&self.0)
            }
        }

        impl TryFrom<String> for $name {
            type Error = Malformed;

            fn try_from(text: String) -> Result<Self, Malformed> {
                Self::parse(text)
            }
        }

        impl From<$name> for String {
            fn from(value: $name) -> Self {
                value.0
            }
        }
    };
}

/// A `UUIDv7` in its canonical text form. It sorts by creation time.
#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Hash, Serialize, Deserialize)]
#[serde(try_from = "String", into = "String")]
pub struct Id(String);

checked_text!(Id, "identifier", is_id);

impl Id {
    /// Returns a new identifier.
    #[must_use]
    pub fn generate() -> Self {
        Self(Uuid::now_v7().to_string())
    }
}

/// A hash value with its algorithm, e.g. `sha256:<hex>`.
#[derive(Debug, Clone, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[serde(try_from = "String", into = "String")]
pub struct Hash(String);

checked_text!(Hash, "hash", is_hash);

impl Hash {
    /// Returns the SHA-256 hash of data.
    #[must_use]
    pub fn sha256(data: &[u8]) -> Self {
        let mut text = String::from("sha256:");
        for octet in digest(&SHA256, data).as_ref() {
            text.push(hex_digit(octet >> 4));
            text.push(hex_digit(octet & 15));
        }
        Self(text)
    }

    /// Returns the hash itself, without the name of its algorithm.
    #[must_use]
    pub fn octets(&self) -> Vec<u8> {
        let digits = self.0.split_once(':').map_or("", |(_, digits)| digits);
        let (pairs, _) = digits.as_bytes().as_chunks();
        let octet = |[high, low]: &[u8; 2]| (value_of(*high) << 4) | value_of(*low);
        pairs.iter().map(octet).collect()
    }
}

/// Names an entry of the evidence chain (K13).
#[derive(Debug, Clone, PartialEq, Eq, Hash, Serialize, Deserialize)]
pub struct EvidenceRef {
    /// The place of the entry in the chain.
    pub sequence: u64,
    /// The hash of the entry.
    pub hash: Hash,
}

/// An area within the installation (I-15).
#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Hash, Serialize, Deserialize)]
#[serde(try_from = "String", into = "String")]
pub struct Area(String);

checked_text!(Area, "area", is_area);

/// Names a key as `<purpose>/<key>@<version>`. It is never the key itself.
#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Hash, Serialize, Deserialize)]
#[serde(try_from = "String", into = "String")]
pub struct KeyRef(String);

checked_text!(KeyRef, "key reference", is_key_ref);

impl KeyRef {
    /// Returns the purpose, e.g. `k13.checkpoint`.
    #[must_use]
    pub fn purpose(&self) -> &str {
        self.0.split_once('/').map_or("", |(purpose, _)| purpose)
    }

    /// Returns the reference without its version, e.g. `k13.checkpoint/classical`.
    #[must_use]
    pub fn key(&self) -> &str {
        self.0.rsplit_once('@').map_or("", |(key, _)| key)
    }

    /// Returns the version, or `None` for a number that no key has, such as `01`.
    #[must_use]
    pub fn version(&self) -> Option<u32> {
        let (_, digits) = self.0.rsplit_once('@')?;
        let version: u32 = digits.parse().ok()?;
        (version.to_string() == digits).then_some(version)
    }
}

/// Stands for a person (`p-`), an agent definition (`a-`), a service account (`sa-`) or a service
/// (`s-`) without naming it (contract k02.access-token.v1).
#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Hash, Serialize, Deserialize)]
#[serde(try_from = "String", into = "String")]
pub struct Pseudonym(String);

checked_text!(Pseudonym, "pseudonym", is_pseudonym);

impl Pseudonym {
    /// Reports whether the pseudonym stands for a person.
    #[must_use]
    pub fn is_person(&self) -> bool {
        self.0.starts_with("p-")
    }

    /// Reports whether the pseudonym stands for an agent.
    #[must_use]
    pub fn is_agent(&self) -> bool {
        self.0.starts_with("a-")
    }
}

/// Returns the lower-case hexadecimal digit of a value below 16.
fn hex_digit(value: u8) -> char {
    char::from(if value < 10 {
        b'0' + value
    } else {
        b'a' + value - 10
    })
}

/// Returns the value of a lower-case hexadecimal digit.
fn value_of(digit: u8) -> u8 {
    if digit.is_ascii_digit() {
        digit - b'0'
    } else {
        digit - b'a' + 10
    }
}

fn is_id(text: &str) -> bool {
    Uuid::try_parse(text).is_ok_and(|parsed| {
        parsed.get_version_num() == 7
            && parsed.get_variant() == Variant::RFC4122
            && parsed.to_string() == text
    })
}

fn is_hash(text: &str) -> bool {
    let (digits, length) = match text.split_once(':') {
        Some(("sha256" | "sha3-256", digits)) => (digits, 64),
        Some(("sha384", digits)) => (digits, 96),
        Some(("sha512", digits)) => (digits, 128),
        _ => return false,
    };
    digits.len() == length && digits.bytes().all(is_hex)
}

fn is_area(text: &str) -> bool {
    (2..=63).contains(&text.len()) && is_word(text, b"-")
}

fn is_key_ref(text: &str) -> bool {
    let Some((purpose, rest)) = text.split_once('/') else {
        return false;
    };
    let Some((key, version)) = rest.rsplit_once('@') else {
        return false;
    };
    is_word(purpose, b".-")
        && is_word(key, b"._-")
        && !version.is_empty()
        && version.bytes().all(|octet| octet.is_ascii_digit())
}

fn is_pseudonym(text: &str) -> bool {
    match text.split_once('-') {
        Some(("p" | "a" | "sa", rest)) => rest.len() == 26 && is_word(rest, b""),
        Some(("s", rest)) => is_area(rest),
        _ => false,
    }
}

fn is_hex(octet: u8) -> bool {
    octet.is_ascii_digit() || (b'a'..=b'f').contains(&octet)
}

/// Reports whether a text starts with a lower-case letter or digit and has only these and the
/// allowed marks.
fn is_word(text: &str, marks: &[u8]) -> bool {
    let is_plain = |octet: u8| octet.is_ascii_digit() || octet.is_ascii_lowercase();
    text.bytes().next().is_some_and(is_plain)
        && text
            .bytes()
            .all(|octet| is_plain(octet) || marks.contains(&octet))
}

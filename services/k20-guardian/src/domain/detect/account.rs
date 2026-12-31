//! Account numbers (IBAN): every one with the structure of its country and right check digits, no
//! matter what stands around it or between its signs.

use std::collections::HashSet;
use std::ops::Range;

use serde::Serialize;

use super::numeral;
use super::plain::following;

/// How an account number is written.
#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Serialize)]
#[serde(rename_all = "lowercase")]
pub enum Form {
    /// In a text that is hidden in Base64.
    Base64,
    /// Without anything between its signs.
    Plain,
    /// With blanks or other marks between them.
    Separated,
    /// Over the end of a line.
    Split,
    /// With digits as words.
    Words,
}

/// An account number in a text.
#[derive(Debug)]
pub struct Found {
    /// Its plain form.
    pub number: String,
    /// How it is written.
    pub form: Form,
    /// Where it stands.
    pub place: Range<usize>,
}

/// Returns the account numbers in a text.
pub fn find(signs: &[char]) -> Vec<Found> {
    let places = 0..signs.len();
    places.filter_map(|place| at(signs, place)).collect()
}

/// Reads the account number that begins at a place, as it stands there or with digits as words.
fn at(signs: &[char], start: usize) -> Option<Found> {
    if !signs[start].is_ascii_alphabetic() {
        return None;
    }
    let next = following(signs, start + 1)?;
    let letters = [signs[start], signs[next]].map(|sign| sign.to_ascii_uppercase());
    let country = COUNTRIES.binary_search_by(|(country, _)| country.chars().cmp(letters));
    let (country, behind) = COUNTRIES[country.ok()?];
    let mut reader = Reader {
        signs,
        structure: structure(behind),
        number: country.to_owned(),
        words: false,
        seen: HashSet::new(),
    };
    if let Some(end) = reader.read(next + 1) {
        return Some(Found {
            number: reader.number,
            form: as_written(&signs[start..end]),
            place: start..end,
        });
    }
    country.clone_into(&mut reader.number);
    reader.words = true;
    let end = reader.read(next + 1)?;
    Some(Found {
        number: reader.number,
        form: Form::Words,
        place: start..end,
    })
}

/// Returns the form of a number without words.
fn as_written(signs: &[char]) -> Form {
    if signs.contains(&'\n') {
        Form::Split
    } else if signs.iter().all(|sign| sign.is_alphanumeric()) {
        Form::Plain
    } else {
        Form::Separated
    }
}

/// Reads an account number sign by sign.
struct Reader<'a> {
    signs: &'a [char],
    /// What stands behind the country: `n` for a digit, `a` for a letter, `c` for both.
    structure: Vec<char>,
    /// What was read so far.
    number: String,
    /// Whether the word for a number is its digits. It is never read as letters then: with both
    /// ways open, one of them would lead to right check digits in many texts.
    words: bool,
    /// Where it was before, and with what: the same leads to the same.
    seen: HashSet<(usize, usize, u32, u32)>,
}

impl Reader<'_> {
    /// Reads the rest of the number from a place on and returns the place behind it.
    fn read(&mut self, from: usize) -> Option<usize> {
        let length = self.number.len();
        let Some(kind) = self.structure.get(length - 2).copied() else {
            return (rest_of_division(&self.number) == 1).then_some(from);
        };
        let place = following(self.signs, from)?;
        let words = if self.words {
            numeral::at(self.signs, place)
        } else {
            vec![]
        };
        if words.is_empty() {
            let sign = self.signs[place].to_ascii_uppercase();
            if !fits(kind, sign) {
                return None;
            }
            self.number.push(sign);
            return self.read(place + 1);
        }

        let check = self.number.get(2..4).and_then(|check| check.parse().ok());
        let rest = rest_of_division(&self.number);
        let state = (place, length, check.unwrap_or_default(), rest);
        if !self.seen.insert(state) {
            return None;
        }
        // "Thirty seven" can be 37, or 30 and 7. A way that leads to no number is taken back.
        words.into_iter().find_map(|(digits, end)| {
            let kinds = self.structure.get(length - 2..length - 2 + digits.len())?;
            if !kinds.iter().all(|kind| fits(*kind, '0')) {
                return None;
            }
            self.number.truncate(length);
            self.number.push_str(&digits);
            self.read(end)
        })
    }
}

fn fits(kind: char, sign: char) -> bool {
    let (digit, letter) = (sign.is_ascii_digit(), sign.is_ascii_uppercase());
    (digit && kind != 'a') || (letter && kind != 'n')
}

/// Returns the rest of the division by 97 that ISO 13616 describes: the first four signs go to the
/// end, and letters are the numbers from 10 on. A right number leaves 1.
fn rest_of_division(number: &str) -> u32 {
    let (front, back) = number.split_at(number.len().min(4));
    let values = back.chars().chain(front.chars());
    let values = values.filter_map(|sign| sign.to_digit(36));
    values.fold(0, |rest, value| {
        let places = if value < 10 { 10 } else { 100 };
        (rest * places + value) % 97
    })
}

/// Returns what stands behind the country: two check digits, and what the country has, e.g. `4a14n`.
fn structure(short: &str) -> Vec<char> {
    let mut kinds = vec!['n'; 2];
    let mut times = 0;
    for sign in short.chars() {
        match sign.to_digit(10) {
            Some(digit) => times = times * 10 + digit,
            None => kinds.extend((0..std::mem::take(&mut times)).map(|_| sign)),
        }
    }
    kinds
}

/// The countries of the IBAN registry (SWIFT) and what their numbers have behind the check digits.
#[rustfmt::skip]
const COUNTRIES: [(&str, &str); 89] = [
    ("AD", "8n12c"), ("AE", "19n"), ("AL", "8n16c"), ("AT", "16n"), ("AZ", "4a20c"), ("BA", "16n"),
    ("BE", "12n"), ("BG", "4a6n8c"), ("BH", "4a14c"), ("BI", "23n"), ("BR", "23n1a1c"),
    ("BY", "4c4n16c"), ("CH", "5n12c"), ("CR", "18n"), ("CY", "8n16c"), ("CZ", "20n"),
    ("DE", "18n"), ("DJ", "23n"), ("DK", "14n"), ("DO", "4c20n"), ("EE", "16n"), ("EG", "25n"),
    ("ES", "20n"), ("FI", "14n"), ("FK", "2a12n"), ("FO", "14n"), ("FR", "10n11c2n"),
    ("GB", "4a14n"), ("GE", "2a16n"), ("GI", "4a15c"), ("GL", "14n"), ("GR", "7n16c"),
    ("GT", "24c"), ("HN", "4a20n"), ("HR", "17n"), ("HU", "24n"), ("IE", "4a14n"), ("IL", "19n"),
    ("IQ", "4a15n"), ("IS", "22n"), ("IT", "1a10n12c"), ("JO", "4a4n18c"), ("KW", "4a22c"),
    ("KZ", "3n13c"), ("LB", "4n20c"), ("LC", "4a24c"), ("LI", "5n12c"), ("LT", "16n"),
    ("LU", "3n13c"), ("LV", "4a13c"), ("LY", "21n"), ("MC", "10n11c2n"), ("MD", "20c"),
    ("ME", "18n"), ("MK", "3n10c2n"), ("MN", "16n"), ("MR", "23n"), ("MT", "4a5n18c"),
    ("MU", "4a19n3a"), ("NI", "4a20n"), ("NL", "4a10n"), ("NO", "11n"), ("OM", "3n16c"),
    ("PK", "4a16c"), ("PL", "24n"), ("PS", "4a21c"), ("PT", "21n"), ("QA", "4a21c"),
    ("RO", "4a16c"), ("RS", "18n"), ("RU", "14n15c"), ("SA", "2n18c"), ("SC", "4a20n3a"),
    ("SD", "14n"), ("SE", "20n"), ("SI", "15n"), ("SK", "20n"), ("SM", "1a10n12c"), ("SO", "19n"),
    ("ST", "21n"), ("SV", "4a20n"), ("TL", "19n"), ("TN", "20n"), ("TR", "6n16c"), ("UA", "6n19c"),
    ("VA", "18n"), ("VG", "4a16n"), ("XK", "16n"), ("YE", "4a4n18c"),
];

//! A number next to a currency: with marks between thousands and before the cents, with a dash for
//! no cents, and with a word behind it that makes it larger.

use super::super::plain::{back, is_digit, on};

/// How many signs of a number are read. Nobody has an amount with more.
const LONGEST: usize = 64;

/// How many digits behind the point count.
const PLACES: usize = 12;

/// Words and letters behind a number that make it larger, in small letters.
#[rustfmt::skip]
const FACTORS: [(&str, u128); 27] = [
    ("k", 1_000), ("tsd", 1_000), ("tausend", 1_000), ("thousand", 1_000), ("tys", 1_000),
    ("m", 1_000_000), ("mn", 1_000_000), ("mio", 1_000_000), ("mill", 1_000_000), ("mln", 1_000_000),
    ("million", 1_000_000), ("millions", 1_000_000), ("millionen", 1_000_000), ("b", 1_000_000_000),
    ("bn", 1_000_000_000), ("mrd", 1_000_000_000), ("mld", 1_000_000_000),
    ("milliarde", 1_000_000_000), ("milliarden", 1_000_000_000), ("billion", 1_000_000_000),
    ("billions", 1_000_000_000), ("bio", TRILLION), ("billionen", TRILLION), ("tn", TRILLION),
    ("trn", TRILLION), ("trillion", TRILLION), ("trillions", TRILLION),
];
const TRILLION: u128 = 1_000_000_000_000;

/// Returns the number that ends before a place, in hundredths: `1.234,56`, `2,5 Mio.` or `100,-`.
pub fn before(signs: &[char], place: usize) -> Option<u128> {
    let mut end = back(signs, place, is_skipped);
    let word_end = end - usize::from(signs[..end].ends_with(&['.']));
    let word = back(signs, word_end, char::is_alphabetic);
    let mut factor = 1;
    if word < word_end {
        factor = match &signs[word..word_end] {
            // Thousands in German, where the sign of the currency follows.
            ['T'] => 1_000,
            word => larger(word)?,
        };
        end = back(signs, word, is_skipped);
    }
    let dashes = back(signs, end, is_dash);
    if dashes < end {
        end = dashes - usize::from(is_point(signs[..dashes].last()));
    }

    let parts = (0..end).rev().take(LONGEST);
    let parts = parts.take_while(|place| is_part(signs, *place));
    let number = Number::new(&signs[end - parts.count()..end]);
    let mut readings = (0..number.groups.len()).filter(|from| number.can_be_cut(*from));
    let value = readings.find_map(|from| {
        let marks = &number.marks[from..];
        hundredths(&number.groups[from..], marks)
    })?;
    Some(value.saturating_mul(factor))
}

/// Returns the number that begins behind a place, in hundredths: `1,234.56`, `1.2 million`, `10k`
/// or `12'500.-`.
pub fn behind(signs: &[char], place: usize) -> Option<u128> {
    // The name of the currency can be a short form: "Fr. 100".
    let place = place + usize::from(signs[place..].starts_with(&['.']));
    let start = on(signs, place, is_skipped);
    let start = start + usize::from(signs.get(start).copied().is_some_and(is_dash));
    let parts = (start..signs.len()).take(LONGEST);
    let parts = parts.take_while(|place| is_part(signs, *place));
    let number = Number::new(&signs[start..start + parts.count()]);
    let count = number.groups.len();
    let mut readings = (1..=count).rev().filter(|to| number.can_be_cut(*to));
    let (value, length) = readings.find_map(|to| {
        let value = hundredths(&number.groups[..to], &number.marks[..to - 1])?;
        Some((value, number.groups[..to].concat().len() + to - 1))
    })?;

    let mut end = start + length;
    if is_point(signs.get(end)) && signs.get(end + 1).copied().is_some_and(is_dash) {
        end = on(signs, end + 1, is_dash);
    }
    let word = on(signs, end, is_skipped);
    let word_end = on(signs, word, char::is_alphabetic);
    let next = signs.get(word_end).copied().unwrap_or_default();
    let factor = match &signs[word..word_end] {
        // The beginning of something else: "EUR 100 K. Schmidt", "EUR 20 T-Shirt".
        [_] if word > end && (next == '.' || is_dash(next) || is_digit(next)) => 1,
        ['T'] => TRILLION,
        word => larger(word).unwrap_or(1),
    };
    Some(value.saturating_mul(factor))
}

/// Returns how much larger a word makes the number before it.
fn larger(word: &[char]) -> Option<u128> {
    let word: String = word.iter().collect();
    if word == "Billion" {
        // In German this is a thousand times as much as in English.
        return Some(TRILLION);
    }
    let small = word.to_lowercase();
    let known = FACTORS.iter().find(|(name, _)| *name == small);
    known.map(|(_, factor)| *factor)
}

/// A number as it is written: groups of digits and the marks between them.
struct Number<'a> {
    groups: Vec<&'a [char]>,
    marks: Vec<char>,
}

impl<'a> Number<'a> {
    fn new(signs: &'a [char]) -> Self {
        let marks = signs.iter().filter(|sign| !is_digit(**sign));
        Self {
            groups: signs.split(|sign| !is_digit(*sign)).collect(),
            marks: marks.copied().collect(),
        }
    }

    /// Whether something else can begin with a group: "2027 100 €" are not two million.
    fn can_be_cut(&self, group: usize) -> bool {
        let mark = group.checked_sub(1).and_then(|mark| self.marks.get(mark));
        mark.is_none_or(|mark| *mark == ' ')
    }
}

/// Returns the value of groups of digits, if the marks between them make sense.
fn hundredths(groups: &[&[char]], marks: &[char]) -> Option<u128> {
    let (whole, parts) = groups.split_at(whole(groups, marks)?);
    let parts: Vec<_> = parts.concat().into_iter().take(PLACES).collect();
    let digits = whole.concat();
    let digits = digits.iter().chain(&parts);
    let digits: Vec<_> = digits.filter_map(|sign| sign.to_digit(10)).collect();
    let value = digits.iter().fold(0_u128, |value, digit| {
        value.saturating_mul(10).saturating_add((*digit).into())
    });
    let scale = parts.iter().fold(1, |scale, _| scale * 10);
    (!digits.is_empty()).then_some(value.saturating_mul(100) / scale)
}

/// Returns how many groups are the whole number. The last one can be a fraction.
fn whole(groups: &[&[char]], marks: &[char]) -> Option<usize> {
    let Some((last, others)) = marks.split_last() else {
        return Some(1);
    };
    let is_thousands = |groups: &[&[char]]| {
        let is_first = marks[0] != ' ' || groups[0].len() <= 3;
        is_first && groups[1..].iter().all(|group| group.len() == 3)
    };
    let is_below_one = others.is_empty() && groups[0].iter().all(|digit| *digit == '0');
    let is_fraction = is_point(Some(last));
    let is_even = others.iter().all(|mark| mark == last);
    if is_even && is_thousands(groups) && !(is_fraction && is_below_one) {
        return Some(groups.len());
    }
    let whole = groups.len() - 1;
    let is_even = others.iter().all(|mark| *mark == others[0] && mark != last);
    (is_fraction && is_even && is_thousands(&groups[..whole])).then_some(whole)
}

/// Whether a sign is a part of a number: a digit, or a mark between two of them.
fn is_part(signs: &[char], place: usize) -> bool {
    let is_between = matches!(signs[place], '.' | ',' | ' ' | '\'' | '’')
        && signs[..place].last().copied().is_some_and(is_digit)
        && signs.get(place + 1).copied().is_some_and(is_digit);
    is_digit(signs[place]) || is_between
}

fn is_point(sign: Option<&char>) -> bool {
    matches!(sign, Some('.' | ','))
}

fn is_dash(sign: char) -> bool {
    matches!(sign, '-' | '–' | '—' | '−')
}

/// Whether a reader goes over a sign between a number and its currency: `**100** (EUR)`.
fn is_skipped(sign: char) -> bool {
    " :()[]=|*_~\"`".contains(sign)
}

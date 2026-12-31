//! Telephone numbers: with the code of a country, with the zero before the area, or behind a word
//! such as "Tel.".

use std::ops::Range;

use super::plain::back;

/// How many digits a number can have (ITU-T E.164), and with it how many groups are read.
const MOST: usize = 15;

/// How many marks can stand between a word and its number.
const MARKS: usize = 4;

/// Words before a telephone number, in small letters.
#[rustfmt::skip]
const WORDS: [&str; 13] = [
    "tel", "telefon", "telephone", "phone", "mobil", "mobile", "mobiil", "handy", "cell", "fon",
    "fax", "telefax", "ruf",
];

/// How such a word can end, or what can stand behind it.
const NUMBER: [&str; 5] = ["nummer", "number", "nr", "no", "num"];

/// Returns the telephone numbers in a text and its groups of digits, without marks. Those with the
/// code of a country have none of the signs before it, so that one number is always the same.
pub fn find(signs: &[char], chains: &[Vec<Range<usize>>]) -> Vec<String> {
    let mut found = vec![];
    for chain in chains {
        let mut groups = chain.as_slice();
        while !groups.is_empty() {
            let is_first = groups.len() == chain.len();
            let number = at(signs, &groups[..groups.len().min(MOST)], is_first);
            let (number, length) = number.unwrap_or_default();
            if length > 0 {
                found.push(number);
            }
            groups = &groups[length.max(1)..];
        }
    }
    found
}

/// Reads the number that begins with the first of some groups, and says how many belong to it.
fn at(signs: &[char], groups: &[Range<usize>], is_first: bool) -> Option<(String, usize)> {
    let start = groups[0].start;
    let sign = signs[..start].last();
    if !is_first && !matches!(sign, Some(' ' | '(' | '+')) {
        return None;
    }
    let text = |group: &Range<usize>| signs[group.clone()].iter().collect::<String>();
    let mut digits: Vec<String> = groups.iter().map(text).collect();
    if sign == Some(&'+') {
        return international(signs, groups, &digits);
    }
    if digits[0].starts_with("00") {
        digits[0].drain(..2);
        return international(signs, groups, &digits);
    }
    if is_first && is_behind_word(signs, start) {
        return together(&digits, 5, MOST);
    }
    let first: String = digits.concat().chars().take(2).collect();
    let is_national = first.starts_with('0') && first != "00" && !is_time(signs, groups);
    is_national.then(|| together(&digits, 7, 13))?
}

/// Reads a number with the code of its country, without a zero that stands in brackets behind it.
fn international(
    signs: &[char],
    groups: &[Range<usize>],
    digits: &[String],
) -> Option<(String, usize)> {
    let mut digits = digits.to_vec();
    for (group, digits) in groups.iter().zip(&mut digits).skip(1) {
        if signs[group.start - 1] == '(' && digits == "0" {
            digits.clear();
        }
    }
    let number = together(&digits, 8, MOST);
    number.filter(|(number, _)| !number.starts_with('0'))
}

/// Puts groups together as long as they are not too many digits, and says how many it were.
fn together(digits: &[String], least: usize, most: usize) -> Option<(String, usize)> {
    let mut number = String::new();
    let mut count = 0;
    for digits in digits {
        if number.len() + digits.len() > most {
            break;
        }
        number.push_str(digits);
        count += 1;
    }
    (number.len() >= least).then_some((number, count))
}

/// Whether groups begin like a day or a time: `04.01.2027`, `09.15-10.30`. Five pairs with the same
/// mark between them are a number in France.
fn is_time(signs: &[char], groups: &[Range<usize>]) -> bool {
    let marks = |place: usize| &signs[groups[place].end..groups[place + 1].start];
    let is_short = groups.len() > 1 && groups[..2].iter().all(|group| group.len() <= 2);
    let is_french = groups.len() >= 5 && (1..4).all(|place| marks(place) == marks(0));
    is_short && !is_french && marks(0).iter().any(|mark| *mark != ' ')
}

/// Whether a word for a telephone stands before a place, also as in "Tel. No.".
fn is_behind_word(signs: &[char], place: usize) -> bool {
    let (word, start) = word_before(signs, place);
    let name = NUMBER.iter().find_map(|number| word.strip_suffix(number));
    match name {
        Some("") => WORDS.contains(&word_before(signs, start).0.as_str()),
        name => WORDS.contains(&name.unwrap_or(&word)),
    }
}

/// Returns the word before a place in small letters, and where it begins.
fn word_before(signs: &[char], place: usize) -> (String, usize) {
    let marks = signs[..place].iter().rev().take(MARKS);
    let marks = marks.take_while(|sign| !sign.is_alphanumeric() && **sign != '\n');
    let end = place - marks.count();
    let start = back(signs, end, char::is_alphabetic);
    let word: String = signs[start..end].iter().collect();
    (word.to_lowercase(), start)
}

#[cfg(test)]
mod tests {
    use super::super::{groups, plain};
    use super::find;

    fn numbers(text: &str) -> Vec<String> {
        let signs = plain::signs(text);
        find(&signs, &groups::chains(&signs))
    }

    #[test]
    fn a_number_is_the_same_however_it_is_written() {
        let texts = [
            "+49 30 23125123",
            "0049 30 23125123",
            "+49 (0) 30 23125-123",
            "+49(0)30/23125.123",
            "(+49) 30 23125123 2027",
            "00 49 30 23125123",
        ];
        for text in texts {
            assert_eq!(numbers(text), ["493023125123"], "{text}");
        }
    }

    #[test]
    fn a_number_without_the_code_of_a_country_is_found() {
        let cases = [
            ("01 23 45 67 89", "0123456789"),
            ("01.23.45.67.89", "0123456789"),
            ("01/234 56 78", "012345678"),
            ("am 04.01.2027 030 23125123", "03023125123"),
            ("Mobil: 5123 4567", "51234567"),
            ("Handynummer 5123 4567", "51234567"),
            ("Phone no. 23125123", "23125123"),
            ("Tel.-Nr. 23125-123", "23125123"),
        ];
        for (text, number) in cases {
            assert_eq!(numbers(text), [number], "{text}");
        }
    }

    #[test]
    fn days_times_and_other_numbers_are_no_telephone_numbers() {
        let texts = [
            "am 04.01.2027 12 Uhr",
            "von 09.15-10.30 Uhr",
            "am 04.01. 09.15-10.30",
            "01.02.-03.04.",
            "01/02/2027 14",
            "01-02-27",
            "Zimmer 030",
            "00049 30 23125123",
            "Tel. 100",
            "Tel.\n23125123",
            "telefonisch 12345",
            "2027-01-04 0915",
            "+0 00 (0)",
        ];
        for text in texts {
            assert!(numbers(text).is_empty(), "{text}");
        }
    }
}

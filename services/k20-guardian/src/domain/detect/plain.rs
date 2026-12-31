//! One form of a text for all detectors. What looks like a letter or a digit is one, whatever its
//! shape or script, and what nobody sees is not there.

use unicode_normalization::UnicodeNormalization;
use unicode_properties::{GeneralCategory, UnicodeGeneralCategory};

/// How many marks can stand between two signs that a reader puts together.
const MOST_MARKS: usize = 8;

/// Returns the signs of a text as a reader takes them. Blanks are plain blanks, and every end of a
/// line is `\n`.
pub fn signs(text: &str) -> Vec<char> {
    text.nfkc().filter_map(taken_for).collect()
}

fn taken_for(sign: char) -> Option<char> {
    use GeneralCategory::{
        Control, DecimalNumber, EnclosingMark, Format, LineSeparator, NonspacingMark,
        ParagraphSeparator,
    };
    if matches!(sign, ' '..='~') {
        return Some(sign);
    }
    match (sign, sign.general_category()) {
        ('\t', _) => Some(' '),
        ('\n'..='\r' | '\u{85}', _) | (_, LineSeparator | ParagraphSeparator) => Some('\n'),
        // The first two are letters of Korean without a shape of their own.
        ('\u{115f}' | '\u{1160}', _) | (_, Control | Format | NonspacingMark | EnclosingMark) => {
            None
        }
        (_, DecimalNumber) => Some(digit(sign)),
        _ => Some(sign),
    }
}

/// Returns the place of the next letter or digit, if there are only a few marks before it.
pub fn following(signs: &[char], from: usize) -> Option<usize> {
    let ahead = signs.get(from..)?.iter().take(MOST_MARKS + 1);
    let marks = ahead.take_while(|sign| !sign.is_alphanumeric()).count();
    let place = from + marks;
    (marks <= MOST_MARKS && place < signs.len()).then_some(place)
}

/// Returns the place from which on all signs before another place are of a kind.
pub fn back(signs: &[char], place: usize, kind: impl Fn(char) -> bool) -> usize {
    let other = signs[..place].iter().rposition(|sign| !kind(*sign));
    other.map_or(0, |other| other + 1)
}

/// Returns the place up to which all signs from another place on are of a kind.
pub fn on(signs: &[char], place: usize, kind: impl Fn(char) -> bool) -> usize {
    let other = signs[place..].iter().position(|sign| !kind(*sign));
    other.map_or(signs.len(), |other| place + other)
}

/// Whether a sign is one of the plain digits. Those of other scripts were made plain.
pub fn is_digit(sign: char) -> bool {
    sign.is_ascii_digit()
}

/// Returns the plain form of a digit. The ten digits of a script follow each other, zero first.
fn digit(sign: char) -> char {
    let is_digit = |each: &char| each.general_category() == GeneralCategory::DecimalNumber;
    let before = (0..u32::from(sign)).rev().map_while(char::from_u32);
    let before = before.take_while(is_digit);
    let value = before.fold(0, |value, _| (value + 1) % 10);
    char::from_digit(value, 10).unwrap_or(sign)
}

#[cfg(test)]
mod tests {
    use super::signs;

    #[test]
    fn a_reader_takes_these_for_the_same() {
        let cases = [
            ("１２ ＡＢ", "12 AB"),
            ("𝟛𝟜 𝔻𝔼 ② ³", "34 DE 2 3"),
            ("٣٤ ७८ ᭐᭑ 𞥐𞥙", "34 78 01 09"),
            ("a\u{a0}b\u{2009}c\u{3000}d\te", "a b c d e"),
            ("1\u{200b}2\u{ad}3\u{feff}4\u{336}5\0", "12345"),
            ("1\u{3164}2\u{ffa0}3", "123"),
            ("a\r\nb\u{2028}c", "a\n\nb\nc"),
            ("fu\u{308}nf", "fünf"),
        ];
        for (text, plain) in cases {
            assert_eq!(signs(text).iter().collect::<String>(), plain, "{text:?}");
        }
    }
}

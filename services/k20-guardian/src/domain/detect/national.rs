//! National numbers of persons, by their form, the day of birth in them and their check digits:
//! Estonia and Lithuania, Germany (tax and pension insurance), Austria and Switzerland.

use std::ops::Range;

use super::plain::{back, is_digit, on};

/// The number of a person in a text.
pub struct Found {
    /// Its plain form.
    pub number: String,
    /// Where it stands.
    pub place: Range<usize>,
}

/// Returns the national numbers in a text and its groups of digits.
pub fn find(signs: &[char], chains: &[Vec<Range<usize>>]) -> Vec<Found> {
    let in_chain = |chain: &Vec<Range<usize>>| {
        let starts = 0..chain.len();
        let found = starts.filter_map(|start| at(signs, &chain[start..], start == 0));
        found.collect::<Vec<_>>()
    };
    let insured = (0..signs.len()).filter_map(|place| insured(signs, place));
    chains.iter().flat_map(in_chain).chain(insured).collect()
}

/// Reads the number that begins with the first of some groups: in one group, in the groups people
/// use for it, or in all groups that stand there.
fn at(signs: &[char], groups: &[Range<usize>], is_first: bool) -> Option<Found> {
    let mut digits: Vec<char> = vec![];
    let mut lengths = vec![];
    for (place, group) in groups.iter().enumerate() {
        digits.extend_from_slice(&signs[group.clone()]);
        if digits.len() > 13 {
            break;
        }
        lengths.push(group.len());
        let is_usual = matches!(lengths[..], [_] | [2, 3, 3, 3] | [4, 6] | [3, 4, 4, 2]);
        let is_whole = is_first && place + 1 == groups.len();
        if (is_usual || is_whole) && is_national(&values(&digits)) {
            return Some(Found {
                number: digits.into_iter().collect(),
                place: groups[0].start..group.end,
            });
        }
    }
    None
}

fn values(digits: &[char]) -> Vec<u32> {
    let values = digits.iter().filter_map(|digit| digit.to_digit(10));
    values.collect()
}

fn is_national(digits: &[u32]) -> bool {
    match digits.len() {
        10 => is_austrian(digits),
        11 => is_baltic(digits) || is_german(digits),
        13 => digits.starts_with(&[7, 5, 6]) && is_swiss(digits),
        _ => false,
    }
}

/// The codes of Estonia and Lithuania: century and sex, year, month, day, serial, check digit.
fn is_baltic(digits: &[u32]) -> bool {
    let rest = |weights: [u32; 10]| weighted(digits, &weights) % 11;
    let check = match rest([1, 2, 3, 4, 5, 6, 7, 8, 9, 1]) {
        10 => rest([3, 4, 5, 6, 7, 8, 9, 1, 2, 3]) % 10,
        check => check,
    };
    (1..=8).contains(&digits[0]) && is_day(&digits[5..7], &digits[3..5]) && digits[10] == check
}

/// The tax number of Germany: among the first ten digits one comes twice, or three times but not in
/// a row, and the last one is the check digit of ISO 7064, MOD 11,10.
fn is_german(digits: &[u32]) -> bool {
    let (front, check) = digits.split_at(10);
    let times = |digit| front.iter().filter(|each| **each == digit).count();
    let mut times: Vec<_> = (0..10).map(times).collect();
    times.sort_unstable();
    let is_usual = matches!(times[..], [0, 1, .., 2] | [0, 0, 1, .., 3]);
    let mut threes = front.windows(3);
    let in_a_row = threes.any(|three| three[0] == three[1] && three[1] == three[2]);
    let product = front.iter().fold(10, |product, digit| {
        // Where nothing is left, it is ten.
        let sum = (product + digit + 9) % 10 + 1;
        sum * 2 % 11
    });
    digits[0] != 0 && is_usual && !in_a_row && (11 - product) % 10 == check[0]
}

/// The insurance number of Austria: serial, check digit, day, month, year.
fn is_austrian(digits: &[u32]) -> bool {
    let check = weighted(digits, &[3, 7, 9, 0, 5, 8, 4, 2, 1, 6]) % 11;
    digits[0] != 0 && is_day(&digits[4..6], &digits[6..8]) && digits[3] == check
}

/// The insurance number of Switzerland, with the check digit of an EAN.
fn is_swiss(digits: &[u32]) -> bool {
    weighted(digits, &[1, 3, 1, 3, 1, 3, 1, 3, 1, 3, 1, 3, 1]) % 10 == 0
}

/// Reads the pension insurance number of Germany around its letter: area, day, month, year, letter,
/// serial, check digit, as in `65 170839 J 003`.
fn insured(signs: &[char], place: usize) -> Option<Found> {
    let letter = signs[place].to_ascii_uppercase();
    if !letter.is_ascii_uppercase() {
        return None;
    }
    let is_part = |sign| is_digit(sign) || sign == ' ';
    let (front, behind) = (back(signs, place, is_part), on(signs, place + 1, is_part));
    let is_digit = |place: &usize| is_digit(signs[*place]);
    let front: Vec<_> = (front..place).rev().filter(is_digit).take(8).collect();
    let behind: Vec<_> = (place + 1..behind).filter(is_digit).take(3).collect();
    let (start, end) = (*front.get(7)?, behind.get(2)? + 1);

    let front: String = front.iter().rev().map(|place| signs[*place]).collect();
    let behind: String = behind.iter().map(|place| signs[*place]).collect();
    let number = format!("{front}{letter}{behind}");
    // The letter counts as its place in the alphabet, with two digits.
    let digits = format!("{front}{:02}{behind}", letter.to_digit(36)? - 9);
    let digits = values(&digits.chars().collect::<Vec<_>>());
    let weights = [2, 1, 2, 5, 7, 1, 2, 1, 2, 1, 2, 1];
    let sums = digits.iter().zip(weights).map(|(digit, weight)| {
        let product = digit * weight;
        product / 10 + product % 10
    });
    let sum: u32 = sums.sum();
    let is_right = is_day(&digits[2..4], &digits[4..6]) && sum % 10 == digits[12];
    let around = [signs[..start].last(), signs.get(end)];
    let mut around = around.into_iter().flatten();
    let is_tied = around.any(|sign| sign.is_alphanumeric());
    (is_right && !is_tied).then_some(Found {
        number,
        place: start..end,
    })
}

/// Returns the sum of digits, each one multiplied by its weight.
fn weighted(digits: &[u32], weights: &[u32]) -> u32 {
    let products = digits.iter().zip(weights);
    products.map(|(digit, weight)| digit * weight).sum()
}

/// Whether two digits can be a day and two others a month.
fn is_day(day: &[u32], month: &[u32]) -> bool {
    let [day, month] = [day, month].map(|digits| digits[0] * 10 + digits[1]);
    (1..=31).contains(&day) && (1..=12).contains(&month)
}

#[cfg(test)]
mod tests {
    use super::super::{groups, plain};
    use super::find;

    fn numbers(text: &str) -> Vec<String> {
        let signs = plain::signs(text);
        let found = find(&signs, &groups::chains(&signs)).into_iter();
        found.map(|found| found.number).collect()
    }

    #[test]
    fn a_number_is_found_next_to_others() {
        let cases = [
            ("5 38001085718 2027", "38001085718"),
            ("36 574 261 809 2027", "36574261809"),
            ("2027 756.9217.0769.85", "7569217076985"),
            ("Nr. 5 65170839j003, 2027", "65170839J003"),
        ];
        for (text, number) in cases {
            assert_eq!(numbers(text), [number], "{text}");
        }
    }

    #[test]
    fn a_part_of_something_else_is_no_number() {
        let texts = [
            // The last three groups have right check digits.
            "2200 2210 2014 568",
            "x65170839J003",
            "65170839J0031",
            "65170839J004",
            "id38001085718",
            // There is no month with this number.
            "39913055718",
        ];
        for text in texts {
            assert!(numbers(text).is_empty(), "{text}");
        }
    }
}

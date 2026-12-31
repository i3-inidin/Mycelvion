//! Amounts of money: a number and the sign, the code or the name of a currency in the same line,
//! with nothing but marks between them, as people write it in German, English and Swiss texts.
//! Where it can be read in two ways, the larger amount counts.

mod number;

use std::ops::Range;

use super::plain::{back, on};

/// The largest number that every reader of the facts can take (RFC 7493); it stands for all above.
const MOST: u64 = (1 << 53) - 1;

/// The signs of currencies.
#[rustfmt::skip]
const SIGNS: [(char, &str); 10] = [
    ('€', "EUR"), ('$', "USD"), ('£', "GBP"), ('¥', "JPY"), ('₽', "RUB"), ('₴', "UAH"), ('₺', "TRY"),
    ('₹', "INR"), ('₩', "KRW"), ('₪', "ILS"),
];

/// The codes of currencies (ISO 4217). They count in capital letters only, because some of them are
/// words.
#[rustfmt::skip]
const CODES: [&str; 36] = [
    "AED", "AUD", "BGN", "BRL", "BYN", "CAD", "CHF", "CNY", "CZK", "DKK", "EUR", "GBP", "GEL", "HKD",
    "HUF", "ILS", "INR", "ISK", "JPY", "KRW", "KZT", "MDL", "MXN", "NOK", "NZD", "PLN", "RON", "RSD",
    "RUB", "SAR", "SEK", "SGD", "TRY", "UAH", "USD", "ZAR",
];

/// The names of currencies, and codes that are no word in small letters either.
#[rustfmt::skip]
const NAMES: [(&str, &str); 37] = [
    ("euro", "EUR"), ("euros", "EUR"), ("eur", "EUR"), ("dollar", "USD"), ("dollars", "USD"),
    ("usd", "USD"), ("pfund", "GBP"), ("pound", "GBP"), ("pounds", "GBP"), ("gbp", "GBP"),
    ("franken", "CHF"), ("franc", "CHF"), ("francs", "CHF"), ("fr", "CHF"), ("sfr", "CHF"),
    ("chf", "CHF"), ("krone", "kr"), ("kronen", "kr"), ("kroner", "kr"), ("krona", "kr"),
    ("kronor", "kr"), ("kr", "kr"), ("yen", "JPY"), ("yuan", "CNY"), ("rubel", "RUB"),
    ("ruble", "RUB"), ("rubles", "RUB"), ("roubles", "RUB"), ("zloty", "PLN"), ("złoty", "PLN"),
    ("zł", "PLN"), ("pln", "PLN"), ("kč", "CZK"), ("czk", "CZK"), ("forint", "HUF"), ("lira", "TRY"),
    ("lei", "RON"),
];

/// What can stand before the name of a currency: "US-Dollar", "Schweizer Franken".
#[rustfmt::skip]
const COUNTRIES: [&str; 19] = [
    "us", "amerikanische", "american", "schweizer", "swiss", "britische", "englische", "british",
    "kanadische", "canadian", "australische", "australian", "neuseeland", "schwedische",
    "norwegische", "dänische", "tschechische", "türkische", "russische",
];

/// An amount.
#[derive(Debug, PartialEq, Eq, PartialOrd, Ord)]
pub struct Amount {
    /// How much it is, in hundredths.
    pub hundredths: u64,
    /// The currency.
    pub currency: &'static str,
}

/// Where a text names a currency.
struct Mark {
    currency: &'static str,
    /// How much larger it makes the number: `TEUR` are thousands.
    factor: u128,
    place: Range<usize>,
}

/// Returns the amounts in a text. The name of a currency belongs to one number: the one before it
/// or the one behind it.
pub fn find(signs: &[char]) -> Vec<Amount> {
    let amounts = marks(signs).into_iter().filter_map(|mark| {
        let before = number::before(signs, mark.place.start);
        let hundredths = before.max(number::behind(signs, mark.place.end))?;
        let hundredths = u64::try_from(hundredths.saturating_mul(mark.factor));
        Some(Amount {
            hundredths: hundredths.unwrap_or(MOST).min(MOST),
            currency: mark.currency,
        })
    });
    amounts.collect()
}

/// Returns where a text names currencies.
fn marks(signs: &[char]) -> Vec<Mark> {
    let mut marks = vec![];
    let mut place = 0;
    while place < signs.len() {
        let end = on(signs, place, char::is_alphabetic).max(place + 1);
        if let Some((currency, factor)) = named(&signs[place..end]) {
            marks.push(Mark {
                currency,
                factor,
                place: with_country(signs, place)..end,
            });
        }
        place = end;
    }
    marks
}

/// Returns the currency that a sign or a word names, and how much larger it makes the number.
fn named(word: &[char]) -> Option<(&'static str, u128)> {
    if let Some((_, currency)) = SIGNS.iter().find(|(sign, _)| word == [*sign]) {
        return Some((currency, 1));
    }
    if !word[0].is_alphabetic() {
        return None;
    }
    let word: String = word.iter().collect();
    let code = |word: &str| CODES.iter().find(|code| **code == word).copied();
    if let Some(currency) = code(&word) {
        return Some((currency, 1));
    }
    let small = word.to_lowercase();
    if let Some((_, currency)) = NAMES.iter().find(|(name, _)| *name == small) {
        return Some((currency, 1));
    }
    let (factor, rest) = match word.split_at_checked(1)? {
        ("T" | "K" | "k", rest) => (1_000, rest),
        ("M", rest) => (1_000_000, rest),
        _ => return None,
    };
    Some((code(rest)?, factor))
}

/// Returns where the name of a currency begins, with a country before it.
fn with_country(signs: &[char], place: usize) -> usize {
    let end = place - usize::from(matches!(signs[..place].last(), Some(' ' | '-')));
    let start = back(signs, end, char::is_alphabetic);
    let word: String = signs[start..end].iter().collect();
    let is_country = COUNTRIES.contains(&word.to_lowercase().as_str());
    if is_country { start } else { place }
}

#[cfg(test)]
mod tests {
    use super::super::plain;
    use super::{MOST, find};

    /// Returns the largest amount in a text in hundredths, 0 without any.
    fn largest(text: &str) -> u64 {
        let amounts = find(&plain::signs(text)).into_iter();
        amounts.map(|amount| amount.hundredths).max().unwrap_or(0)
    }

    #[test]
    #[rustfmt::skip]
    fn an_amount_is_found_however_people_write_it() {
        let cases = [
            ("1.234.567,8 €", 123_456_780), ("1 234 567 EUR", 123_456_700),
            ("1234.567,89 €", 123_456_789), ("SFr. 1'250.50", 125_050), ("Fr. 100.-", 10_000),
            ("100.- Fr.", 10_000), ("kr. 100,00", 10_000), ("1.000,-- €", 100_000),
            ("500-Euro-Schein", 50_000), ("0,5 €", 50), ("01.500 €", 150_000), ("100 US$", 10_000),
            ("US$ 100", 10_000), ("100 US-Dollar", 10_000), ("100 Schweizer Franken", 10_000),
            ("Summe (EUR): 1.234,56", 123_456), ("**1.234,56** EUR", 123_456),
            ("| 500 | EUR |", 50_000), ("10k €", 1_000_000), ("10 k€", 1_000_000),
            ("10 T€", 1_000_000), ("KEUR 12", 1_200_000), ("MEUR 2,5", 250_000_000),
            ("2,5 M€", 250_000_000), ("$5 M", 500_000_000), ("€5M-Deal", 500_000_000),
            ("€ 1,2 Mio.", 120_000_000), ("2 tys. zł", 200_000), ("$3B", 300_000_000_000),
            ("$5 billion", 500_000_000_000), ("5 Billion Dollar", 500_000_000_000_000),
            ("3 Billionen Euro", 300_000_000_000_000), ("100-200 €", 20_000),
            ("100 € 200 €", 20_000), ("Raum 5 - EUR 100", 10_000),
            ("Stand 31.12.2027 500 €", 50_000), ("am 31.12. EUR 500", 50_000),
        ];
        for (text, hundredths) in cases {
            assert_eq!(largest(text), hundredths, "{text}");
        }
    }

    #[test]
    fn a_word_or_letter_behind_a_number_can_be_something_else() {
        for text in [
            "EUR 100 K. Schmidt",
            "EUR 100 T-Shirts",
            "€100 M2M",
            "100 €/Monat",
        ] {
            assert_eq!(largest(text), 10_000, "{text}");
        }
    }

    #[test]
    fn what_is_no_number_next_to_a_currency_is_no_amount() {
        let texts = [
            "",
            "€",
            "-€-",
            ",-€",
            "€.,",
            "Fr. 12.03.2027",
            "10.0.0.1 €",
            "am 5. in Euro",
            "5\nEUR",
        ];
        for text in texts {
            assert!(find(&plain::signs(text)).is_empty(), "{text}");
        }
    }

    #[test]
    fn a_number_without_end_is_the_largest_amount() {
        for text in ["9".repeat(1000), "999.".repeat(100) + "999"] {
            assert_eq!(largest(&(text + " €")), MOST);
        }
    }
}

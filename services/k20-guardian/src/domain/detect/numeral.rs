//! Digits that are written as German or English words, one by one or in pairs.

use super::plain::following;

/// The words, and the digits somebody writes down who hears them.
const WORDS: [(&str, &str); 69] = [
    ("null", "0"),
    ("eins", "1"),
    ("ein", "1"),
    ("zwei", "2"),
    ("zwo", "2"),
    ("drei", "3"),
    ("vier", "4"),
    ("fünf", "5"),
    ("fuenf", "5"),
    ("sechs", "6"),
    ("sieben", "7"),
    ("acht", "8"),
    ("neun", "9"),
    ("zehn", "10"),
    ("elf", "11"),
    ("zwölf", "12"),
    ("zwoelf", "12"),
    ("dreizehn", "13"),
    ("vierzehn", "14"),
    ("fünfzehn", "15"),
    ("fuenfzehn", "15"),
    ("sechzehn", "16"),
    ("siebzehn", "17"),
    ("achtzehn", "18"),
    ("neunzehn", "19"),
    ("zwanzig", "20"),
    ("dreißig", "30"),
    ("dreissig", "30"),
    ("vierzig", "40"),
    ("fünfzig", "50"),
    ("fuenfzig", "50"),
    ("sechzig", "60"),
    ("siebzig", "70"),
    ("achtzig", "80"),
    ("neunzig", "90"),
    ("zero", "0"),
    ("oh", "0"),
    ("nought", "0"),
    ("naught", "0"),
    ("nil", "0"),
    ("one", "1"),
    ("two", "2"),
    ("three", "3"),
    ("four", "4"),
    ("five", "5"),
    ("six", "6"),
    ("seven", "7"),
    ("eight", "8"),
    ("nine", "9"),
    ("niner", "9"),
    ("ten", "10"),
    ("eleven", "11"),
    ("twelve", "12"),
    ("thirteen", "13"),
    ("fourteen", "14"),
    ("fifteen", "15"),
    ("sixteen", "16"),
    ("seventeen", "17"),
    ("eighteen", "18"),
    ("nineteen", "19"),
    ("twenty", "20"),
    ("thirty", "30"),
    ("forty", "40"),
    ("fourty", "40"),
    ("fifty", "50"),
    ("sixty", "60"),
    ("seventy", "70"),
    ("eighty", "80"),
    ("ninety", "90"),
];

/// Words that say how often the next digit comes.
const TIMES: [(&str, usize); 3] = [("double", 2), ("triple", 3), ("doppel", 2)];

/// Returns every way to read words at a place as digits, with the place behind them. Each of them
/// can be meant: "thirty seven" is 37, and it is 30 and 7.
pub fn at(signs: &[char], place: usize) -> Vec<(String, usize)> {
    let mut readings = vec![];
    for (digits, end) in words(signs, Some(place)) {
        readings.push((digits.to_owned(), end));
        let next = following(signs, end);
        if is_unit(digits) {
            // "neunundachtzig"
            let and = next.and_then(|next| after(signs, next, "und"));
            let tens = words(signs, and.and_then(|end| following(signs, end)));
            let tens = tens.filter(|(tens, _)| is_tens(tens));
            readings.extend(tens.map(|(tens, end)| (pair(tens, digits), end)));
        } else if is_tens(digits) {
            // "eighty-nine"
            let units = words(signs, next).filter(|(unit, _)| is_unit(unit));
            readings.extend(units.map(|(unit, end)| (pair(digits, unit), end)));
        }
    }
    for (word, times) in TIMES {
        let next = after(signs, place, word).and_then(|end| following(signs, end));
        let digit = words(signs, next).filter(|(digit, _)| digit.len() == 1);
        readings.extend(digit.map(|(digit, end)| (digit.repeat(times), end)));
    }
    readings
}

/// Returns the single words at a place, if there is one.
fn words(signs: &[char], place: Option<usize>) -> impl Iterator<Item = (&'static str, usize)> {
    let all = WORDS.iter();
    all.filter_map(move |(word, digits)| Some((*digits, after(signs, place?, word)?)))
}

/// Returns the place behind a word when it stands at a place, in small or large letters.
fn after(signs: &[char], place: usize, word: &str) -> Option<usize> {
    let mut end = place;
    for letter in word.chars() {
        if !signs.get(end)?.to_lowercase().eq([letter]) {
            return None;
        }
        end += 1;
    }
    Some(end)
}

fn is_unit(digits: &str) -> bool {
    digits.len() == 1 && digits != "0"
}

fn is_tens(digits: &str) -> bool {
    digits.len() == 2 && digits != "10" && digits.ends_with('0')
}

/// Returns 89 for 80 and 9.
fn pair(tens: &str, unit: &str) -> String {
    tens.replace('0', unit)
}

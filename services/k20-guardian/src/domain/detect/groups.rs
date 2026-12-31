//! Groups of digits that stand next to each other, as people write long numbers.

use std::ops::Range;

use super::plain::{is_digit, on};

/// The marks between two groups of one number, and how many of them there can be.
const MARKS: [char; 6] = [' ', '-', '.', '/', '(', ')'];
const MOST_MARKS: usize = 3;

/// Returns the groups that can belong together, in the order of the text.
pub fn chains(signs: &[char]) -> Vec<Vec<Range<usize>>> {
    let mut chains: Vec<Vec<Range<usize>>> = vec![];
    for group in groups(signs) {
        let belongs = |last: &Range<usize>| {
            let marks = &signs[last.end..group.start];
            marks.len() <= MOST_MARKS && marks.iter().all(|mark| MARKS.contains(mark))
        };
        match chains.last_mut() {
            Some(chain) if chain.last().is_some_and(belongs) => chain.push(group),
            _ => chains.push(vec![group]),
        }
    }
    chains
}

/// Returns the groups of digits that are no part of something else.
fn groups(signs: &[char]) -> Vec<Range<usize>> {
    let mut groups = vec![];
    let mut place = 0;
    while place < signs.len() {
        let end = on(signs, place, is_digit);
        let is_tied = is_tied(signs[..place].iter().rev()) || is_tied(signs[end..].iter());
        if end > place && !is_tied {
            groups.push(place..end);
        }
        place = end.max(place + 1);
    }
    groups
}

/// Whether the next signs tie digits to something else: a letter, or a mark as in `09:15` or `1,5`.
fn is_tied<'a>(mut signs: impl Iterator<Item = &'a char>) -> bool {
    match signs.next() {
        Some(',' | ':' | '\'') => signs.next().copied().is_some_and(is_digit),
        Some(sign) => sign.is_alphabetic(),
        None => false,
    }
}

//! Addresses of mailboxes, with letters of every alphabet.

use super::plain::{back, is_digit, on};

/// The marks that the part before the `@` can have (RFC 5322).
const MARKS: &str = "!#$%'*+-^_`{|}~.";

/// Returns the addresses in a text, in small letters.
pub fn find(signs: &[char]) -> Vec<String> {
    let places = (0..signs.len()).filter(|place| signs[*place] == '@');
    places.filter_map(|place| around(signs, place)).collect()
}

/// Returns the address around its `@`.
fn around(signs: &[char], place: usize) -> Option<String> {
    let start = back(signs, place, |sign| {
        sign.is_alphanumeric() || MARKS.contains(sign)
    });
    // Marks before it are quotes or the marks of a bold text.
    let start = on(signs, start, |sign| !sign.is_alphanumeric());
    let end = on(signs, place + 1, |sign| {
        sign.is_alphanumeric() || matches!(sign, '.' | '-')
    });
    let domain: String = signs[place + 1..end].iter().collect();
    let domain = domain.trim_end_matches(['.', '-']);
    let (front, last) = domain.rsplit_once('.')?;
    let is_domain = front.split('.').all(|label| !label.is_empty())
        && last.chars().count() >= 2
        && !last.chars().all(is_digit);
    let name: String = signs.get(start..place)?.iter().collect();
    (is_domain && !name.is_empty()).then(|| format!("{name}@{domain}").to_lowercase())
}

#[cfg(test)]
mod tests {
    use super::super::plain;
    use super::find;

    #[test]
    fn an_address_is_the_same_with_other_marks_around_it() {
        let texts = [
            "'Ada@Example.org'",
            "**ada@example.org**",
            "<ada@example.org>",
            "mailto:ada@example.org?subject=x",
            "ada@example.org.",
        ];
        for text in texts {
            let found = find(&plain::signs(text));
            assert_eq!(found, ["ada@example.org"], "{text}");
        }
    }

    #[test]
    fn what_has_no_name_or_no_domain_is_no_address() {
        let texts = [
            "@",
            "ada@",
            "@example.org",
            "...@example.org",
            "ada@home",
            "ada@example..org",
            "ada@example.o",
            "ada@10.0.0.1",
        ];
        for text in texts {
            assert!(find(&plain::signs(text)).is_empty(), "{text}");
        }
    }
}

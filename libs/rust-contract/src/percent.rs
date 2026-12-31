//! Percent-encoding of paths and queries (RFC 3986, 2.1). A malformed text is refused instead of
//! guessed at, because the next reader could guess something else.

use std::fmt::Write as _;

/// Reads the parameters of a query in their order. The result is `None` when the query is malformed.
#[must_use]
pub fn query(text: &str) -> Option<Vec<(String, String)>> {
    let pairs = text.split('&').filter(|pair| !pair.is_empty());
    let decoded = pairs.map(|pair| {
        let (name, value) = pair.split_once('=').unwrap_or((pair, ""));
        let plain = |part: &str| decode(&part.replace('+', " "));
        Some((plain(name)?, plain(value)?))
    });
    decoded.collect()
}

/// Decodes a text. The result is `None` when an escape is incomplete or the text is not UTF-8.
#[must_use]
pub fn decode(text: &str) -> Option<String> {
    let mut decoded = Vec::with_capacity(text.len());
    let mut octets = text.bytes();
    while let Some(octet) = octets.next() {
        if octet == b'%' {
            decoded.push(hex_digit(octets.next()?)? << 4 | hex_digit(octets.next()?)?);
        } else {
            decoded.push(octet);
        }
    }
    String::from_utf8(decoded).ok()
}

/// Encodes everything but the unreserved characters, with capital letters in the escapes.
#[must_use]
pub fn encode(text: &str) -> String {
    let mut encoded = String::with_capacity(text.len());
    for octet in text.bytes() {
        if octet.is_ascii_alphanumeric() || b"-._~".contains(&octet) {
            encoded.push(char::from(octet));
        } else {
            // Writing to a text cannot fail.
            let _ = write!(encoded, "%{octet:02X}");
        }
    }
    encoded
}

fn hex_digit(octet: u8) -> Option<u8> {
    let value = char::from(octet).to_digit(16)?;
    u8::try_from(value).ok()
}

#[cfg(test)]
mod tests {
    use super::{decode, encode, query};

    #[test]
    fn a_text_survives_encoding() {
        let text = "k13.person/p-1 @?&=%é";
        let encoded = encode(text);
        assert_eq!(encoded, "k13.person%2Fp-1%20%40%3F%26%3D%25%C3%A9");
        assert_eq!(decode(&encoded).as_deref(), Some(text));
    }

    #[test]
    fn a_malformed_text_is_refused() {
        for text in ["%", "%2", "%zz", "%FF", "a%+1"] {
            assert_eq!(decode(text), None, "{text}");
        }
    }

    #[test]
    fn a_query_keeps_order_and_repeats() {
        let pair = |name: &str, value: &str| (name.to_owned(), value.to_owned());
        let read = query("a=1&b=x+y&&a=2&c").unwrap();
        let expected = [
            pair("a", "1"),
            pair("b", "x y"),
            pair("a", "2"),
            pair("c", ""),
        ];
        assert_eq!(read, expected);
        assert_eq!(query("a=%"), None);
    }
}

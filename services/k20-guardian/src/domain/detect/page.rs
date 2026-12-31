//! A text with markup as a reader of the page sees it: without tags and comments, and with the
//! characters that stand in it by name or number. It takes what is not proper HTML as a browser
//! does.

/// Tags that begin a new line or a new cell. All others stand in the middle of a line.
#[rustfmt::skip]
const BREAKS: [&str; 45] = [
    "address", "article", "aside", "blockquote", "body", "br", "caption", "center", "dd", "details",
    "dialog", "div", "dl", "dt", "fieldset", "figcaption", "figure", "footer", "form", "h1", "h2",
    "h3", "h4", "h5", "h6", "header", "hr", "html", "legend", "li", "main", "nav", "ol", "option",
    "p", "pre", "section", "summary", "table", "td", "textarea", "th", "title", "tr", "ul",
];

/// Characters by name.
#[rustfmt::skip]
const NAMES: [(&str, char); 72] = [
    ("nbsp", ' '), ("ensp", ' '), ("emsp", ' '), ("thinsp", ' '), ("hairsp", ' '), ("numsp", ' '),
    ("puncsp", ' '), ("MediumSpace", ' '), ("Tab", '\t'), ("NewLine", '\n'), ("shy", '\u{ad}'),
    ("zwj", '\u{200d}'), ("zwnj", '\u{200c}'), ("lrm", '\u{200e}'), ("rlm", '\u{200f}'),
    ("ZeroWidthSpace", '\u{200b}'), ("NoBreak", '\u{2060}'), ("amp", '&'), ("AMP", '&'),
    ("lt", '<'), ("LT", '<'), ("gt", '>'), ("GT", '>'), ("quot", '"'), ("QUOT", '"'),
    ("apos", '\''), ("lsquo", '‘'), ("rsquo", '’'), ("ldquo", '“'), ("rdquo", '”'), ("laquo", '«'),
    ("raquo", '»'), ("period", '.'), ("comma", ','), ("colon", ':'), ("semi", ';'), ("excl", '!'),
    ("quest", '?'), ("commat", '@'), ("lowbar", '_'), ("plus", '+'), ("minus", '-'),
    ("hyphen", '-'), ("dash", '-'), ("ndash", '–'), ("mdash", '—'), ("horbar", '―'), ("sol", '/'),
    ("bsol", '\\'), ("num", '#'), ("percnt", '%'), ("ast", '*'), ("equals", '='), ("vert", '|'),
    ("lpar", '('), ("rpar", ')'), ("lsqb", '['), ("rsqb", ']'), ("lcub", '{'), ("rcub", '}'),
    ("middot", '·'), ("bull", '•'), ("hellip", '…'), ("sup1", '1'), ("sup2", '2'), ("sup3", '3'),
    ("szlig", 'ß'), ("euro", '€'), ("dollar", '$'), ("pound", '£'), ("yen", '¥'), ("cent", '¢'),
];

/// What follows a letter in the name of another shape of it, and the mark on top of it.
#[rustfmt::skip]
const SHAPES: [(&str, &str); 16] = [
    ("opf", ""), ("scr", ""), ("fr", ""), ("uml", "\u{308}"), ("acute", "\u{301}"),
    ("grave", "\u{300}"), ("circ", "\u{302}"), ("tilde", "\u{303}"), ("ring", "\u{30a}"),
    ("cedil", "\u{327}"), ("caron", "\u{30c}"), ("macr", "\u{304}"), ("ogon", "\u{328}"),
    ("breve", "\u{306}"), ("dot", "\u{307}"), ("slash", "\u{338}"),
];

/// Returns what a reader sees. Without markup there is nothing else to see than the text itself.
pub fn seen(text: &str) -> Option<String> {
    let mut seen = String::new();
    let mut rest = text;
    while let Some(place) = rest.find(['<', '&']) {
        let (before, markup) = rest.split_at(place);
        seen.push_str(before);
        rest = if let Some(behind) = behind(markup, &mut seen) {
            behind
        } else {
            seen.push_str(&markup[..1]);
            &markup[1..]
        };
    }
    seen.push_str(rest);
    (seen != text).then_some(seen)
}

/// Reads one piece of markup at the beginning of a text, adds what a reader sees of it, and returns
/// the text behind it.
fn behind<'a>(text: &'a str, seen: &mut String) -> Option<&'a str> {
    if let Some(comment) = text.strip_prefix("<!--") {
        return Some(behind_comment(comment));
    }
    let Some(tag) = text.strip_prefix('<') else {
        return behind_reference(text.strip_prefix('&')?, seen);
    };
    let tag = tag.strip_prefix('/').unwrap_or(tag);
    let first = tag.chars().next()?;
    if !first.is_ascii_alphabetic() && !matches!(first, '!' | '?') {
        return None;
    }
    let (name, inside) = tag.split_at(run(tag, |sign| sign.is_ascii_alphanumeric()));
    if BREAKS.contains(&name.to_ascii_lowercase().as_str()) {
        seen.push('\n');
    }
    Some(behind_tag(inside))
}

/// Returns the text behind a comment. `<!-->` and `<!--->` are complete, and a comment without an
/// end hides everything.
fn behind_comment(comment: &str) -> &str {
    let complete = comment.strip_prefix('>');
    if let Some(rest) = complete.or_else(|| comment.strip_prefix("->")) {
        return rest;
    }
    let ends = ["-->", "--!>"].map(|end| Some((comment.find(end)?, end.len())));
    let first = ends.into_iter().flatten().min();
    first.map_or("", |(place, length)| &comment[place + length..])
}

/// Returns the text behind a tag. The value of an attribute in quotes can contain the sign that
/// ends a tag.
fn behind_tag(inside: &str) -> &str {
    let (mut quote, mut before) = (None, ' ');
    for (place, sign) in inside.char_indices() {
        match quote {
            Some(open) if open == sign => quote = None,
            None if sign == '>' => return &inside[place + 1..],
            None if before == '=' && matches!(sign, '"' | '\'') => quote = Some(sign),
            _ => {}
        }
        if !sign.is_whitespace() {
            before = sign;
        }
    }
    ""
}

/// Reads a character that stands there by name or number. The semicolon at the end can be missing.
fn behind_reference<'a>(name: &'a str, seen: &mut String) -> Option<&'a str> {
    let rest = if let Some(number) = name.strip_prefix('#') {
        let hexadecimal = number.strip_prefix(['x', 'X']);
        let (digits, radix) = hexadecimal.map_or((number, 10), |digits| (digits, 16));
        let (digits, rest) = digits.split_at(run(digits, |sign| sign.is_digit(radix)));
        seen.push(match u32::from_str_radix(digits, radix).ok()? {
            // A browser takes this one from the old character set of Windows.
            0x80 => '€',
            code => char::from_u32(code)?,
        });
        rest
    } else if let Some((letter, mark, rest)) = shape(name) {
        seen.push(letter);
        seen.push_str(mark);
        rest
    } else {
        let known = NAMES.iter().filter(|(known, _)| name.starts_with(known));
        let (known, sign) = known.max_by_key(|(known, _)| known.len())?;
        seen.push(*sign);
        &name[known.len()..]
    };
    Some(rest.strip_prefix(';').unwrap_or(rest))
}

/// Reads the name of another shape of a letter, such as `uuml` or `Dopf`.
fn shape(name: &str) -> Option<(char, &'static str, &str)> {
    let letter = name.chars().next().filter(char::is_ascii_alphabetic)?;
    SHAPES.iter().find_map(|(shape, mark)| {
        let rest = name[1..].strip_prefix(shape)?;
        Some((letter, *mark, rest))
    })
}

/// Returns how long the signs of one kind are at the beginning of a text.
fn run(text: &str, kind: impl Fn(char) -> bool) -> usize {
    text.find(|sign: char| !kind(sign)).unwrap_or(text.len())
}

#[cfg(test)]
mod tests {
    use super::seen;

    #[test]
    fn a_browser_shows_it_like_this() {
        let cases = [
            ("a<b>b</b>c", "abc"),
            ("<td>1</td><TD class=x>2</TD>", "\n1\n\n2\n"),
            ("a<i title='>' lang = \"<\">b</i>", "ab"),
            ("it's <i>it's</i>", "it's it's"),
            ("a<!-- <b> -->b<!--->c<!-->d<!-- x --!>e", "abcde"),
            ("a<?php ?>b<!DOCTYPE html>c", "abc"),
            ("a<!-- b", "a"),
            ("a<b title=\"b", "a"),
            ("a &lt; b &#60 c &#x3C; d", "a < b < c < d"),
            ("f&uuml;nf 5&#128; 6&euro;", "fu\u{308}nf 5€ 6€"),
            ("&Dopf;&Escr;8&nbsp9", "DE8 9"),
        ];
        for (text, shown) in cases {
            assert_eq!(seen(text).as_deref(), Some(shown), "{text}");
        }
    }

    #[test]
    fn a_text_without_markup_is_what_it_is() {
        for text in [
            "",
            "a < b",
            "R&D, 1 <2",
            "a &unknown; b",
            "&#; &#x;",
            "x <3 y",
        ] {
            assert_eq!(seen(text), None, "{text}");
        }
    }
}

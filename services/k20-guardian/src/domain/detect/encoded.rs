//! Texts that are hidden in Base64, also over several lines, without padding or right after a word.

/// An account number has at least 15 signs, which are 20 in Base64.
const LEAST: usize = 20;

/// Returns what stands in a text if parts of it are Base64. Most of it makes no sense.
pub fn texts(signs: &[char]) -> Vec<String> {
    let runs = runs(signs).into_iter().filter(|run| run.len() >= LEAST);
    // Nobody knows with which sign the first group of four begins.
    let starts = runs.flat_map(|run| (0..4).map(move |start| bytes(&run[start..])));
    starts
        .map(|bytes| String::from_utf8_lossy(&bytes).into_owned())
        .collect()
}

/// Returns the values of the signs that follow each other. The end of a line does not end them, nor
/// do the marks with which the lines of a quoted mail begin.
fn runs(signs: &[char]) -> Vec<Vec<u8>> {
    let mut runs = vec![];
    let mut run = vec![];
    for line in signs.split(|sign| *sign == '\n') {
        let from = line.iter().position(|sign| !matches!(sign, ' ' | '>'));
        let to = line.iter().rposition(|sign| *sign != ' ');
        let (Some(from), Some(to)) = (from, to) else {
            continue;
        };
        for sign in &line[from..=to] {
            match value(*sign) {
                Some(value) => run.push(value),
                None => runs.push(std::mem::take(&mut run)),
            }
        }
    }
    runs.push(run);
    runs
}

/// Returns the value of a sign in Base64 and in its form for addresses of pages (RFC 4648).
fn value(sign: char) -> Option<u8> {
    let sign = u8::try_from(sign).ok()?;
    match sign {
        b'A'..=b'Z' => Some(sign - b'A'),
        b'a'..=b'z' => Some(sign - b'a' + 26),
        b'0'..=b'9' => Some(sign - b'0' + 52),
        b'+' | b'-' => Some(62),
        b'/' | b'_' => Some(63),
        _ => None,
    }
}

/// Puts four values of six bits together to three bytes; what is left over at the end counts too.
fn bytes(values: &[u8]) -> Vec<u8> {
    let mut bytes = Vec::with_capacity(values.len());
    for group in values.chunks(4) {
        let mut four = [0; 4];
        four[..group.len()].copy_from_slice(group);
        let four = four.map(u32::from).into_iter();
        let joined = four.fold(0_u32, |all, six| (all << 6) | six);
        bytes.extend_from_slice(&joined.to_be_bytes()[1..group.len()]);
    }
    bytes
}

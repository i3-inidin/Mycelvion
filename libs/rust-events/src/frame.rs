//! What the server of the event transport sends: the part of the NATS client protocol that reaches
//! a client which asks one question at a time.

use mycelvion_contract::Cause;
use tokio::io::{AsyncBufRead, AsyncBufReadExt, AsyncReadExt};

/// The longest line. Only the one with which the server describes itself gets long.
const MAX_LINE: u64 = 64 << 10;

/// The largest message that a server passes on.
const MAX_MESSAGE: usize = 1 << 20;

/// The beginning of the headers of a message. After it the server can say something itself.
const HEADERS: &str = "NATS/1.0";

/// One thing that the server sends.
#[derive(Debug, PartialEq, Eq)]
pub(crate) enum Frame {
    /// Something about the server that a client may pass over.
    About,
    /// The server wants a sign of life.
    Ping,
    /// The sign of life that the client has asked for.
    Pong,
    /// The server refuses something, and why.
    Refusal(String),
    /// A message for the client.
    Message(Message),
}

/// A message for the client.
#[derive(Debug, PartialEq, Eq)]
pub(crate) struct Message {
    /// The subject that it was sent to.
    pub(crate) subject: String,
    /// What the server says instead of an answer, e.g. `503` when nobody takes the question.
    status: Option<String>,
    content: Vec<u8>,
}

impl Frame {
    /// Reads the next one.
    pub(crate) async fn read(from: &mut (impl AsyncBufRead + Unpin)) -> Result<Self, Cause> {
        let line = read_line(from).await?;
        let (word, rest) = line.split_once(' ').unwrap_or((&line, ""));
        match word {
            "INFO" | "+OK" => Ok(Self::About),
            "PING" => Ok(Self::Ping),
            "PONG" => Ok(Self::Pong),
            "-ERR" => Ok(Self::Refusal(rest.trim_matches('\'').to_owned())),
            "MSG" => Message::read(rest, false, from).await.map(Self::Message),
            "HMSG" => Message::read(rest, true, from).await.map(Self::Message),
            _ => Err("the server says something that is not in the protocol".into()),
        }
    }
}

impl Message {
    /// Reads the rest of a message. Its line names the subject, the subscription, perhaps a subject
    /// for an answer, the length of the headers when there are any, and the length of everything.
    async fn read(
        line: &str,
        has_headers: bool,
        from: &mut (impl AsyncBufRead + Unpin),
    ) -> Result<Self, Cause> {
        let malformed = || Cause::from("the server sends a message of the wrong form");
        let parts: Vec<&str> = line.split(' ').collect();
        let (subject, headers, all) = match (has_headers, &parts[..]) {
            (false, [subject, _, all] | [subject, _, _, all]) => (subject, "0", all),
            (true, [subject, _, headers, all] | [subject, _, _, headers, all]) => {
                (subject, *headers, all)
            }
            _ => return Err(malformed()),
        };
        let (headers, all): (usize, usize) = (headers.parse()?, all.parse()?);
        if headers > all || all > MAX_MESSAGE {
            return Err(malformed());
        }
        let mut before = vec![0; headers];
        from.read_exact(&mut before).await?;
        let mut content = vec![0; all - headers];
        from.read_exact(&mut content).await?;
        if !read_line(from).await?.is_empty() {
            return Err(malformed());
        }
        let before = String::from_utf8(before)?;
        let first = before.lines().next().unwrap_or_default();
        let status = first.strip_prefix(HEADERS).unwrap_or_default().trim();
        Ok(Self {
            subject: (*subject).to_owned(),
            status: (!status.is_empty()).then(|| status.to_owned()),
            content,
        })
    }

    /// Returns the content, or that the server could give the question to nobody.
    pub(crate) fn into_answer(self) -> Result<Vec<u8>, Cause> {
        match self.status {
            None => Ok(self.content),
            Some(status) => Err(format!("nobody answers there: {status}").into()),
        }
    }
}

/// Reads a line and returns it without its end.
async fn read_line(from: &mut (impl AsyncBufRead + Unpin)) -> Result<String, Cause> {
    let mut line = Vec::new();
    from.take(MAX_LINE).read_until(b'\n', &mut line).await?;
    if line.is_empty() {
        return Err("the server has ended the connection".into());
    }
    let line = line.strip_suffix(b"\r\n");
    let line = line.ok_or("the server sends a line without an end")?;
    Ok(String::from_utf8(line.to_vec())?)
}

#[cfg(test)]
mod tests {
    use super::{Frame, Message};

    fn message(status: Option<&str>, content: &str) -> Frame {
        Frame::Message(Message {
            subject: "inbox.1".to_owned(),
            status: status.map(str::to_owned),
            content: content.into(),
        })
    }

    #[tokio::test]
    async fn frames_come_one_after_the_other() {
        let mut sent: &[u8] = b"INFO {\"server_id\":\"x\"}\r\nPING\r\nPONG\r\n\
            -ERR 'Authorization Violation'\r\n\
            MSG inbox.1 1 6\r\nab\r\ncd\r\nMSG inbox.1 1 reply 0\r\n\r\n\
            HMSG inbox.1 1 16 16\r\nNATS/1.0 503\r\n\r\n\r\n\
            HMSG inbox.1 1 reply 18 20\r\nNATS/1.0\r\na: b\r\n\r\nok\r\n";
        for expected in [
            Frame::About,
            Frame::Ping,
            Frame::Pong,
            Frame::Refusal("Authorization Violation".to_owned()),
            message(None, "ab\r\ncd"),
            message(None, ""),
            message(Some("503"), ""),
            message(None, "ok"),
        ] {
            assert_eq!(Frame::read(&mut sent).await.unwrap(), expected);
        }
        let end = Frame::read(&mut sent).await.unwrap_err();
        assert_eq!(end.to_string(), "the server has ended the connection");
    }

    #[tokio::test]
    async fn what_does_not_fit_is_an_error() {
        let endless = "I".repeat(1 << 17);
        for sent in [
            "GET / HTTP/1.1\r\n",
            "PING\n",
            "PING",
            endless.as_str(),
            "MSG inbox.1 1\r\n",
            "MSG inbox.1 1 many\r\n",
            "MSG inbox.1 1 2\r\nabc\r\n",
            "MSG inbox.1 1 20000000\r\nabc\r\n",
            "HMSG inbox.1 1 5 2\r\nab\r\n",
            "MSG inbox.1 1 9\r\nabc\r\n",
        ] {
            let read = Frame::read(&mut sent.as_bytes()).await;
            assert!(read.is_err(), "{sent:.40}: {read:?}");
        }
    }
}

//! A connection to the server of the event transport, on which a component asks one question at a
//! time.

use std::time::Duration;

use mycelvion_contract::Cause;
use mycelvion_identity::Identity;
use mycelvion_wire::Id;
use serde_json::json;
use tokio::io::{AsyncRead, AsyncWrite, AsyncWriteExt, BufReader};
use tokio::net::TcpStream;
use tokio::time::timeout;

use crate::frame::Frame;

/// The time for a connection with its handshake and the sign-in, and for the answer to a question.
const PATIENCE: Duration = Duration::from_secs(5);

/// What a channel reads from and writes to.
pub(crate) trait Duplex: AsyncRead + AsyncWrite + Send + Unpin {}

impl<S: AsyncRead + AsyncWrite + Send + Unpin> Duplex for S {}

/// An open connection.
pub(crate) struct Channel {
    stream: BufReader<Box<dyn Duplex>>,
    /// Where the answers come. The server lets nobody else read there.
    inbox: String,
    questions: u64,
}

impl Channel {
    /// Connects a component with the server, whose certificate must have the given name.
    pub(crate) async fn open(
        identity: &Identity,
        server: &str,
        address: &str,
    ) -> Result<Self, Cause> {
        let connect = async {
            let stream = TcpStream::connect(address).await?;
            stream.set_nodelay(true)?;
            let host = address.rsplit_once(':').map_or(address, |(host, _)| host);
            let stream = identity.connector(server)?.secure(host, stream).await?;
            Self::sign_in(Box::new(stream), identity.name().component()).await
        };
        let opened = timeout(PATIENCE, connect).await;
        opened.map_err(|_| "the event transport cannot be reached in time")?
    }

    /// Signs in. The server knows the component by the certificate of the connection.
    async fn sign_in(stream: Box<dyn Duplex>, component: &str) -> Result<Self, Cause> {
        let inbox = format!("_INBOX_{component}.{}", Id::generate());
        let about = json!({
            "name": component,
            "lang": "rust",
            "version": env!("CARGO_PKG_VERSION"),
            "protocol": 1,
            "tls_required": true,
            "verbose": false,
            "pedantic": false,
            "echo": false,
            "headers": true,
            "no_responders": true,
        });
        let text = format!("CONNECT {about}\r\nSUB {inbox}.* 1\r\nPING\r\n");
        let mut channel = Self {
            stream: BufReader::new(stream),
            inbox,
            questions: 0,
        };
        // The server speaks first.
        channel.next().await?;
        channel.send(text.as_bytes()).await?;
        while channel.next().await? != Frame::Pong {}
        Ok(channel)
    }

    /// Sends a question to a subject and returns the answer.
    pub(crate) async fn ask(
        &mut self,
        subject: &str,
        headers: &[(&str, &str)],
        content: &[u8],
    ) -> Result<Vec<u8>, Cause> {
        self.questions += 1;
        let inbox = format!("{}.{}", self.inbox, self.questions);
        let mut before = "NATS/1.0\r\n".to_owned();
        for (name, value) in headers {
            before.extend([*name, ": ", *value, "\r\n"]);
        }
        before.push_str("\r\n");
        let all = before.len() + content.len();
        let line = format!("HPUB {subject} {inbox} {} {all}\r\n", before.len());
        let text = [line.as_bytes(), before.as_bytes(), content, b"\r\n"].concat();
        let answered = timeout(PATIENCE, self.exchange(&text, &inbox)).await;
        answered.map_err(|_| "the event transport does not answer in time")?
    }

    /// Sends a text and waits for the message that answers it.
    async fn exchange(&mut self, text: &[u8], inbox: &str) -> Result<Vec<u8>, Cause> {
        self.send(text).await?;
        loop {
            match self.next().await? {
                Frame::Message(message) if message.subject == inbox => {
                    return message.into_answer();
                }
                _ => {}
            }
        }
    }

    /// Waits for what the server sends next. It gets its signs of life here, and what it refuses
    /// is an error, because a question that it does not take has no answer.
    async fn next(&mut self) -> Result<Frame, Cause> {
        loop {
            match Frame::read(&mut self.stream).await? {
                Frame::Ping => self.send(b"PONG\r\n").await?,
                Frame::Refusal(reason) => {
                    return Err(format!("the event transport refuses: {reason}").into());
                }
                frame => return Ok(frame),
            }
        }
    }

    async fn send(&mut self, text: &[u8]) -> Result<(), Cause> {
        self.stream.write_all(text).await?;
        self.stream.flush().await?;
        Ok(())
    }
}

#[cfg(test)]
mod tests {
    use mycelvion_contract::Cause;
    use tokio::io::{AsyncReadExt, AsyncWriteExt, DuplexStream, duplex};
    use tokio::join;

    use super::Channel;

    /// Signs in at a server that plays its part word for word, and asks one question. Returns the
    /// answer, and everything that the server got.
    async fn ask(greeting: &str, reply: &str) -> (Result<Vec<u8>, Cause>, String) {
        let (ours, theirs) = duplex(1 << 16);
        let asked = async {
            let mut channel = Channel::sign_in(Box::new(ours), "k18").await?;
            channel.ask("subject", &[("a", "b")], b"content").await
        };
        join!(asked, play(theirs, greeting, reply))
    }

    /// Sends the greeting, waits for the question and sends the reply, in which `INBOX` stands for
    /// the subject of the answer.
    async fn play(mut stream: DuplexStream, greeting: &str, reply: &str) -> String {
        stream.write_all(greeting.as_bytes()).await.unwrap();
        let (mut got, mut part) = (String::new(), [0; 1024]);
        loop {
            let length = stream.read(&mut part).await.unwrap();
            got.push_str(str::from_utf8(&part[..length]).unwrap());
            if length == 0 || got.ends_with("content\r\n") {
                break;
            }
        }
        if let Some(line) = got.lines().find(|line| line.starts_with("HPUB")) {
            let inbox = line.split(' ').nth(2).unwrap();
            let reply = reply.replace("INBOX", inbox);
            stream.write_all(reply.as_bytes()).await.unwrap();
        }
        // What comes until the other end is closed belongs to the test, too.
        stream.shutdown().await.unwrap();
        stream.read_to_string(&mut got).await.unwrap();
        got
    }

    #[tokio::test]
    async fn an_answer_is_found_among_other_things() {
        let reply = "INFO {}\r\nPING\r\nMSG other 1 2\r\nno\r\nMSG INBOX 1 3\r\nyes\r\n";
        let (answer, got) = ask("INFO {}\r\nPING\r\nPONG\r\n", reply).await;
        assert_eq!(answer.unwrap(), b"yes");
        let lines: Vec<&str> = got.lines().collect();
        assert!(lines[0].starts_with("CONNECT {"), "{got}");
        assert!(lines[1].starts_with("SUB _INBOX_k18."), "{got}");
        assert_eq!(lines[2..4], ["PING", "PONG"]);
        assert!(lines[4].starts_with("HPUB subject _INBOX_k18."), "{got}");
        assert!(lines[4].ends_with(".1 18 25"), "{got}");
        assert_eq!(lines[5..], ["NATS/1.0", "a: b", "", "content", "PONG"]);
    }

    #[tokio::test]
    async fn everything_else_is_an_error() {
        const WELCOME: &str = "INFO {}\r\nPONG\r\n";
        for (greeting, reply, reason) in [
            (
                "INFO {}\r\n-ERR 'Authorization Violation'\r\n",
                "",
                "refuses: Authorization",
            ),
            ("HTTP/1.1 400 Bad Request\r\n", "", "not in the protocol"),
            (
                WELCOME,
                "-ERR 'Permissions Violation'\r\n",
                "refuses: Permissions",
            ),
            (
                WELCOME,
                "HMSG INBOX 1 16 16\r\nNATS/1.0 503\r\n\r\n\r\n",
                "nobody answers",
            ),
            (WELCOME, "MSG INBOX 1 1000\r\nyes", "eof"),
            (WELCOME, "", "ended the connection"),
        ] {
            let (answer, _) = ask(greeting, reply).await;
            let error = answer.unwrap_err().to_string();
            assert!(error.contains(reason), "{error} is not {reason}");
        }
    }
}

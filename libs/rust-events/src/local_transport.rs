//! A real event transport in a container for tests, set up for one component as an installation
//! does it: the server knows everybody by their certificates, and the component may publish its own
//! events and nothing else. The module exists only behind the feature `local-transport`.

use std::collections::BTreeSet;
use std::sync::Arc;
use std::time::Duration;

use base64::prelude::{BASE64_STANDARD, Engine as _};
use mycelvion_contract::{Cause, Contract, EventType};
use mycelvion_identity::Identity;
use mycelvion_identity::local_ca::LocalAuthority;
use mycelvion_service::local_container::{Container, Plan};
use serde_json::{Value, json};
use tokio::time::{Instant, sleep};

use crate::channel::Channel;
use crate::publisher::SERVER;

/// The version that the installation uses, with a shell.
const IMAGE: &str = "nats:2.15.4-alpine@\
    sha256:fa092d225d8f01cf6a2e8dd0cb51f2dc9457a4cabc47996c18eb1c0bd79aa523";

/// Starts the server with the files that it needs.
const SCRIPT: &str = r#"
mkdir /transport
printf %s "$SERVER" > /transport/server.crt
printf %s "$SERVER_KEY" > /transport/server.key
printf %s "$ANCHOR" > /transport/anchor.crt
printf %s "$SETTINGS" > /transport/settings.json
nats-server --config /transport/settings.json &
"#;

/// The workload that creates streams.
const ADMINISTRATOR: &str = "k18-setup";

/// The largest event.
const MAX_EVENT: usize = 256 << 10;

/// The time in which a repeated event is recognised: an hour in nanoseconds.
const REPEATS: u64 = 3_600_000_000_000;

/// The time in which a server whose container runs takes its first connection.
const START: Duration = Duration::from_mins(1);

/// The time between two attempts to get the first connection.
const PAUSE: Duration = Duration::from_millis(250);

/// A running server. It ends with this value.
pub struct LocalTransport {
    container: Container,
    administrator: Identity,
    /// The name of the stream, which is the number of the component.
    stream: String,
}

impl LocalTransport {
    /// Starts a server that lets one workload of the authority publish the events of a contract.
    /// Nobody stores the events before [`Self::prepare`].
    ///
    /// # Errors
    ///
    /// Returns why there is no server.
    pub async fn start(
        authority: &Arc<LocalAuthority>,
        workload: &str,
        contract: &[u8],
    ) -> Result<Self, Cause> {
        let contract = Contract::load(contract)?;
        let own = contract.event_types().iter().map(EventType::subject);
        let administrator = authority.identity(ADMINISTRATOR).await?;
        let installation = administrator.name().installation();
        let settings = settings(&[
            user(installation, ADMINISTRATOR, &BTreeSet::from(["$JS.API.>"])),
            user(installation, workload, &own.collect()),
        ]);
        let files = authority.files(SERVER)?;
        let container = Container::start(&Plan {
            image: IMAGE,
            port: 4222,
            values: &[
                ("SERVER", &files.certificate),
                ("SERVER_KEY", &files.key),
                ("ANCHOR", &files.anchor),
                ("SETTINGS", &settings.to_string()),
            ],
            script: SCRIPT,
        })?;
        let transport = Self {
            container,
            administrator,
            stream: contract.component().to_owned(),
        };
        let end = Instant::now() + START;
        while let Err(cause) = transport.connect().await {
            if Instant::now() >= end {
                return Err(cause);
            }
            sleep(PAUSE).await;
        }
        Ok(transport)
    }

    /// Returns where the server is, as host:port.
    #[must_use]
    pub fn address(&self) -> &str {
        &self.container.address
    }

    /// Creates the stream that stores the events of the component.
    ///
    /// # Errors
    ///
    /// Returns why the server does not create it.
    pub async fn prepare(&self) -> Result<(), Cause> {
        let stream = json!({
            "name": self.stream,
            "subjects": [format!("mycelvion.{}.>", self.stream)],
            "storage": "file",
            "max_msg_size": MAX_EVENT,
            "duplicate_window": REPEATS,
        });
        let mut channel = self.connect().await?;
        self.ask(&mut channel, "STREAM.CREATE", &stream).await?;
        Ok(())
    }

    /// Returns every stored event with its subject, in their order.
    ///
    /// # Errors
    ///
    /// Returns why the server does not say it.
    pub async fn events(&self) -> Result<Vec<(String, Value)>, Cause> {
        let mut channel = self.connect().await?;
        let about = self.ask(&mut channel, "STREAM.INFO", &json!({})).await?;
        let number = about["state"]["messages"].as_u64();
        let mut events = Vec::new();
        for sequence in 1..=number.ok_or("the stream has no number of events")? {
            let wanted = json!({"seq": sequence});
            let found = self.ask(&mut channel, "STREAM.MSG.GET", &wanted).await?;
            let text = |name: &str| found["message"][name].as_str().ok_or("not an event");
            let event = BASE64_STANDARD.decode(text("data")?)?;
            events.push((text("subject")?.to_owned(), serde_json::from_slice(&event)?));
        }
        Ok(events)
    }

    /// Connects the administrator.
    async fn connect(&self) -> Result<Channel, Cause> {
        Channel::open(&self.administrator, SERVER, self.address()).await
    }

    /// Lets the administrator do something with the stream.
    async fn ask(
        &self,
        channel: &mut Channel,
        operation: &str,
        question: &Value,
    ) -> Result<Value, Cause> {
        let subject = format!("$JS.API.{operation}.{}", self.stream);
        let question = question.to_string();
        let answer = channel.ask(&subject, &[], question.as_bytes()).await?;
        let answer: Value = serde_json::from_slice(&answer)?;
        match answer.get("error") {
            Some(error) => Err(format!("{operation}: {error}").into()),
            None => Ok(answer),
        }
    }
}

/// Returns the settings of the server.
fn settings(users: &[Value]) -> Value {
    json!({
        "listen": "0.0.0.0:4222",
        "jetstream": {"store_dir": "/transport/events"},
        "tls": {
            "cert_file": "/transport/server.crt",
            "key_file": "/transport/server.key",
            "ca_file": "/transport/anchor.crt",
            "verify_and_map": true,
            "handshake_first": true,
            "min_version": "1.3",
            "curve_preferences": ["X25519MLKEM768"],
            "timeout": 5,
        },
        "authorization": {"users": users},
    })
}

/// Returns the rights of a workload: it publishes under the subjects and gets answers.
fn user(installation: &str, workload: &str, subjects: &BTreeSet<&str>) -> Value {
    json!({
        "user": format!("spiffe://{installation}/{workload}"),
        "permissions": {
            "publish": only(subjects),
            "subscribe": {"allow": [format!("_INBOX_{workload}.>")]},
        },
    })
}

/// Returns the rights to these subjects and to nothing else. The server takes an empty list for no
/// limit, so without a subject every subject is refused.
fn only(subjects: &BTreeSet<&str>) -> Value {
    if subjects.is_empty() {
        json!({"deny": [">"]})
    } else {
        json!({"allow": subjects})
    }
}

#[cfg(test)]
mod tests {
    use std::collections::BTreeSet;

    use serde_json::json;

    use super::only;

    #[test]
    fn a_workload_without_events_may_publish_nothing() {
        let own = "mycelvion.k18.keys";
        assert_eq!(only(&BTreeSet::new()), json!({"deny": [">"]}));
        assert_eq!(only(&BTreeSet::from([own])), json!({"allow": [own]}));
    }
}

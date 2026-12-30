//! Plays K14: the halt state is what the test says.

use std::sync::{Arc, Mutex, MutexGuard, PoisonError};

use http::header::CONTENT_TYPE;
use http::{HeaderValue, Response};
use mycelvion_contract::{Cause, Problem};
use mycelvion_service::local_installation::{Installation, Script, catalogue};
use mycelvion_wire::{Id, Timestamp};
use serde_json::{Value, json};
use tokio::sync::mpsc::{UnboundedSender, unbounded_channel};

use crate::halt::{Effect, Halt, Phase, Scope};

/// A halt state without a cluster behind it.
pub struct Halts {
    address: String,
    told: Arc<Mutex<Told>>,
}

/// What K14 tells at the moment.
struct Told {
    version: i64,
    halts: Vec<Halt>,
    followers: Vec<UnboundedSender<String>>,
    is_silent: bool,
}

impl Halts {
    /// Starts without any halt.
    ///
    /// # Errors
    ///
    /// Returns why it cannot start.
    pub async fn start(installation: &Installation) -> Result<Self, Cause> {
        let told = Arc::new(Mutex::new(Told {
            version: 1,
            halts: Vec::new(),
            followers: Vec::new(),
            is_silent: false,
        }));
        let refused = catalogue("k14")?;
        let current = Arc::clone(&told);
        let answer = move |request: &http::Request<_>| {
            let mut told = lock(&current);
            if told.is_silent {
                return failed(&refused.problem("halted.provider"));
            }
            if request.uri().path().ends_with("/stream") {
                played("text/event-stream", told.follow())
            } else {
                played("application/json", Script::of(&told.state()))
            }
        };
        let address = installation.play("k14", answer).await?;
        Ok(Self { address, told })
    }

    /// Returns where K14 listens.
    #[must_use]
    pub fn address(&self) -> &str {
        &self.address
    }

    /// Replaces all halts and tells everybody who follows. Each scope and target becomes a new
    /// halt that stops everything it covers.
    pub fn set(&self, halts: &[(Scope, &str)]) {
        let halt = |(scope, target): &(Scope, &str)| Halt {
            id: Id::generate(),
            scope: *scope,
            target: (!target.is_empty()).then(|| (*target).to_owned()),
            effect: Effect::Stop,
            state: Phase::Active,
        };
        let mut told = lock(&self.told);
        told.version += 1;
        told.halts = halts.iter().map(halt).collect();
        let event = told.event();
        // Who has left hears nothing more.
        told.followers
            .retain(|follower| follower.send(event.clone()).is_ok());
    }

    /// Ends all streams and refuses every further question, as when K14 has lost its majority.
    pub fn silence(&self) {
        let mut told = lock(&self.told);
        told.is_silent = true;
        told.followers.clear();
    }
}

fn lock(told: &Mutex<Told>) -> MutexGuard<'_, Told> {
    told.lock().unwrap_or_else(PoisonError::into_inner)
}

impl Told {
    /// Returns the state in the form of the contract.
    fn state(&self) -> String {
        let now = Timestamp::now();
        let halts = self.halts.iter().map(|halt| {
            let mut text = json!(halt);
            text["reason"] = json!({"code": "test"});
            text["created"] = json!(now);
            text
        });
        let halts: Vec<Value> = halts.collect();
        json!({"version": self.version, "issued": now, "halts": halts}).to_string()
    }

    fn event(&self) -> String {
        format!("event: state\ndata: {}\n\n", self.state())
    }

    /// Opens a stream that begins with the current state.
    fn follow(&mut self) -> Script {
        let (sender, texts) = unbounded_channel();
        // The receiver is still there, so the text arrives.
        let _ = sender.send(self.event());
        self.followers.push(sender);
        Script::of_all(texts)
    }
}

/// Returns an answer of a media type.
fn played(media_type: &'static str, script: Script) -> Response<Script> {
    let mut response = Response::new(script);
    let media_type = HeaderValue::from_static(media_type);
    response.headers_mut().insert(CONTENT_TYPE, media_type);
    response
}

/// Returns a problem as an answer.
fn failed(problem: &Problem) -> Response<Script> {
    problem
        .answer()
        .map(|body| Script::of(&String::from_utf8_lossy(&body)))
}

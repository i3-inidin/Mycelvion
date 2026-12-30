//! Plays K13: an evidence chain in memory that takes only what the real one would take.

use std::future::ready;
use std::sync::{Arc, Mutex, MutexGuard, PoisonError};

use http::StatusCode;
use mycelvion_contract::{Catalogue, Cause, Contract};
use mycelvion_service::local_installation::{Installation, catalogue};
use mycelvion_service::{Answer, Outcome, Provided, Request, Server};
use mycelvion_wire::{Hash, Timestamp};
use serde::Deserialize;
use serde_json::{Value, json};

use super::parts;
use crate::evidence::{CONTRACT, TYPES};

/// An entry as a test finds it in the chain.
#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
pub struct Written {
    /// The component that wrote the entry, by its certificate.
    #[serde(skip)]
    pub source: String,
    /// The purpose of the call.
    #[serde(skip)]
    pub purpose: String,
    /// The run of the call.
    #[serde(skip)]
    pub run: String,
    /// The name of the type.
    #[serde(rename = "type")]
    pub kind: String,
    /// The version of the type.
    pub version: u32,
    /// The fields.
    pub fields: Value,
}

/// An evidence chain in memory.
pub struct Chain {
    address: String,
    kept: Arc<Kept>,
}

/// What the chain has.
struct Kept {
    catalogue: Arc<Catalogue>,
    types: Contract,
    book: Mutex<Book>,
}

#[derive(Default)]
struct Book {
    /// The entries with the names their writers gave them.
    entries: Vec<(String, Written)>,
    failure: Option<&'static str>,
}

impl Chain {
    /// Starts the chain without entries.
    ///
    /// # Errors
    ///
    /// Returns why it cannot start.
    pub async fn start(installation: &Installation) -> Result<Self, Cause> {
        let kept = Arc::new(Kept {
            catalogue: catalogue("k13")?,
            types: Contract::load(TYPES)?,
            book: Mutex::default(),
        });
        let write = |kept: Arc<Kept>, request: Request| ready(kept.take(&request));
        let provided = Provided::new(CONTRACT)?.handle("writeEntry", &kept, write);
        let server = Server::new(parts("k13", provided)?)?;
        let address = installation.serve("k13", server).await?;
        Ok(Self { address, kept })
    }

    /// Returns where the chain listens.
    #[must_use]
    pub fn address(&self) -> &str {
        &self.address
    }

    /// Lets every write fail with a reason such as `halted.provider`, until `None` ends that.
    pub fn fail(&self, reason: Option<&'static str>) {
        self.kept.book().failure = reason;
    }

    /// Returns the entries of a type in their order.
    #[must_use]
    pub fn entries(&self, kind: &str) -> Vec<Written> {
        let book = self.kept.book();
        let entries = book.entries.iter().map(|(_, entry)| entry);
        entries
            .filter(|entry| entry.kind == kind)
            .cloned()
            .collect()
    }
}

impl Kept {
    fn book(&self) -> MutexGuard<'_, Book> {
        self.book.lock().unwrap_or_else(PoisonError::into_inner)
    }

    /// Checks an entry as K13 does and appends it, unless its writer has named one like it before.
    fn take(&self, request: &Request) -> Outcome {
        let problem = |code| self.catalogue.problem(code);
        if let Some(reason) = self.book().failure {
            return Err(problem(reason));
        }
        let source = request.call.caller.clone().unwrap_or_default();
        let read = request.read::<Written>();
        let entry = Written {
            purpose: request.call.purpose.clone(),
            run: request.call.run.to_string(),
            source,
            ..read.map_err(|error| problem("invalid.request").because(error))?
        };
        if !self.fits(&entry) {
            return Err(problem("invalid.request"));
        }
        let key = request.headers.get("idempotency-key");
        let key = key.and_then(|key| key.to_str().ok()).unwrap_or_default();
        let name = format!("{}/{key}", entry.source);
        let mut book = self.book();
        let place = book.entries.iter().position(|(other, _)| *other == name);
        if place.is_some_and(|place| book.entries[place].1 != entry) {
            return Err(problem("conflict.idempotency"));
        }
        let place = place.unwrap_or_else(|| {
            book.entries.push((name, entry));
            book.entries.len() - 1
        });
        // The real hash is that of the stored entry; here it only differs for every place.
        let leaf = Hash::sha256(place.to_string().as_bytes());
        let accepted = json!({"sequence": place, "leaf": leaf, "time": Timestamp::now()});
        Ok(Answer::json(StatusCode::CREATED, &accepted))
    }

    /// Reports whether the catalogue has the type, its writer and its fields.
    fn fits(&self, entry: &Written) -> bool {
        let fields = entry.fields.to_string();
        self.types.evidence_type(&entry.kind).is_some_and(|kind| {
            kind.version() == entry.version
                && kind.allows_writer(&entry.source)
                && kind.check_fields(fields.as_bytes()).is_ok()
        })
    }
}

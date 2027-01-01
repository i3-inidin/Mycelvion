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

/// The entries in one answer. They are few, so that tests see several pages.
const PAGE: usize = 2;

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

struct Book {
    /// The entries of every epoch; the last one takes new ones.
    epochs: Vec<Vec<Line>>,
    failure: Option<&'static str>,
}

/// An entry with what K13 adds to it.
struct Line {
    /// The name that its writer gave it.
    name: String,
    time: Timestamp,
    leaf: Hash,
    entry: Written,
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
            book: Mutex::new(Book {
                epochs: vec![Vec::new()],
                failure: None,
            }),
        });
        let write = |kept: Arc<Kept>, request: Request| ready(kept.take(&request));
        let search = |kept: Arc<Kept>, request: Request| ready(kept.find(&request));
        let provided = Provided::new(CONTRACT)?
            .handle("writeEntry", &kept, write)
            .handle("searchEntries", &kept, search);
        let server = Server::new(parts("k13", provided)?)?;
        let address = installation.serve("k13", server).await?;
        Ok(Self { address, kept })
    }

    /// Returns where the chain listens.
    #[must_use]
    pub fn address(&self) -> &str {
        &self.address
    }

    /// Begins an epoch, as K13 does after it has lost entries.
    pub fn begin_epoch(&self) {
        self.kept.book().epochs.push(Vec::new());
    }

    /// Lets everything fail with a reason such as `halted.provider`, until `None` ends that.
    pub fn fail(&self, reason: Option<&'static str>) {
        self.kept.book().failure = reason;
    }

    /// Keeps an entry that the real K13 would refuse, such as one of a unit that does not write its
    /// type. It is for tests of what a reader does with it.
    pub fn forge(&self, entry: Written) {
        self.kept.book().append(String::new(), entry);
    }

    /// Returns the entries of a type in their order, over all epochs.
    #[must_use]
    pub fn entries(&self, kind: &str) -> Vec<Written> {
        let book = self.kept.book();
        let entries = book.epochs.iter().flatten().map(|line| &line.entry);
        entries
            .filter(|entry| entry.kind == kind)
            .cloned()
            .collect()
    }
}

impl Book {
    /// Appends an entry to the current epoch and returns its place there.
    fn append(&mut self, name: String, entry: Written) -> usize {
        let epoch = self.epochs.len();
        let lines = &mut self.epochs[epoch - 1];
        let place = lines.len();
        lines.push(Line {
            name,
            time: Timestamp::now(),
            // The real hash is that of the stored entry; here it only differs for every place.
            leaf: Hash::sha256(format!("{epoch}/{place}").as_bytes()),
            entry,
        });
        place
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
        let epoch = book.epochs.len();
        let lines = &book.epochs[epoch - 1];
        let place = lines.iter().position(|line| line.name == name);
        if place.is_some_and(|place| lines[place].entry != entry) {
            return Err(problem("conflict.idempotency"));
        }
        let place = place.unwrap_or_else(|| book.append(name, entry));
        let Line { leaf, time, .. } = &book.epochs[epoch - 1][place];
        let accepted = json!({"sequence": place, "leaf": leaf, "time": time});
        Ok(Answer::json(StatusCode::CREATED, &accepted))
    }

    /// Finds the entries of a type that the units of the caller's component have written since a
    /// time, in one epoch.
    fn find(&self, request: &Request) -> Outcome {
        let problem = |code| self.catalogue.problem(code);
        let book = self.book();
        if let Some(reason) = book.failure {
            return Err(problem(reason));
        }
        let (Some(kind), Some(from)) = (request.query("type"), request.query("from")) else {
            return Err(problem("forbidden.denied"));
        };
        let number = |name| request.query(name).and_then(|text| text.parse().ok());
        let from = Timestamp::parse(from);
        let from = from.map_err(|error| problem("invalid.request").because(error))?;
        let epoch: usize = number("epoch").unwrap_or(book.epochs.len());
        let lines = book.epochs.get(epoch.wrapping_sub(1));
        let lines = lines.ok_or_else(|| problem("invalid.not_found"))?;
        let caller = request.call.caller.as_deref().unwrap_or_default();
        let is_wanted = |line: &Line| {
            let is_own = number_of(&line.entry.source) == number_of(caller);
            line.entry.kind == kind && line.time >= from && is_own
        };
        let behind = number("after").map_or(0, |after: usize| after + 1);
        let hits = lines.iter().enumerate().skip(behind);
        let mut hits = hits.filter(|(_, line)| is_wanted(line));
        let most = number("limit").map_or(PAGE, |limit: usize| limit.min(PAGE));
        let page: Vec<_> = hits.by_ref().take(most).collect();
        let entries = page.iter().map(|(place, line)| line.stored(*place));
        let entries: Vec<Value> = entries.collect();
        let mut answer = json!({"epoch": epoch, "entries": entries});
        if let (Some((last, _)), true) = (page.last(), hits.next().is_some()) {
            answer["next_after"] = json!(last);
        }
        Ok(Answer::json(StatusCode::OK, &answer))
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

impl Line {
    /// Returns the entry as K13 shows it.
    fn stored(&self, place: usize) -> Value {
        let entry = &self.entry;
        json!({
            "sequence": place,
            "leaf": self.leaf,
            "type": entry.kind,
            "version": entry.version,
            "time": self.time,
            "source": format!("spiffe://test/{}", entry.source),
            "purpose": entry.purpose,
            "run": entry.run,
            "fields": entry.fields,
            // Only the real chain has one.
            "previous": Hash::sha256(b""),
        })
    }
}

/// Returns the number of the component to which a unit belongs, e.g. `k09` for `k09-ingest`.
fn number_of(unit: &str) -> &str {
    unit.split('-').next().unwrap_or(unit)
}

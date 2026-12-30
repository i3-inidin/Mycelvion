//! The error catalogue of a component (ADR-0042, 2; `contracts/error-catalogue.schema.yaml`).

use std::collections::BTreeMap;
use std::time::Duration;

use http::StatusCode;
use serde::Deserialize;

use crate::{Cause, Class, Problem, Unusable};

/// The shared reason for an error nobody named. Every catalogue has it.
const UNEXPECTED: &str = "internal.unexpected";

/// What a caller does with an error. There is no other reaction, and none of them invents a
/// result (ADR-0042, 4).
#[derive(Debug, Clone, Copy, PartialEq, Eq, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum Reaction {
    /// End the run and say so.
    Abort,
    /// Stop until the reason is gone.
    Halt,
    /// Wait the named time and repeat once.
    WaitOnce,
    /// Put the work into a queue.
    Queue,
    /// Ask a person.
    Person,
}

/// What the observability component (K15) does with an error.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum Alert {
    /// Nothing; it is part of the normal work.
    None,
    /// Warn an administrator when it goes on.
    Warning,
    /// Call an administrator at once.
    Page,
}

impl Alert {
    /// Returns the level in the word of the catalogue.
    #[must_use]
    pub fn text(self) -> &'static str {
        match self {
            Self::None => "none",
            Self::Warning => "warning",
            Self::Page => "page",
        }
    }
}

/// One error code of a component.
#[derive(Debug, Clone)]
pub struct Entry {
    /// The code without the number of the component, `<class>.<reason>`.
    pub code: String,
    /// The class of the code.
    pub class: Class,
    /// The HTTP status of the answer.
    pub status: StatusCode,
    /// The text for the caller; the same for every occurrence.
    pub title: String,
    /// Whether the same request can succeed later.
    pub is_retryable: bool,
    /// What the caller does.
    pub reaction: Reaction,
    /// The time before the single repeat.
    pub wait: Option<Duration>,
    /// Whether the reason goes into the evidence chain before the answer leaves.
    pub needs_evidence: bool,
    /// What K15 does with it.
    pub alert: Alert,
}

/// The errors one component can return.
#[derive(Debug)]
pub struct Catalogue {
    component: String,
    entries: BTreeMap<String, Entry>,
    unexpected: Entry,
}

/// The generated form.
#[derive(Deserialize)]
struct Generated {
    contract: String,
    errors: Vec<Described>,
}

/// An entry in its generated form.
#[derive(Deserialize)]
struct Described {
    code: String,
    status: u16,
    title: String,
    #[serde(default)]
    retryable: bool,
    reaction: Reaction,
    wait_ms: Option<u64>,
    #[serde(default)]
    evidence: bool,
    alert: Alert,
}

impl Described {
    /// Returns the entry, or `None` when its class or status is unknown.
    fn entry(self) -> Option<Entry> {
        Some(Entry {
            class: Class::of(&self.code)?,
            status: StatusCode::from_u16(self.status).ok()?,
            code: self.code,
            title: self.title,
            is_retryable: self.retryable,
            reaction: self.reaction,
            wait: self.wait_ms.map(Duration::from_millis),
            needs_evidence: self.evidence,
            alert: self.alert,
        })
    }
}

impl Catalogue {
    /// Reads the generated catalogue of a component, named by its number, e.g. `k18`.
    ///
    /// # Errors
    ///
    /// Returns [`Unusable`] when the file cannot be read, belongs to another component or lacks
    /// the shared reasons.
    pub fn load(component: &str, generated: &[u8]) -> Result<Self, Unusable> {
        let unusable = |reason: &str| Unusable(format!("error catalogue of {component} {reason}"));
        let parsed: Generated = serde_json::from_slice(generated)
            .map_err(|error| unusable(&format!("cannot be read: {error}")))?;
        if parsed.contract != format!("{component}.errors.v1") {
            return Err(unusable("belongs to another component"));
        }
        let mut entries = BTreeMap::new();
        for described in parsed.errors {
            let entry = described.entry();
            let entry = entry.ok_or_else(|| unusable("has an entry of another form"))?;
            entries.insert(entry.code.clone(), entry);
        }
        let unexpected = entries.get(UNEXPECTED).cloned();
        Ok(Self {
            unexpected: unexpected.ok_or_else(|| unusable("lacks the shared reasons"))?,
            component: component.to_owned(),
            entries,
        })
    }

    /// Returns the number of the component.
    #[must_use]
    pub fn component(&self) -> &str {
        &self.component
    }

    /// Returns the entry of a problem that this catalogue made.
    #[must_use]
    pub fn entry_of(&self, problem: &Problem) -> Option<&Entry> {
        let (component, code) = problem.code().split_once('.')?;
        self.entries
            .get(code)
            .filter(|_| component == self.component)
    }

    /// Returns all entries, also the shared ones.
    pub fn entries(&self) -> impl Iterator<Item = &Entry> {
        self.entries.values()
    }

    /// Makes a problem for a code given as `<class>.<reason>`. A code that is not in the catalogue
    /// is a mistake in the program: it becomes `internal.unexpected` and is named in the cause, so
    /// that it shows up in the log instead of leaving the component.
    #[must_use]
    pub fn problem(&self, code: &str) -> Problem {
        match self.entries.get(code) {
            Some(entry) => Problem::new(&self.component, entry),
            None => self.unexpected(format!("code {code:?} is not in the catalogue")),
        }
    }

    /// Makes the problem for an error nobody named.
    #[must_use]
    pub fn unexpected(&self, cause: impl Into<Cause>) -> Problem {
        Problem::new(&self.component, &self.unexpected).because(cause)
    }
}

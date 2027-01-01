//! The evidence chain of K13 for the domain.

use mycelvion_callctx::{Call, Pending};
use mycelvion_trust::evidence::{Entry, Foreign, Reader, Stored, Writer};
use mycelvion_wire::{EvidenceRef, Hash, Timestamp};
use serde::{Deserialize, Serialize};
use serde_json::{from_value, to_value};
use time::OffsetDateTime;

use crate::domain::Refusal;
use crate::domain::destruction::{Content, Destruction};
use crate::domain::destruction_list::{Found, Proven, hash};
use crate::domain::evidence::Evidence;
use crate::domain::lock_list::Lock;
use crate::domain::sections::{KIND, Section};

/// The type of the entry about destroyed keys.
const DESTROYED: &str = "k18.key.destroyed";

/// The type of the entry about a key that is locked for good.
const LOCKED: &str = "k18.key.locked";

/// The purpose of the calls about destroyed and locked keys.
const PURPOSE: &str = "system.key-catalogue";

/// The entry about destroyed keys.
#[derive(Serialize)]
struct Destroyed {
    #[serde(flatten)]
    proven: Proven,
    grade: &'static str,
    #[serde(skip_serializing_if = "Option::is_none")]
    backup_free_from: Option<Timestamp>,
}

/// The entry about a locked key.
#[derive(Serialize)]
struct Locked {
    key: Hash,
    at: Timestamp,
    reason: &'static str,
}

/// What K18 needs to find a locked key again.
#[derive(Deserialize)]
struct LockedKey {
    key: Hash,
}

/// Writes entries into the chain and finds those of K18 there.
pub struct EvidenceChain {
    writer: Writer,
    reader: Reader,
}

impl EvidenceChain {
    /// Uses the connection of a writer for both.
    #[must_use]
    pub fn new(writer: Writer) -> Self {
        let reader = writer.reader();
        Self { writer, reader }
    }

    /// Writes an entry about something that has a name of its own. K13 takes a repeat for the same
    /// entry when the name, the fields and the run of the call are the same.
    async fn write(
        &self,
        call: Call,
        name: &str,
        kind: &'static str,
        fields: impl Serialize,
    ) -> Result<EvidenceRef, Refusal> {
        let fields = to_value(fields).map_err(|error| Refusal::Defect(error.into()))?;
        let entry = Entry::new(kind, fields).named(name);
        Ok(self.writer.write(&call, entry).await?)
    }
}

impl EvidenceChain {
    /// Finds the entries of a type since a time or, without one, all of them. Only this unit knows
    /// what it has done with a key, so these types are exact: an entry of another one is an error
    /// and never an order, and nothing at all is used then.
    async fn find(
        &self,
        kind: &'static str,
        since: Option<Timestamp>,
    ) -> Result<Vec<Stored>, Refusal> {
        let start = Timestamp::at(OffsetDateTime::UNIX_EPOCH);
        let since = since.unwrap_or(start);
        let found = self.reader.since(&Call::start(PURPOSE), kind, since).await;
        found.map_err(|problem| match Foreign::behind(&problem) {
            // K13 has answered, so this must not count as its silence.
            Some(foreign) => Refusal::Evidence(foreign.to_string()),
            None => problem.into(),
        })
    }
}

impl Evidence for EvidenceChain {
    fn take_over<'a>(&'a self, section: &'a Section) -> Pending<'a, Result<EvidenceRef, Refusal>> {
        let call = Call {
            run: section.id.clone(),
            ..Call::start("system.key-journal")
        };
        Box::pin(self.write(call, section.id.as_str(), KIND, &section.content))
    }

    fn destroyed<'a>(
        &'a self,
        destruction: &'a Destruction,
    ) -> Pending<'a, Result<EvidenceRef, Refusal>> {
        Box::pin(async move {
            let content = &destruction.content;
            let call = Call {
                run: destruction.run.clone(),
                ..Call::start(PURPOSE)
            };
            let proven = Proven::new(content);
            let fields = Destroyed {
                proven: proven.map_err(|error| Refusal::Defect(error.into()))?,
                grade: content.grade,
                backup_free_from: content.backup_free_from,
            };
            self.write(call, &name(content), DESTROYED, fields).await
        })
    }

    fn destructions(&self, since: Option<Timestamp>) -> Pending<'_, Result<Found, Refusal>> {
        Box::pin(async move {
            let mut found = Found::default();
            for entry in self.find(DESTROYED, since).await? {
                sort(entry, &mut found)?;
            }
            Ok(found)
        })
    }

    fn locked<'a>(&'a self, lock: &'a Lock) -> Pending<'a, Result<EvidenceRef, Refusal>> {
        Box::pin(async move {
            let fields = Locked {
                key: hash(&lock.version),
                at: lock.at,
                reason: "halt",
            };
            let fields = to_value(fields).map_err(|error| Refusal::Defect(error.into()))?;
            let entry = Entry::new(LOCKED, fields);
            Ok(self.writer.write(&Call::start(PURPOSE), entry).await?)
        })
    }

    fn locks(&self, since: Option<Timestamp>) -> Pending<'_, Result<Vec<Hash>, Refusal>> {
        Box::pin(async move {
            let found = self.find(LOCKED, since).await?.into_iter();
            let keys = found.map(|entry| {
                let place = entry.sequence;
                let read = from_value(entry.fields).map(|LockedKey { key }| key);
                read.map_err(|error| unreadable(place, &error))
            });
            keys.collect()
        })
    }
}

/// Names the entry about a destruction. A database that was put back can have one that was only
/// begun. The key store then does it a second time, at another time, and that is another entry.
fn name(content: &Content) -> String {
    let executed = content.executed.map(|time| time.to_string());
    format!("{}/{}", content.id, executed.unwrap_or_default())
}

/// Reads an entry about destroyed keys. One that cannot be read hides something that nobody may
/// use, so it stops the comparison.
fn sort(entry: Stored, found: &mut Found) -> Result<(), Refusal> {
    let place = entry.sequence;
    let read = if entry.version == 1 {
        let certificate = entry.fields.get("certificate").cloned();
        let certificate = from_value(certificate.unwrap_or_default());
        certificate.map(|certificate| found.nameless.push(certificate))
    } else {
        from_value(entry.fields).map(|proven| found.proven.push(proven))
    };
    read.map_err(|error| unreadable(place, &error))
}

fn unreadable(place: u64, error: &serde_json::Error) -> Refusal {
    Refusal::Evidence(format!("entry {place} of k13 cannot be read: {error}"))
}

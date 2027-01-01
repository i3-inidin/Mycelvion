//! The entries that a component has written itself (K13 LLD 5.1). After a restore they tell what
//! its database has lost.

use std::error::Error;
use std::sync::Arc;

use mycelvion_callctx::Call;
use mycelvion_contract::{Catalogue, Contract, Problem};
use mycelvion_identity::Name;
use mycelvion_service::{Client, Input};
use mycelvion_wire::{Hash, Timestamp};
use serde::Deserialize;
use serde_json::Value;

/// The number of entries that one question asks for.
const PAGE: &str = "500";

/// An entry in the chain.
#[derive(Debug, Clone, Deserialize)]
pub struct Stored {
    /// Its number in its epoch. Another epoch has the same numbers.
    pub sequence: u64,
    /// Its hash, which tells it from every other entry.
    pub leaf: Hash,
    /// When K13 has accepted it.
    pub time: Timestamp,
    /// The version of its type with which it was written. Entries stay when a type changes, so
    /// whoever acts upon them reads every version up to that of the catalogue.
    pub version: u32,
    /// The name in the certificate of the unit that wrote it: `spiffe://<installation>/<unit>`.
    pub source: String,
    /// The fields of the type as a JSON object.
    pub fields: Value,
}

impl Stored {
    /// Returns the unit that wrote it, e.g. `k18-installer`, or nothing when the source is not the
    /// name of one. K13 shows a component the entries of all its units. Of an exact type the
    /// [`Reader`] gives back only those of the right ones.
    #[must_use]
    pub fn unit(&self) -> Option<String> {
        let name = Name::parse(&self.source).ok()?;
        Some(name.component().to_owned())
    }
}

/// An entry upon which this release may not act (K13 LLD 2.2). Somebody has written one of an exact
/// type who may not, or its type has a version that this release does not know, because a later one
/// wrote it. Nothing of the answer is given back, and the reading ends there every time until
/// people have looked at it.
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
#[error("entry {sequence} of epoch {epoch}, type {kind}, by {writer:?}, hash {leaf}: {fault}")]
pub struct Foreign {
    fault: Fault,
    writer: String,
    sequence: u64,
    epoch: u64,
    leaf: Hash,
    kind: &'static str,
}

/// Why nobody may act upon an entry.
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
enum Fault {
    #[error("this unit may not write the type")]
    Writer,
    #[error("this release does not know version {0} of the type")]
    Version(u32),
}

impl Foreign {
    /// Returns the entry that ended a reading, or nothing when the problem has another reason. Its
    /// code is that of a K13 that does not answer, but this is an answer.
    #[must_use]
    pub fn behind(problem: &Problem) -> Option<&Self> {
        problem.source()?.downcast_ref()
    }
}

/// What K13 finds in an epoch.
#[derive(Deserialize)]
struct Page {
    epoch: u64,
    entries: Vec<Stored>,
    next_after: Option<u64>,
}

/// What somebody looks for.
struct Search<'a> {
    call: &'a Call,
    kind: &'static str,
    from: Timestamp,
}

/// Finds entries of a component. With its certificate alone it finds only those of its units.
pub struct Reader {
    calls: Arc<Client>,
    catalogue: Arc<Catalogue>,
    types: Arc<Contract>,
}

impl Reader {
    pub(super) fn new(calls: Arc<Client>, catalogue: Arc<Catalogue>, types: Arc<Contract>) -> Self {
        Self {
            calls,
            catalogue,
            types,
        }
    }

    /// Returns every entry of a type since a time, in their order and over all epochs. It is for a
    /// component that repeats what its database has lost: what it has proven before a loss of the
    /// chain is still true. When K13 begins an epoch meanwhile, the entries of that one come the
    /// next time.
    ///
    /// # Errors
    ///
    /// Every error is a problem of the component's catalogue: `halted.evidence` when K13 gives no
    /// entries or shows one upon which nobody may act ([`Foreign`]), `internal.bad_response` when
    /// its answers do not fit together. What was found until then is not returned, because it is
    /// not everything.
    pub async fn since(
        &self,
        call: &Call,
        kind: &'static str,
        from: Timestamp,
    ) -> Result<Vec<Stored>, Problem> {
        let search = Search { call, kind, from };
        // Without a word about the epoch K13 answers for the current one, which is the last.
        let last = self.page(&search, Input::new().query("limit", "1")).await?;
        let mut found = Vec::new();
        for epoch in 1..=last.epoch {
            self.read(&search, epoch, &mut found).await?;
        }
        Ok(found)
    }

    /// Adds what an epoch has.
    async fn read(
        &self,
        search: &Search<'_>,
        epoch: u64,
        found: &mut Vec<Stored>,
    ) -> Result<(), Problem> {
        let mut after: Option<u64> = None;
        loop {
            let mut input = Input::new().query("limit", PAGE);
            input = input.query("epoch", epoch.to_string());
            if let Some(after) = after {
                input = input.query("after", after.to_string());
            }
            let page = self.page(search, input).await?;
            let goes_on = page.next_after.is_none_or(|next| Some(next) > after);
            if page.epoch != epoch || !goes_on {
                let reason = format!("k13 answers something else than epoch {epoch}");
                let problem = self.catalogue.problem("internal.bad_response");
                return Err(problem.because(reason));
            }
            found.extend(page.entries);
            after = page.next_after;
            if after.is_none() {
                return Ok(());
            }
        }
    }

    async fn page(&self, search: &Search<'_>, input: Input) -> Result<Page, Problem> {
        let input = input.query("type", search.kind);
        let input = input.query("from", search.from.to_string());
        let page = self.calls.call(search.call, "searchEntries", input);
        let page = page.await?;
        self.check(search.kind, &page)?;
        Ok(page)
    }

    /// Returns an error when somebody has written an entry of an exact type who may not, or when an
    /// entry has an unknown version.
    fn check(&self, kind: &'static str, page: &Page) -> Result<(), Problem> {
        let Some(newest) = self.types.newest_version(kind) else {
            let reason = format!("the catalogue has no entries of type {kind}");
            return Err(self.catalogue.unexpected(reason));
        };
        // An older version had no other writers, because an exact type keeps those that it has.
        let written = self.types.evidence_type(kind).unwrap_or(newest);
        let fault = |entry: &Stored| {
            let own = self.types.evidence_version(kind, entry.version);
            let (described, unit) = (own.unwrap_or(written), entry.unit());
            if described.exact() && unit.is_none_or(|unit| !described.allows_writer(&unit)) {
                return Some(Fault::Writer);
            }
            let is_known = (1..=newest.version()).contains(&entry.version);
            (!is_known).then_some(Fault::Version(entry.version))
        };
        let mut entries = page.entries.iter();
        let Some((entry, fault)) = entries.find_map(|entry| Some((entry, fault(entry)?))) else {
            return Ok(());
        };
        let foreign = Foreign {
            fault,
            writer: entry.source.clone(),
            sequence: entry.sequence,
            epoch: page.epoch,
            leaf: entry.leaf.clone(),
            kind,
        };
        let problem = self.catalogue.problem("halted.evidence");
        Err(problem.because(foreign))
    }
}

//! The entries that a component has written itself (K13 LLD 5.1). After a restore they tell what
//! its database has lost.

use std::sync::Arc;

use mycelvion_callctx::Call;
use mycelvion_contract::{Catalogue, Problem};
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
    /// The version of its type.
    pub version: u32,
    /// The name in the certificate of the unit that wrote it: `spiffe://<installation>/<unit>`.
    pub source: String,
    /// The fields of the type as a JSON object.
    pub fields: Value,
}

impl Stored {
    /// Returns the unit that wrote it, e.g. `k18-installer`. K13 shows a component the entries of
    /// all its units, so whoever acts on one looks at this first.
    #[must_use]
    pub fn unit(&self) -> &str {
        self.source.rsplit('/').next().unwrap_or_default()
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
}

impl Reader {
    pub(super) fn new(calls: Arc<Client>, catalogue: Arc<Catalogue>) -> Self {
        Self { calls, catalogue }
    }

    /// Returns every entry of a type since a time, in their order and over all epochs. It is for a
    /// component that repeats what its database has lost: what it has proven before a loss of the
    /// chain is still true. When K13 begins an epoch meanwhile, the entries of that one come the
    /// next time.
    ///
    /// # Errors
    ///
    /// Every error is a problem of the component's catalogue: `halted.evidence` when K13 gives no
    /// entries, `internal.bad_response` when its answers do not fit together. What was found until
    /// then is not returned, because it is not everything.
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
        self.calls.call(search.call, "searchEntries", input).await
    }
}

//! What K13 has of the journal and the database does not know any more (K18 LLD 4.6). After a
//! restore K13 can have sections of chains that the database has lost, wholly or in part.

use std::collections::BTreeMap;
use std::time::Duration;

use mycelvion_wire::Timestamp;
use tracing::warn;

use super::Facade;
use crate::domain::Refusal;
use crate::domain::sections::Loss;

/// How much is read again before the oldest entry that waits: the clocks of the database and of K13
/// differ.
const OVERLAP: Duration = Duration::from_hours(1);

impl Facade {
    /// Counts the sections as taken over that K13 has. Where K13 knows more of a chain than the
    /// database, an entry in K13 says what is lost, and stands for the rest of that chain. The same
    /// goes for a chain whose number was given again: K13 would refuse its second life, which has
    /// the same beginnings.
    pub(super) async fn adopt_sections(&self, since: Option<Timestamp>) -> Result<(), Refusal> {
        // What waits can be older than the last comparison.
        let waiting = self.sections.oldest().await?;
        let waiting = waiting.map(|time| time.before(OVERLAP));
        let since = since.map(|time| waiting.map_or(time, |waiting| waiting.min(time)));
        let known = self.evidence.sections(since).await?;
        let mut losses: BTreeMap<String, Loss> = BTreeMap::new();
        for missed in self.sections.missed(&known).await? {
            let content = &missed.proven.content;
            if missed.is_here() {
                self.sections.adopt(&missed.proven).await?;
            } else if missed.is_lost() || missed.is_another_life() {
                let (last, last_hash) = missed.end.unzip();
                let instance = content.instance.clone();
                let loss = losses.entry(instance.clone()).or_insert_with(|| Loss {
                    instance,
                    last: last.unwrap_or_default(),
                    last_hash,
                    known: content.to,
                });
                loss.known = loss.known.max(content.to);
            } else if !content.has_old_name() {
                // Of a chain with an old name the entries before the next one can have gone.
                let (place, instance) = (content.to, &content.instance);
                let what = format!("another entry {place} of the journal of {instance}");
                return Err(Refusal::Evidence(format!("k13 has {what}")));
            }
        }
        if losses.is_empty() {
            return Ok(());
        }
        self.give_up(losses.into_values(), since).await
    }

    /// Lets K13 know what is lost, unless it does already, and does not wait for it any more.
    async fn give_up(
        &self,
        losses: impl Iterator<Item = Loss>,
        since: Option<Timestamp>,
    ) -> Result<(), Refusal> {
        let told = self.evidence.losses(since).await?;
        for loss in losses {
            let before = told.iter().find(|(before, _)| before.covers(&loss));
            let place = if let Some((_, place)) = before {
                place.clone()
            } else {
                let Loss { last, known, .. } = loss;
                warn!(instance = loss.instance, last, known, "entries are lost");
                self.evidence.lost(&loss).await?
            };
            self.sections.give_up(&loss, &place).await?;
        }
        Ok(())
    }
}

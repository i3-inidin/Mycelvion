//! How the journal gets into the evidence chain (K18 LLD 4.6). One instance hands over the sections
//! of all; every instance looks how far K13 is and stops when it is too far behind.

use std::sync::atomic::Ordering;
use std::time::Duration;

use mycelvion_wire::Timestamp;

use super::Facade;
use crate::domain::Refusal;
use crate::domain::sections::Section;

/// The age at which entries become a section, even if they are only a few.
const RIPE: Duration = Duration::from_mins(1);

/// How long entries stay here after K13 has taken them over.
const KEPT: Duration = Duration::from_hours(720);

/// The most sections of each chain that are made at once, and also that go at once.
const AT_ONCE: usize = 20;

impl Facade {
    /// Hands over what is due when this instance keeps house, and looks how far K13 is.
    ///
    /// # Errors
    ///
    /// Returns the first thing that failed, or that K13 is too far behind.
    pub async fn hand_over(&self) -> Result<(), Refusal> {
        if self.table.outage().is_some() {
            return Ok(());
        }
        let done = if self.table.keeps_house().await? {
            self.keep_sections().await
        } else {
            Ok(())
        };
        self.look_after_evidence().await?;
        done?;
        self.admission.backlog().check()
    }

    /// Looks since when entries wait for K13.
    ///
    /// # Errors
    ///
    /// Returns that the database cannot be read.
    pub async fn look_after_evidence(&self) -> Result<(), Refusal> {
        let oldest = self.sections.oldest().await?;
        self.admission.backlog().note(oldest);
        Ok(())
    }

    /// Returns how long the oldest entry has waited for K13, or nothing while nobody knows.
    #[must_use]
    pub fn backlog(&self) -> Option<Duration> {
        self.admission.backlog().age()
    }

    /// Makes sections of what is due, hands over what K13 does not have and removes what is old.
    /// Before that the instance has to know which sections K13 has, or that the database was just
    /// in use. If it is an older one even so, K13 refuses what does not fit. What is wrong with an
    /// entry about a key does not matter here.
    async fn keep_sections(&self) -> Result<(), Refusal> {
        let is_known = self.knows_sections.load(Ordering::Relaxed);
        if !is_known && !self.admission.comparison().is_open() {
            return Ok(());
        }
        for _ in 0..AT_ONCE {
            if !self.make_sections().await? {
                break;
            }
        }
        for section in &self.sections.waiting().await? {
            self.hand_over_one(section).await?;
        }
        for _ in 0..AT_ONCE {
            if self.sections.remove(Timestamp::now().before(KEPT)).await? == 0 {
                break;
            }
        }
        Ok(())
    }

    /// Makes the next section of every chain that needs one, and reports whether there was any.
    async fn make_sections(&self) -> Result<bool, Refusal> {
        let due = self.sections.due(Timestamp::now().before(RIPE)).await?;
        let is_any = !due.is_empty();
        for chain in due {
            let entries = self.sections.entries(&chain).await?;
            // K13 gets nothing of a chain that somebody has changed, so the facade stops soon.
            let section = Section::of(chain, &entries);
            if let Some(section) = section.map_err(|broken| Refusal::Defect(broken.into()))? {
                self.sections.add(&section).await?;
            }
        }
        Ok(is_any)
    }

    /// Signs a section and hands it over. After a failure the same section comes again.
    async fn hand_over_one(&self, section: &Section) -> Result<(), Refusal> {
        if !section.is_signed {
            let statement = section.statement();
            let statement = statement.map_err(|error| Refusal::Defect(error.into()))?;
            let signature = self.attest(&statement).await?;
            self.sections.signed(&section.id, &signature).await?;
        }
        let place = self.evidence.take_over(section).await;
        if place.as_ref().is_err_and(Refusal::is_other) {
            // Somebody has handed over other entries of this chain. The next comparison finds them.
            self.has_others.store(true, Ordering::Relaxed);
        }
        self.sections.taken_over(&section.id, &place?).await
    }
}

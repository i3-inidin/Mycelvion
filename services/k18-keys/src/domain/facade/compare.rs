//! What was destroyed stays destroyed, also when the database was put back (K18 LLD 6.2). Every
//! instance compares it with the evidence chain, at its start and as long as it runs.

use mycelvion_wire::KeyRef;

use super::proofs::own_call;
use super::{DestroyOrder, Facade};
use crate::domain::Refusal;
use crate::domain::comparison::{Look, Mark};
use crate::domain::destruction_list::Returned;
use crate::domain::journal::Record;
use crate::domain::keys::reference;
use crate::domain::rules::Operation;

impl Facade {
    /// Compares the table of keys with the destructions in the evidence chain. What is there again
    /// is locked at once, also during a halt, and then destroyed like everything else. Only after
    /// the first time does this instance use keys that can end. When K13 does not answer, it is
    /// enough that the database was just in use: the unit was only started again.
    ///
    /// # Errors
    ///
    /// Returns why the two could not be compared. An instance that has done it before goes on,
    /// unless its database was put back since.
    pub async fn compare(&self) -> Result<(), Refusal> {
        let comparison = self.admission.comparison();
        let before = (comparison.is_open(), comparison.is_done());
        let look = self.list.look().await?;
        comparison.begin(look.mark);
        let compared = self.take_up(&look).await;
        // An entry that cannot be read is an answer, too, and no reason to go on.
        let is_silent = matches!(compared, Err(Refusal::Problem(_)));
        if let Ok(mark) = &compared {
            comparison.note(*mark);
        } else if is_silent && !self.is_something_left().await? {
            comparison.assume(&look);
        }
        if before != (comparison.is_open(), comparison.is_done()) {
            self.proofs.hurry();
        }
        let goes_on = compared.is_err() && comparison.is_open();
        if goes_on
            && let Some(mark) = &look.mark
            && let Some(mark) = self.list.work_on(mark).await?
        {
            comparison.go_on(mark);
        }
        compared.map(|_| ())
    }

    /// Reports whether something is here that the last comparisons have found in the chain.
    async fn is_something_left(&self) -> Result<bool, Refusal> {
        Ok(!self.list.returned().await?.is_empty())
    }

    /// Takes up what the chain knows and the database does not, and returns the new mark.
    async fn take_up(&self, look: &Look) -> Result<Mark, Refusal> {
        let found = self.evidence.destructions(look.since()).await?;
        for certificate in &found.nameless {
            if self.destructions.find(certificate).await?.is_none() {
                let reason = format!("k13 does not say what {certificate} has destroyed");
                return Err(Refusal::Evidence(reason));
            }
        }
        let mark = self.list.keep(look, &found.proven).await?;
        let mark = mark.ok_or_else(|| {
            let reason = "the database was put back during the comparison";
            Refusal::Evidence(reason.to_owned())
        })?;
        for returned in self.list.returned().await? {
            self.destroy_again(returned).await?;
        }
        if let Some(left) = self.list.returned().await?.first() {
            let reason = format!("{} is destroyed and still there", left.subject);
            return Err(Refusal::Defect(reason.into()));
        }
        Ok(mark)
    }

    /// Begins another destruction of what a restore has brought back. Nobody asks for legal holds:
    /// that was done before the first one. The instance that keeps house finishes it.
    async fn destroy_again(&self, returned: Returned) -> Result<(), Refusal> {
        let order = DestroyOrder {
            subject: returned.subject,
            reason: returned.reason,
            request: returned.certificate,
            hold_checked: None,
        };
        let mut record = Record::of(&own_call(), Operation::Destroy.name());
        record.keys = returned.versions;
        let begun = self.begin(&order, &mut record).await;
        self.noted(record, begun).await?;
        Ok(())
    }

    /// Returns the first version from a number on that was never destroyed. A database that was put
    /// back has forgotten the later ones, and a reference must not mean two keys.
    pub(super) async fn unused(&self, key: &str, from: u32) -> Result<KeyRef, Refusal> {
        let mut number = from;
        loop {
            let version = reference(key, number);
            let version = version.map_err(|error| Refusal::Defect(error.into()))?;
            if !self.list.has(&version).await? {
                return Ok(version);
            }
            number += 1;
        }
    }
}

//! The sections beside the journal (K18 LLD 4.6).

use mycelvion_callctx::Pending;
use mycelvion_contract::Cause;
use mycelvion_jose_pq::SignatureSet;
use mycelvion_wire::{EvidenceRef, Hash, Id, Timestamp};
use time::OffsetDateTime;
use tokio_postgres::Row;
use tokio_postgres::types::Type;

use super::{Database, Parameter, answered, refusal};
use crate::domain::Refusal;
use crate::domain::journal::{Chain, Written};
use crate::domain::sections::{Content, FULL, Section, Sections};

const DUE: &str = "SELECT chains.instance, signed, signed_hash FROM chains
        JOIN journal ON journal.instance = chains.instance AND sequence = signed + 1
    WHERE time <= $1 OR EXISTS (
        SELECT FROM journal AS later
        WHERE later.instance = chains.instance AND later.sequence = signed + $2)";

const ENTRIES: &str = "SELECT sequence, time, entry, hash FROM journal
    WHERE instance = $1 AND sequence > $2 ORDER BY sequence LIMIT $3";

const ADD: &str = "INSERT INTO sections (id, instance, first, last, last_hash, time)
    VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT DO NOTHING";

const WAITING: &str = "SELECT * FROM sections WHERE evidence IS NULL
    ORDER BY instance, first LIMIT 100";

const SIGNED: &str = "UPDATE sections SET signature = $2 WHERE id = $1";

const TAKEN_OVER: &str = "UPDATE sections SET evidence = $2 WHERE id = $1";

const OLDEST: &str = "SELECT min(time) FROM chains
    JOIN journal ON journal.instance = chains.instance AND sequence = taken + 1";

const REMOVE: &str = "WITH gone AS (
        DELETE FROM sections USING chains
        WHERE sections.instance = chains.instance AND sections.first = chains.first
            AND sections.last < chains.taken AND sections.time < $1
        RETURNING sections.instance, sections.first, sections.last)
    DELETE FROM journal USING gone
    WHERE journal.instance = gone.instance
        AND journal.sequence BETWEEN gone.first AND gone.last";

impl Sections for Database {
    fn due(&self, before: Timestamp) -> Pending<'_, Result<Vec<Chain>, Refusal>> {
        Box::pin(async move {
            let session = self.session().await?;
            let named: [Parameter<'_>; 2] = [
                (&before.time(), Type::TIMESTAMPTZ),
                (&i64::from(FULL), Type::INT8),
            ];
            let found = answered(session.query_typed(DUE, &named)).await?;
            let chains: Result<_, Cause> = found.iter().map(chain).collect();
            chains.map_err(Refusal::Defect)
        })
    }

    fn entries<'a>(&'a self, chain: &'a Chain) -> Pending<'a, Result<Vec<Written>, Refusal>> {
        Box::pin(async move {
            let session = self.session().await?;
            let named: [Parameter<'_>; 3] = [
                (&chain.instance(), Type::TEXT),
                (&number(chain.length())?, Type::INT8),
                (&i64::from(FULL), Type::INT8),
            ];
            let found = answered(session.query_typed(ENTRIES, &named)).await?;
            let entries: Result<_, Cause> = found.iter().map(entry).collect();
            entries.map_err(Refusal::Defect)
        })
    }

    fn add<'a>(&'a self, section: &'a Section) -> Pending<'a, Result<(), Refusal>> {
        Box::pin(async move {
            let content = &section.content;
            let session = self.session().await?;
            let values: [Parameter<'_>; 6] = [
                (&section.id.as_str(), Type::TEXT),
                (&content.instance, Type::TEXT),
                (&number(content.from)?, Type::INT8),
                (&number(content.to)?, Type::INT8),
                (&content.last_hash.as_str(), Type::TEXT),
                (&section.time.time(), Type::TIMESTAMPTZ),
            ];
            answered(session.execute_typed(ADD, &values)).await?;
            Ok(())
        })
    }

    fn waiting(&self) -> Pending<'_, Result<Vec<Section>, Refusal>> {
        Box::pin(async move {
            let session = self.session().await?;
            let found = answered(session.query_typed(WAITING, &[])).await?;
            let sections: Result<_, Cause> = found.iter().map(section).collect();
            sections.map_err(Refusal::Defect)
        })
    }

    fn signed<'a>(
        &'a self,
        id: &'a Id,
        signature: &'a SignatureSet,
    ) -> Pending<'a, Result<(), Refusal>> {
        Box::pin(async move {
            let text = serde_json::to_string(signature);
            let text = text.map_err(|error| Refusal::Defect(error.into()))?;
            self.change(SIGNED, id, text).await
        })
    }

    fn taken_over<'a>(
        &'a self,
        id: &'a Id,
        evidence: &'a EvidenceRef,
    ) -> Pending<'a, Result<(), Refusal>> {
        let place = format!("{}@{}", evidence.sequence, evidence.hash.as_str());
        Box::pin(self.change(TAKEN_OVER, id, place))
    }

    fn oldest(&self) -> Pending<'_, Result<Option<Timestamp>, Refusal>> {
        Box::pin(async move {
            let session = self.session().await?;
            let found = answered(session.query_typed_one(OLDEST, &[])).await?;
            let time: Option<OffsetDateTime> = found.try_get(0).map_err(refusal)?;
            Ok(time.map(Timestamp::at))
        })
    }

    fn remove(&self, before: Timestamp) -> Pending<'_, Result<u64, Refusal>> {
        Box::pin(async move {
            let session = self.session().await?;
            let named: [Parameter<'_>; 1] = [(&before.time(), Type::TIMESTAMPTZ)];
            answered(session.execute_typed(REMOVE, &named)).await
        })
    }
}

impl Database {
    /// Changes one value of a section.
    async fn change(&self, statement: &str, id: &Id, value: String) -> Result<(), Refusal> {
        let session = self.session().await?;
        let named: [Parameter<'_>; 2] = [(&id.as_str(), Type::TEXT), (&value, Type::TEXT)];
        let changed = answered(session.execute_typed(statement, &named)).await?;
        if changed == 1 {
            Ok(())
        } else {
            Err(Refusal::Defect(format!("there is no section {id}").into()))
        }
    }
}

/// Returns a place in a chain as the table has it.
fn number(place: u64) -> Result<i64, Refusal> {
    i64::try_from(place).map_err(|error| Refusal::Defect(error.into()))
}

/// Reads a place in a chain.
fn place(row: &Row, name: &str) -> Result<u64, Cause> {
    let place: i64 = row.try_get(name)?;
    Ok(u64::try_from(place)?)
}

fn chain(row: &Row) -> Result<Chain, Cause> {
    let hash: Option<&str> = row.try_get("signed_hash")?;
    let hash = hash.map(Hash::parse).transpose()?;
    let signed = place(row, "signed")?;
    let last = hash.map(|hash| (signed, hash));
    Ok(Chain::after(row.try_get("instance")?, last))
}

fn entry(row: &Row) -> Result<Written, Cause> {
    let hash: &str = row.try_get("hash")?;
    Ok(Written {
        sequence: place(row, "sequence")?,
        time: Timestamp::at(row.try_get("time")?),
        text: row.try_get("entry")?,
        hash: Hash::parse(hash)?,
    })
}

fn section(row: &Row) -> Result<Section, Cause> {
    let (id, hash): (&str, &str) = (row.try_get("id")?, row.try_get("last_hash")?);
    let signature: Option<&str> = row.try_get("signature")?;
    Ok(Section {
        id: Id::parse(id)?,
        content: Content {
            instance: row.try_get("instance")?,
            from: place(row, "first")?,
            to: place(row, "last")?,
            last_hash: Hash::parse(hash)?,
        },
        time: Timestamp::at(row.try_get("time")?),
        is_signed: signature.is_some(),
    })
}

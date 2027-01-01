//! The sections beside the journal (K18 LLD 4.6).

use mycelvion_callctx::Pending;
use mycelvion_contract::Cause;
use mycelvion_jose_pq::SignatureSet;
use mycelvion_store::{Database, Fault, Parameter, Row, Type, answered};
use mycelvion_wire::{EvidenceRef, Hash, Id, Timestamp};
use time::OffsetDateTime;

use super::destructions::to_json;
use crate::domain::Refusal;
use crate::domain::journal::{Chain, Written};
use crate::domain::sections::{Content, FULL, Loss, Missed, Proven, Section, Sections};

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

/// What the database has for the sections of K13 that it does not count as taken over.
const MISSED: &str =
    "SELECT place, same.hash AS hash, ends.sequence AS last, ends.hash AS last_hash
    FROM unnest($1, $2) WITH ORDINALITY AS known (instance, until, place)
        LEFT JOIN journal AS same
            ON same.instance = known.instance AND same.sequence = known.until
        LEFT JOIN LATERAL (
            SELECT sequence, hash FROM journal WHERE journal.instance = known.instance
            ORDER BY sequence DESC LIMIT 1
        ) AS ends ON true
    WHERE NOT EXISTS (
            SELECT FROM sections WHERE sections.instance = known.instance
                AND sections.last = known.until AND evidence IS NOT NULL)
        AND NOT EXISTS (
            SELECT FROM removed WHERE removed.instance = known.instance
                AND removed.last >= known.until)
    ORDER BY place";

/// Sections with other limits that K13 does not have. Their entries get new ones.
const REPLACE: &str = "DELETE FROM sections WHERE instance = $1 AND last >= $2 AND evidence IS NULL
    AND NOT EXISTS (
        SELECT FROM sections AS same
        WHERE same.instance = $1 AND same.first = $2 AND same.last = $3)";

/// Changes one row. It changes none when K13 has the same entries in a section with another end.
const ADOPT: &str = "INSERT INTO sections (id, instance, first, last, last_hash, time, evidence)
    SELECT $1, instance, $3, sequence, hash, time, $5 FROM journal
    WHERE instance = $2 AND sequence = $4
    ON CONFLICT (instance, first) DO UPDATE
        SET evidence = coalesce(sections.evidence, excluded.evidence)
    WHERE sections.last = excluded.last";

const FORGET: &str = "DELETE FROM sections WHERE instance = $1 AND evidence IS NULL";

const GIVE_UP: &str = "INSERT INTO sections (id, instance, first, last, last_hash, time, evidence)
    SELECT $1, instance, taken + 1, sequence, hash, time, $4
    FROM journal JOIN chains USING (instance)
    WHERE instance = $2 AND sequence = $3 AND sequence > taken
    ON CONFLICT DO NOTHING";

/// Says first how far the chains go. The journal lets go only what stands there.
const GOING: &str = "INSERT INTO removed
    SELECT sections.instance, sections.last FROM sections JOIN chains USING (instance)
    WHERE sections.first = chains.first AND evidence IS NOT NULL AND time < $1
        AND (sections.last < taken OR NOT EXISTS (
            SELECT FROM journal
            WHERE journal.instance = sections.instance AND sequence > sections.last))
    ON CONFLICT (instance) DO UPDATE SET last = excluded.last
    RETURNING instance";

const REMOVE: &str = "WITH gone AS (
        DELETE FROM sections USING removed
        WHERE sections.instance = ANY($1) AND removed.instance = sections.instance
            AND sections.last <= removed.last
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
        Box::pin(async move { change(self, SIGNED, id, to_json(signature)?).await })
    }

    fn taken_over<'a>(
        &'a self,
        id: &'a Id,
        evidence: &'a EvidenceRef,
    ) -> Pending<'a, Result<(), Refusal>> {
        Box::pin(change(self, TAKEN_OVER, id, stored(evidence)))
    }

    fn oldest(&self) -> Pending<'_, Result<Option<Timestamp>, Refusal>> {
        Box::pin(async move {
            let session = self.session().await?;
            let found = answered(session.query_typed_one(OLDEST, &[])).await?;
            let time: Option<OffsetDateTime> = found.try_get(0).map_err(Fault::from)?;
            Ok(time.map(Timestamp::at))
        })
    }

    fn missed<'a>(&'a self, known: &'a [Proven]) -> Pending<'a, Result<Vec<Missed>, Refusal>> {
        Box::pin(async move {
            let contents = known.iter().map(|proven| &proven.content);
            let names: Vec<&str> = contents.clone().map(|one| one.instance.as_str()).collect();
            let ends: Result<Vec<i64>, _> = contents.map(|one| number(one.to)).collect();
            let session = self.session().await?;
            let ends = ends?;
            let asked: [Parameter<'_>; 2] = [(&names, Type::TEXT_ARRAY), (&ends, Type::INT8_ARRAY)];
            let found = answered(session.query_typed(MISSED, &asked)).await?;
            let missed: Result<_, Cause> = found.iter().map(|row| missed(row, known)).collect();
            missed.map_err(Refusal::Defect)
        })
    }

    fn adopt<'a>(&'a self, proven: &'a Proven) -> Pending<'a, Result<(), Refusal>> {
        Box::pin(async move {
            let content = &proven.content;
            let (from, to) = (number(content.from)?, number(content.to)?);
            let session = self.session().await?;
            let others: [Parameter<'_>; 3] = [
                (&content.instance, Type::TEXT),
                (&from, Type::INT8),
                (&to, Type::INT8),
            ];
            answered(session.execute_typed(REPLACE, &others)).await?;
            let values: [Parameter<'_>; 5] = [
                (&Id::generate().to_string(), Type::TEXT),
                (&content.instance, Type::TEXT),
                (&from, Type::INT8),
                (&to, Type::INT8),
                (&stored(&proven.place), Type::TEXT),
            ];
            let adopted = answered(session.execute_typed(ADOPT, &values)).await?;
            if adopted == 1 {
                Ok(())
            } else {
                let instance = &content.instance;
                let what = format!("sections of {instance} from {from} with two ends");
                Err(Refusal::Evidence(format!(
                    "k13 and the database have {what}"
                )))
            }
        })
    }

    fn give_up<'a>(
        &'a self,
        loss: &'a Loss,
        place: &'a EvidenceRef,
    ) -> Pending<'a, Result<(), Refusal>> {
        Box::pin(async move {
            let session = self.session().await?;
            let others: [Parameter<'_>; 1] = [(&loss.instance, Type::TEXT)];
            answered(session.execute_typed(FORGET, &others)).await?;
            let values: [Parameter<'_>; 4] = [
                (&Id::generate().to_string(), Type::TEXT),
                (&loss.instance, Type::TEXT),
                (&number(loss.last)?, Type::INT8),
                (&stored(place), Type::TEXT),
            ];
            answered(session.execute_typed(GIVE_UP, &values)).await?;
            Ok(())
        })
    }

    fn remove(&self, before: Timestamp) -> Pending<'_, Result<u64, Refusal>> {
        Box::pin(async move {
            let session = self.session().await?;
            let named: [Parameter<'_>; 1] = [(&before.time(), Type::TIMESTAMPTZ)];
            let going = answered(session.query_typed(GOING, &named)).await?;
            let going: Result<Vec<&str>, _> = going.iter().map(|row| row.try_get(0)).collect();
            let going = going.map_err(Fault::from)?;
            let named: [Parameter<'_>; 1] = [(&going, Type::TEXT_ARRAY)];
            Ok(answered(session.execute_typed(REMOVE, &named)).await?)
        })
    }
}

/// Changes one value of a section.
async fn change(
    database: &Database,
    statement: &str,
    id: &Id,
    value: String,
) -> Result<(), Refusal> {
    let session = database.session().await?;
    let named: [Parameter<'_>; 2] = [(&id.as_str(), Type::TEXT), (&value, Type::TEXT)];
    let changed = answered(session.execute_typed(statement, &named)).await?;
    if changed == 1 {
        Ok(())
    } else {
        Err(Refusal::Defect(format!("there is no section {id}").into()))
    }
}

/// Returns where K13 has something as the table has it.
fn stored(place: &EvidenceRef) -> String {
    format!("{}@{}", place.sequence, place.hash)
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

/// Reads what the database has for one of the sections that it was asked about.
fn missed(row: &Row, known: &[Proven]) -> Result<Missed, Cause> {
    let position = usize::try_from(place(row, "place")?)?;
    let proven = known.get(position.wrapping_sub(1)).cloned();
    let hash = |name: &str| -> Result<Option<Hash>, Cause> {
        let hash: Option<&str> = row.try_get(name)?;
        Ok(hash.map(Hash::parse).transpose()?)
    };
    let end = match hash("last_hash")? {
        Some(hash) => Some((place(row, "last")?, hash)),
        None => None,
    };
    Ok(Missed {
        proven: proven.ok_or("the database names a section that nobody asked about")?,
        hash: hash("hash")?,
        end,
    })
}

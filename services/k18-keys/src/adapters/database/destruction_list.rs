//! What this database has lost of the destructions (K18 LLD 6.2).

use mycelvion_callctx::Pending;
use mycelvion_contract::Cause;
use mycelvion_store::{Database, Fault, Parameter, Row, Type, answered};
use mycelvion_wire::{Hash, Id, KeyRef, Timestamp};
use time::OffsetDateTime;

use super::destructions::text;
use crate::domain::Refusal;
use crate::domain::comparison::{Look, Mark};
use crate::domain::destruction::{Reason, Subject};
use crate::domain::destruction_list::{DestructionList, Extent, Proven, Returned, hash};
use crate::domain::keys::reference;
use crate::domain::rings::Ring;

const LOOK: &str = "SELECT clock_timestamp() AS now, until, running,
        coalesce(until <= clock_timestamp() + interval '1 minute', false) AS is_past,
        coalesce(until <= clock_timestamp() + interval '1 minute' AND running
            BETWEEN clock_timestamp() - interval '5 minutes'
                AND clock_timestamp() + interval '1 minute', false) AS is_fresh
    FROM (VALUES (true)) AS always (one) LEFT JOIN comparison USING (one)";

/// Moves the mark from where it was read, and adds what has no certificate here; the table of keys
/// knows about the others. When the mark is before that place, the database was put back meanwhile,
/// and nothing is written. A comparison that has not come yet may go back.
const KEEP: &str = "WITH moved AS (
        INSERT INTO comparison AS known (until, running)
        SELECT $2, $2 WHERE $1 IS NULL OR EXISTS (SELECT FROM comparison)
        ON CONFLICT (one) DO UPDATE SET until = CASE
                WHEN known.until <= clock_timestamp() + interval '1 minute'
                THEN greatest(known.until, excluded.until)
                ELSE excluded.until END,
            running = least(greatest(known.running, clock_timestamp()),
                clock_timestamp() + interval '1 minute')
        WHERE $1 IS NULL OR known.until >= $1
        RETURNING until, running
    ), listed AS (
        INSERT INTO destruction_list (reference_hash, certificate, subject, reason)
        SELECT said.* FROM moved, unnest($3, $4, $5, $6)
            AS said (reference_hash, certificate, subject, reason)
        WHERE NOT EXISTS (SELECT FROM destructions WHERE destructions.id = said.certificate)
        ON CONFLICT DO NOTHING
    )
    SELECT until, running FROM moved";

const WORK_ON: &str = "UPDATE comparison
    SET running = least(greatest(running, clock_timestamp()),
        clock_timestamp() + interval '1 minute')
    WHERE until >= $1 AND running >= $2 RETURNING until, running";

const RETURNED: &str = "SELECT certificate, subject, reason, keys.key, purpose,
        array_agg(version ORDER BY version) AS versions
    FROM destruction_list JOIN keys USING (reference_hash)
    WHERE destroyed_at IS NULL AND NOT EXISTS (
        SELECT FROM destructions
        WHERE destructions.key = keys.key AND keys.version = ANY(destructions.versions))
    GROUP BY certificate, subject, reason, keys.key, purpose";

const HAS: &str = "SELECT EXISTS (SELECT FROM destruction_list WHERE reference_hash = $1)";

impl DestructionList for Database {
    fn look(&self) -> Pending<'_, Result<Look, Refusal>> {
        Box::pin(async move {
            let session = self.session().await?;
            let found = answered(session.query_typed_one(LOOK, &[])).await?;
            Ok(look(&found)?)
        })
    }

    fn keep<'a>(
        &'a self,
        look: &'a Look,
        proven: &'a [Proven],
    ) -> Pending<'a, Result<Option<Mark>, Refusal>> {
        Box::pin(async move {
            let keys = proven.iter().flat_map(|one| one.keys.iter());
            let keys: Vec<&str> = keys.map(Hash::as_str).collect();
            let known = look.mark.map(|mark| mark.until.time());
            let values: [Parameter<'_>; 6] = [
                (&known, Type::TIMESTAMPTZ),
                (&look.now.time(), Type::TIMESTAMPTZ),
                (&keys, Type::TEXT_ARRAY),
                (&column(proven, |one| one.certificate.as_str()), Type::TEXT_ARRAY),
                (&column(proven, |one| one.subject.name()), Type::TEXT_ARRAY),
                (&column(proven, |one| one.reason.name()), Type::TEXT_ARRAY),
            ];
            let session = self.session().await?;
            let moved = answered(session.query_typed_opt(KEEP, &values)).await?;
            Ok(moved.as_ref().map(mark).transpose()?)
        })
    }

    fn work_on<'a>(&'a self, known: &'a Mark) -> Pending<'a, Result<Option<Mark>, Refusal>> {
        Box::pin(async move {
            let values: [Parameter<'_>; 2] = [
                (&known.until.time(), Type::TIMESTAMPTZ),
                (&known.running.time(), Type::TIMESTAMPTZ),
            ];
            let session = self.session().await?;
            let moved = answered(session.query_typed_opt(WORK_ON, &values)).await?;
            Ok(moved.as_ref().map(mark).transpose()?)
        })
    }

    fn returned(&self) -> Pending<'_, Result<Vec<Returned>, Refusal>> {
        Box::pin(async move {
            let session = self.session().await?;
            let found = answered(session.query_typed(RETURNED, &[])).await?;
            let found: Result<Vec<_>, _> = found.iter().map(parse).collect();
            found.map_err(Refusal::Defect)
        })
    }

    fn has<'a>(&'a self, version: &'a KeyRef) -> Pending<'a, Result<bool, Refusal>> {
        Box::pin(async move {
            let session = self.session().await?;
            let named: [Parameter<'_>; 1] = [(&hash(version).to_string(), Type::TEXT)];
            let answer = answered(session.query_typed_one(HAS, &named)).await?;
            Ok(answer.try_get(0).map_err(Fault::from)?)
        })
    }
}

/// Returns a value of every destruction, once for each of its versions.
fn column<'a>(proven: &'a [Proven], value: fn(&Proven) -> &str) -> Vec<&'a str> {
    let values = proven.iter().flat_map(|one| {
        let keys = one.keys.iter();
        keys.map(move |_| value(one))
    });
    values.collect()
}

fn mark(row: &Row) -> Result<Mark, Fault> {
    Ok(Mark {
        until: Timestamp::at(row.try_get("until")?),
        running: Timestamp::at(row.try_get("running")?),
    })
}

fn look(row: &Row) -> Result<Look, Fault> {
    let until: Option<OffsetDateTime> = row.try_get("until")?;
    Ok(Look {
        now: Timestamp::at(row.try_get("now")?),
        mark: until.map(|_| mark(row)).transpose()?,
        is_past: row.try_get("is_past")?,
        is_fresh: row.try_get("is_fresh")?,
    })
}

/// Reads a row. What does not fit was not written by this program.
fn parse(row: &Row) -> Result<Returned, Cause> {
    let (key, purpose) = (text(row, "key")?, text(row, "purpose")?);
    let numbers: Vec<i32> = row.try_get("versions")?;
    let mut versions = Vec::new();
    for number in numbers {
        versions.push(reference(key, u32::try_from(number)?)?);
    }
    let subject = if text(row, "subject")? == Extent::Ring.name() {
        let (_, name) = key.split_once('/').ok_or("a ring without a holder")?;
        Subject::Ring(Ring::of_key(purpose, name)?)
    } else {
        let version = versions.first().ok_or("a destroyed key without a version")?;
        Subject::Key(version.clone())
    };
    let reason = Reason::parse(text(row, "reason")?);
    Ok(Returned {
        certificate: Id::parse(text(row, "certificate")?)?,
        subject,
        reason: reason.ok_or("an unknown reason in the destruction list")?,
        versions,
    })
}

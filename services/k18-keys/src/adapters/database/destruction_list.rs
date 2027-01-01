//! What this database has lost of the destructions (K18 LLD 6.2).

use mycelvion_callctx::Pending;
use mycelvion_contract::Cause;
use mycelvion_store::{Database, Fault, Parameter, Row, Type, answered};
use mycelvion_wire::{Id, KeyRef, Timestamp};
use time::OffsetDateTime;

use super::destructions::text;
use crate::domain::Refusal;
use crate::domain::comparison::{Look, Mark};
use crate::domain::destruction::Reason;
use crate::domain::destruction_list::{DestructionList, Extent, Listed, Proven, Returned, hash};
use crate::domain::keys::reference;

const LOOK: &str = "SELECT clock_timestamp() AS now, until, running,
        CASE WHEN locks <= clock_timestamp() + interval '1 minute' THEN locks END AS locks,
        CASE WHEN sections <= clock_timestamp() + interval '1 minute' THEN sections END AS sections,
        coalesce(until <= clock_timestamp() + interval '1 minute', false) AS is_past,
        coalesce(until <= clock_timestamp() + interval '1 minute' AND running
            BETWEEN clock_timestamp() - interval '5 minutes'
                AND clock_timestamp() + interval '1 minute', false) AS is_fresh
    FROM (VALUES (true)) AS always (one) LEFT JOIN comparison USING (one)";

/// Moves the mark from where it was read, and adds what has no certificate here; the table of keys
/// knows about the others. When the mark is before that place, the database was put back meanwhile,
/// and nothing is written. A comparison that has not come yet may go back. The locks were read just
/// before, and so were the sections if this instance does not know the database; both times move.
const KEEP: &str = "WITH moved AS (
        INSERT INTO comparison AS known (until, running, locks, sections)
        SELECT $2, $2, $2, $2 WHERE $1 IS NULL OR EXISTS (SELECT FROM comparison)
        ON CONFLICT (one) DO UPDATE SET until = CASE
                WHEN known.until <= clock_timestamp() + interval '1 minute'
                THEN greatest(known.until, excluded.until)
                ELSE excluded.until END,
            locks = CASE WHEN known.locks > clock_timestamp() + interval '1 minute'
                THEN excluded.locks
                ELSE greatest(known.locks, excluded.locks) END,
            sections = CASE WHEN known.sections > clock_timestamp() + interval '1 minute'
                THEN excluded.sections
                ELSE greatest(known.sections, excluded.sections) END,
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

/// What is there of these destructions. The table of keys knows about those that have a certificate
/// here.
const FOUND: &str = "SELECT certificate, subject, reason, key,
        array_agg(version ORDER BY version) AS versions,
        bool_and(locked_at IS NOT NULL) AS is_locked
    FROM unnest($1, $2, $3, $4) AS said (reference_hash, certificate, subject, reason)
        JOIN keys USING (reference_hash)
    WHERE destroyed_at IS NULL AND NOT EXISTS (
        SELECT FROM destructions
        WHERE destructions.id = said.certificate
            OR (destructions.key = keys.key AND keys.version = ANY(destructions.versions)))
    GROUP BY certificate, subject, reason, key ORDER BY certificate, key";

/// Every version counts once, with what the list says first about it. The names of certificates are
/// in the order of their time.
const RETURNED: &str = "SELECT certificate, subject, reason, key,
        array_agg(version ORDER BY version) AS versions,
        bool_and(locked_at IS NOT NULL) AS is_locked
    FROM (
        SELECT DISTINCT ON (keys.key, version)
            certificate, subject, reason, keys.key, version, locked_at
        FROM destruction_list JOIN keys USING (reference_hash)
        WHERE destroyed_at IS NULL AND NOT EXISTS (
            SELECT FROM destructions
            WHERE destructions.key = keys.key AND keys.version = ANY(destructions.versions))
        ORDER BY keys.key, version, ends_ring DESC, certificate
    ) AS known
    GROUP BY certificate, subject, reason, key ORDER BY certificate, key";

const KNOWS: &str = "SELECT EXISTS (SELECT FROM destruction_list WHERE certificate = $1)";

const FIND: &str = "SELECT certificate, subject, reason FROM destruction_list
    WHERE reference_hash = $1 ORDER BY ends_ring DESC, certificate LIMIT 1";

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
            let [keys, certificates, subjects, reasons] = columns(proven);
            let known = look.mark.map(|mark| mark.until.time());
            let values: [Parameter<'_>; 6] = [
                (&known, Type::TIMESTAMPTZ),
                (&look.now.time(), Type::TIMESTAMPTZ),
                (&keys, Type::TEXT_ARRAY),
                (&certificates, Type::TEXT_ARRAY),
                (&subjects, Type::TEXT_ARRAY),
                (&reasons, Type::TEXT_ARRAY),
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

    fn found<'a>(&'a self, proven: &'a [Proven]) -> Pending<'a, Result<Vec<Returned>, Refusal>> {
        Box::pin(async move {
            let [keys, certificates, subjects, reasons] = columns(proven);
            let values: [Parameter<'_>; 4] = [
                (&keys, Type::TEXT_ARRAY),
                (&certificates, Type::TEXT_ARRAY),
                (&subjects, Type::TEXT_ARRAY),
                (&reasons, Type::TEXT_ARRAY),
            ];
            let session = self.session().await?;
            let found = answered(session.query_typed(FOUND, &values)).await?;
            let found: Result<Vec<_>, _> = found.iter().map(parse).collect();
            found.map_err(Refusal::Defect)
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

    fn knows<'a>(&'a self, certificate: &'a Id) -> Pending<'a, Result<bool, Refusal>> {
        Box::pin(async move {
            let session = self.session().await?;
            let named: [Parameter<'_>; 1] = [(&certificate.as_str(), Type::TEXT)];
            let answer = answered(session.query_typed_one(KNOWS, &named)).await?;
            Ok(answer.try_get(0).map_err(Fault::from)?)
        })
    }

    fn find<'a>(&'a self, version: &'a KeyRef) -> Pending<'a, Result<Option<Listed>, Refusal>> {
        Box::pin(async move {
            let session = self.session().await?;
            let hash = hash(version);
            let named: [Parameter<'_>; 1] = [(&hash.as_str(), Type::TEXT)];
            let found = answered(session.query_typed_opt(FIND, &named)).await?;
            let found = found.as_ref().map(listed).transpose();
            found.map_err(Refusal::Defect)
        })
    }
}

/// Returns the columns of the list for some destructions, with a row for each of their versions.
fn columns(proven: &[Proven]) -> [Vec<&str>; 4] {
    let mut columns = <[Vec<&str>; 4]>::default();
    for one in proven {
        for key in &one.keys {
            let row = [
                key.as_str(),
                one.certificate.as_str(),
                one.subject.name(),
                one.reason.name(),
            ];
            for (column, value) in columns.iter_mut().zip(row) {
                column.push(value);
            }
        }
    }
    columns
}

fn mark(row: &Row) -> Result<Mark, Fault> {
    Ok(Mark {
        until: Timestamp::at(row.try_get("until")?),
        running: Timestamp::at(row.try_get("running")?),
    })
}

fn look(row: &Row) -> Result<Look, Fault> {
    let until: Option<OffsetDateTime> = row.try_get("until")?;
    let locks: Option<OffsetDateTime> = row.try_get("locks")?;
    let sections: Option<OffsetDateTime> = row.try_get("sections")?;
    Ok(Look {
        now: Timestamp::at(row.try_get("now")?),
        mark: until.map(|_| mark(row)).transpose()?,
        locks: locks.map(Timestamp::at),
        sections: sections.map(Timestamp::at),
        is_past: row.try_get("is_past")?,
        is_fresh: row.try_get("is_fresh")?,
    })
}

/// Reads a row. What does not fit was not written by this program.
fn parse(row: &Row) -> Result<Returned, Cause> {
    let key = text(row, "key")?;
    let numbers: Vec<i32> = row.try_get("versions")?;
    let mut versions = Vec::new();
    for number in numbers {
        versions.push(reference(key, u32::try_from(number)?)?);
    }
    Ok(Returned {
        listed: listed(row)?,
        versions,
        is_locked: row.try_get("is_locked")?,
    })
}

/// Reads what the list says about a version.
fn listed(row: &Row) -> Result<Listed, Cause> {
    let extent = Extent::parse(text(row, "subject")?);
    let reason = Reason::parse(text(row, "reason")?);
    Ok(Listed {
        certificate: Id::parse(text(row, "certificate")?)?,
        extent: extent.ok_or("an unknown extent in the destruction list")?,
        reason: reason.ok_or("an unknown reason in the destruction list")?,
    })
}

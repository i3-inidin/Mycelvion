//! The destructions beside the table of keys (K18 LLD 4.8).

use mycelvion_callctx::Pending;
use mycelvion_contract::Cause;
use mycelvion_jose_pq::SignatureSet;
use mycelvion_store::{Database, Parameter, Row, Type, answered};
use mycelvion_wire::{EvidenceRef, Id, KeyRef, Timestamp};
use serde::Serialize;
use serde::de::DeserializeOwned;
use time::OffsetDateTime;

use crate::domain::Refusal;
use crate::domain::destruction::{Content, Destruction, Destructions, GRADE, Reason, Subject};

const FIND: &str = "SELECT * FROM destructions WHERE id = $1";

const ASKED: &str = "SELECT * FROM destructions WHERE subject = $1 AND request = $2";

const NEWEST: &str = "SELECT * FROM destructions WHERE subject = ANY($1) AND $2 = ANY(versions)
    ORDER BY requested DESC, id DESC LIMIT 1";

/// Adds a destruction and locks its versions at the same moment.
const BEGIN: &str = "WITH begun AS (
        INSERT INTO destructions (id, subject, key, versions, reason, request, run, requested,
            until)
        VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
        ON CONFLICT DO NOTHING RETURNING key, versions
    )
    UPDATE keys SET locked_at = $8 FROM begun
    WHERE keys.key = begun.key AND keys.version = ANY(begun.versions)
        AND locked_at IS NULL AND destroyed_at IS NULL";

/// Notes the time beside the destruction and beside its versions at the same moment.
/// Nothing else sets `destroyed_at`: owners give up their data when a key is destroyed, e.g. K12 a
/// personal store.
const EXECUTED: &str = "WITH done AS (
        UPDATE destructions SET executed = coalesce(executed, $2),
            backup_free_from = coalesce(backup_free_from, $3)
        WHERE id = $1 RETURNING *
    ), gone AS (
        UPDATE keys SET destroyed_at = done.executed FROM done
        WHERE keys.key = done.key AND keys.version = ANY(done.versions) AND destroyed_at IS NULL
    )
    SELECT * FROM done";

const SIGNED: &str = "UPDATE destructions SET signature = coalesce(signature, $2)
    WHERE id = $1 RETURNING *";

const PROVEN: &str = "UPDATE destructions SET evidence = coalesce(evidence, $2)
    WHERE id = $1 RETURNING *";

const UNFINISHED: &str = "SELECT * FROM destructions WHERE evidence IS NULL AND requested < $1
    ORDER BY requested LIMIT 100";

impl Destructions for Database {
    fn find<'a>(&'a self, id: &'a Id) -> Pending<'a, Result<Option<Destruction>, Refusal>> {
        Box::pin(async move {
            let session = self.session().await?;
            let named: [Parameter<'_>; 1] = [(&id.as_str(), Type::TEXT)];
            let found = answered(session.query_typed_opt(FIND, &named)).await?;
            found.as_ref().map(read).transpose()
        })
    }

    fn asked<'a>(
        &'a self,
        subject: &'a Subject,
        request: &'a Id,
    ) -> Pending<'a, Result<Option<Destruction>, Refusal>> {
        Box::pin(async move {
            let session = self.session().await?;
            let named: [Parameter<'_>; 2] = [
                (&subject.to_string(), Type::TEXT),
                (&request.as_str(), Type::TEXT),
            ];
            let found = answered(session.query_typed_opt(ASKED, &named)).await?;
            found.as_ref().map(read).transpose()
        })
    }

    fn newest<'a>(
        &'a self,
        subjects: &'a [Subject],
        version: &'a KeyRef,
    ) -> Pending<'a, Result<Option<Destruction>, Refusal>> {
        Box::pin(async move {
            let subjects: Vec<String> = subjects.iter().map(ToString::to_string).collect();
            let number = version.version().map(i32::try_from).transpose();
            let number = number.map_err(|error| Refusal::Defect(error.into()))?;
            let session = self.session().await?;
            let named: [Parameter<'_>; 2] = [(&subjects, Type::TEXT_ARRAY), (&number, Type::INT4)];
            let found = answered(session.query_typed_opt(NEWEST, &named)).await?;
            found.as_ref().map(read).transpose()
        })
    }

    fn begin<'a>(&'a self, destruction: &'a Destruction) -> Pending<'a, Result<(), Refusal>> {
        Box::pin(async move {
            let content = &destruction.content;
            let versions = content
                .versions
                .iter()
                .map(|version| i32::try_from(*version));
            let versions: Result<Vec<i32>, _> = versions.collect();
            let versions = versions.map_err(|error| Refusal::Defect(error.into()))?;
            let until = content.until.map(i32::try_from).transpose();
            let until = until.map_err(|error| Refusal::Defect(error.into()))?;
            let session = self.session().await?;
            let values: [Parameter<'_>; 9] = [
                (&content.id.as_str(), Type::TEXT),
                (&content.subject.to_string(), Type::TEXT),
                (&content.subject.key(), Type::TEXT),
                (&versions, Type::INT4_ARRAY),
                (&content.reason.name(), Type::TEXT),
                (&content.request.as_str(), Type::TEXT),
                (&destruction.run.as_str(), Type::TEXT),
                (&content.requested.time(), Type::TIMESTAMPTZ),
                (&until, Type::INT4),
            ];
            answered(session.execute_typed(BEGIN, &values)).await?;
            Ok(())
        })
    }

    fn executed<'a>(
        &'a self,
        id: &'a Id,
        executed: Timestamp,
        backup_free_from: Timestamp,
    ) -> Pending<'a, Result<Destruction, Refusal>> {
        Box::pin(async move {
            let named: [Parameter<'_>; 3] = [
                (&id.as_str(), Type::TEXT),
                (&executed.time(), Type::TIMESTAMPTZ),
                (&backup_free_from.time(), Type::TIMESTAMPTZ),
            ];
            mark(self, EXECUTED, &named).await
        })
    }

    fn signed<'a>(
        &'a self,
        id: &'a Id,
        signature: &'a SignatureSet,
    ) -> Pending<'a, Result<Destruction, Refusal>> {
        Box::pin(async move {
            let text = to_json(signature)?;
            let named: [Parameter<'_>; 2] = [(&id.as_str(), Type::TEXT), (&text, Type::TEXT)];
            mark(self, SIGNED, &named).await
        })
    }

    fn proven<'a>(
        &'a self,
        id: &'a Id,
        evidence: &'a EvidenceRef,
    ) -> Pending<'a, Result<Destruction, Refusal>> {
        Box::pin(async move {
            let text = to_json(evidence)?;
            let named: [Parameter<'_>; 2] = [(&id.as_str(), Type::TEXT), (&text, Type::TEXT)];
            mark(self, PROVEN, &named).await
        })
    }

    fn unfinished(&self, before: Timestamp) -> Pending<'_, Result<Vec<Destruction>, Refusal>> {
        Box::pin(async move {
            let session = self.session().await?;
            let named: [Parameter<'_>; 1] = [(&before.time(), Type::TIMESTAMPTZ)];
            let found = answered(session.query_typed(UNFINISHED, &named)).await?;
            found.iter().map(read).collect()
        })
    }
}

/// Notes something about a destruction and returns what is known then.
async fn mark(
    database: &Database,
    statement: &str,
    named: &[Parameter<'_>],
) -> Result<Destruction, Refusal> {
    let session = database.session().await?;
    let noted = answered(session.query_typed_opt(statement, named)).await?;
    let missing = || Refusal::Defect("a destruction is not in its table".into());
    read(&noted.ok_or_else(missing)?)
}

/// Reads a row. What does not fit was not written by this program.
fn read(row: &Row) -> Result<Destruction, Refusal> {
    parse(row).map_err(Refusal::Defect)
}

fn parse(row: &Row) -> Result<Destruction, Cause> {
    let versions: Vec<i32> = row.try_get("versions")?;
    let versions: Result<Vec<u32>, _> = versions.into_iter().map(u32::try_from).collect();
    let reason = Reason::parse(text(row, "reason")?);
    let until: Option<i32> = row.try_get("until")?;
    Ok(Destruction {
        content: Content {
            id: Id::parse(text(row, "id")?)?,
            subject: Subject::parse(text(row, "subject")?)?,
            versions: versions?,
            until: until.map(u32::try_from).transpose()?,
            reason: reason.ok_or("an unknown reason in the table of destructions")?,
            request: Id::parse(text(row, "request")?)?,
            requested: Timestamp::at(row.try_get("requested")?),
            executed: time_if_any(row, "executed")?,
            backup_free_from: time_if_any(row, "backup_free_from")?,
            grade: GRADE,
        },
        run: Id::parse(text(row, "run")?)?,
        signature: from_json(row, "signature")?,
        evidence: from_json(row, "evidence")?,
    })
}

pub(super) fn text<'a>(row: &'a Row, name: &str) -> Result<&'a str, Cause> {
    Ok(row.try_get(name)?)
}

fn time_if_any(row: &Row, name: &str) -> Result<Option<Timestamp>, Cause> {
    let time: Option<OffsetDateTime> = row.try_get(name)?;
    Ok(time.map(Timestamp::at))
}

/// Returns a value as the text in which the database keeps it.
pub(super) fn to_json(value: &impl Serialize) -> Result<String, Refusal> {
    let text = serde_json::to_string(value);
    text.map_err(|error| Refusal::Defect(error.into()))
}

fn from_json<T: DeserializeOwned>(row: &Row, name: &str) -> Result<Option<T>, Cause> {
    let text: Option<&str> = row.try_get(name)?;
    Ok(text.map(serde_json::from_str).transpose()?)
}

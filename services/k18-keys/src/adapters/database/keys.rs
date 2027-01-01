//! The table of key versions (K18 LLD 2).

use mycelvion_callctx::Pending;
use mycelvion_contract::Cause;
use mycelvion_store::{Database, Fault, Parameter, Row, Type, answered};
use mycelvion_wire::{KeyRef, Timestamp};
use time::OffsetDateTime;

use crate::domain::Refusal;
use crate::domain::keys::{KeyTable, KeyVersion, Kind, Published, reference};
use crate::domain::rules::Operation;

const VERSION: &str = "SELECT * FROM keys WHERE key = $1 AND version = $2";

const CURRENT: &str = "SELECT * FROM keys WHERE key = $1
    ORDER BY (active_from <= $2 AND (replaced_at IS NULL OR replaced_at > $2)
        AND locked_at IS NULL AND destroyed_at IS NULL) DESC, version DESC
    LIMIT 1";

const NEWEST: &str = "SELECT * FROM keys WHERE key = $1 ORDER BY version DESC LIMIT 1";

const OF_PURPOSES: &str = "SELECT * FROM keys
    WHERE purpose = ANY($1) AND public_key IS NOT NULL AND destroyed_at IS NULL
    ORDER BY key, version DESC";

const OF_KEY: &str = "SELECT * FROM keys
    WHERE key = $1 AND public_key IS NOT NULL AND destroyed_at IS NULL
    ORDER BY version DESC";

/// Adds a version and ends the one before it at the same moment.
const ADD: &str = "WITH added AS (
        INSERT INTO keys (key, version, purpose, algorithm, store, store_id, public_key, created,
            active_from, follows)
        VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
        ON CONFLICT DO NOTHING RETURNING key, version, active_from
    ), replaced AS (
        UPDATE keys SET replaced_at = added.active_from FROM added
        WHERE keys.key = added.key AND keys.version < added.version AND keys.replaced_at IS NULL
    )
    SELECT count(*) FROM added";

/// Leaves out the versions of a ring that is destroyed as a whole; only one version has an `@`.
const DUE: &str = "SELECT due.* FROM unnest($1, $2) AS rule (purpose, latest)
    CROSS JOIN LATERAL (
        SELECT * FROM keys
        WHERE keys.purpose = rule.purpose AND replaced_at IS NULL AND destroyed_at IS NULL
            AND (active_from <= latest OR locked_at IS NOT NULL)
            AND NOT EXISTS (
                SELECT FROM destructions
                WHERE destructions.key = keys.key AND keys.version = ANY(destructions.versions)
                    AND strpos(destructions.subject, '@') = 0)
        ORDER BY active_from LIMIT 100
    ) AS due
    ORDER BY due.purpose, due.active_from";

const LEFT: &str = "SELECT * FROM keys WHERE key = $1 AND destroyed_at IS NULL ORDER BY version";

const ALL: &str = "SELECT version FROM keys WHERE key = $1 ORDER BY version";

const HIGHEST: &str = "SELECT key, version FROM keys ORDER BY version DESC LIMIT 1";

const EXPIRED: &str = "SELECT expired.* FROM unnest($1, $2) AS rule (purpose, latest)
    CROSS JOIN LATERAL (
        SELECT * FROM keys
        WHERE keys.purpose = rule.purpose AND replaced_at < latest AND destroyed_at IS NULL
            AND NOT EXISTS (
                SELECT FROM destructions
                WHERE destructions.key = keys.key AND keys.version = ANY(destructions.versions))
        ORDER BY replaced_at LIMIT 100
    ) AS expired
    ORDER BY expired.purpose, expired.replaced_at";

const LOCK: &str = "UPDATE keys SET locked_at = $3
    WHERE key = $1 AND version = $2 AND locked_at IS NULL AND destroyed_at IS NULL";

const BEGUN: &str = "SELECT EXISTS (
        SELECT FROM journal
        WHERE entry::jsonb @> jsonb_build_object('operation', $1, 'result', 'requested',
            'keys', jsonb_build_array($2)))";

/// The first number of the lock says what it is for. A connection that has it gets it again.
const KEEP_HOUSE: &str = "SELECT pg_try_advisory_lock(0x6b313868, 1)";

impl KeyTable for Database {
    fn outage(&self) -> Option<String> {
        Self::outage(self)
    }

    fn version<'a>(
        &'a self,
        reference: &'a KeyRef,
    ) -> Pending<'a, Result<Option<KeyVersion>, Refusal>> {
        Box::pin(async move {
            let Some(version) = number(reference) else {
                return Ok(None);
            };
            let session = self.session().await?;
            let named: [Parameter<'_>; 2] =
                [(&reference.key(), Type::TEXT), (&version, Type::INT4)];
            let found = answered(session.query_typed_opt(VERSION, &named)).await?;
            found.as_ref().map(read).transpose()
        })
    }

    fn current<'a>(
        &'a self,
        key: &'a str,
        now: Timestamp,
    ) -> Pending<'a, Result<Option<KeyVersion>, Refusal>> {
        Box::pin(async move {
            let session = self.session().await?;
            let named: [Parameter<'_>; 2] = [(&key, Type::TEXT), (&now.time(), Type::TIMESTAMPTZ)];
            let found = answered(session.query_typed_opt(CURRENT, &named)).await?;
            found.as_ref().map(read).transpose()
        })
    }

    fn newest<'a>(&'a self, key: &'a str) -> Pending<'a, Result<Option<KeyVersion>, Refusal>> {
        Box::pin(async move {
            let session = self.session().await?;
            let named: [Parameter<'_>; 1] = [(&key, Type::TEXT)];
            let found = answered(session.query_typed_opt(NEWEST, &named)).await?;
            found.as_ref().map(read).transpose()
        })
    }

    fn published<'a>(
        &'a self,
        wanted: Published<'a>,
    ) -> Pending<'a, Result<Vec<KeyVersion>, Refusal>> {
        Box::pin(async move {
            let session = self.session().await?;
            let (statement, named): (&str, Parameter<'_>) = match &wanted {
                Published::Purposes(purposes) => (OF_PURPOSES, (purposes, Type::TEXT_ARRAY)),
                Published::Key(key) => (OF_KEY, (key, Type::TEXT)),
            };
            let found = answered(session.query_typed(statement, &[named])).await?;
            found.iter().map(read).collect()
        })
    }

    fn add<'a>(
        &'a self,
        version: &'a KeyVersion,
        follows: u32,
    ) -> Pending<'a, Result<bool, Refusal>> {
        Box::pin(async move {
            let KeyVersion { reference, .. } = version;
            let Some(number) = number(reference) else {
                return Err(Refusal::Defect(format!("no version in {reference}").into()));
            };
            let follows = i32::try_from(follows).map_err(|error| Refusal::Defect(error.into()))?;
            let session = self.session().await?;
            let values: [Parameter<'_>; 10] = [
                (&reference.key(), Type::TEXT),
                (&number, Type::INT4),
                (&reference.purpose(), Type::TEXT),
                (&version.kind.algorithm(), Type::TEXT),
                (&version.store, Type::TEXT),
                (&version.store_id, Type::TEXT),
                (&version.public_key, Type::BYTEA),
                (&version.created.time(), Type::TIMESTAMPTZ),
                (&version.active_from.time(), Type::TIMESTAMPTZ),
                (&follows, Type::INT4),
            ];
            let added = answered(session.query_typed_one(ADD, &values)).await?;
            let count: i64 = added.try_get(0).map_err(Fault::from)?;
            Ok(count == 1)
        })
    }

    fn due<'a>(
        &'a self,
        latest: &'a [(&'a str, Timestamp)],
    ) -> Pending<'a, Result<Vec<KeyVersion>, Refusal>> {
        Box::pin(older(self, DUE, latest))
    }

    fn left<'a>(&'a self, key: &'a str) -> Pending<'a, Result<Vec<KeyVersion>, Refusal>> {
        Box::pin(async move {
            let session = self.session().await?;
            let named: [Parameter<'_>; 1] = [(&key, Type::TEXT)];
            let found = answered(session.query_typed(LEFT, &named)).await?;
            found.iter().map(read).collect()
        })
    }

    fn all<'a>(&'a self, key: &'a str) -> Pending<'a, Result<Vec<KeyRef>, Refusal>> {
        Box::pin(async move {
            let session = self.session().await?;
            let named: [Parameter<'_>; 1] = [(&key, Type::TEXT)];
            let found = answered(session.query_typed(ALL, &named)).await?;
            let version = |row: &Row| -> Result<KeyRef, Cause> {
                let number: i32 = row.try_get("version")?;
                Ok(reference(key, u32::try_from(number)?)?)
            };
            let all: Result<_, Cause> = found.iter().map(version).collect();
            all.map_err(Refusal::Defect)
        })
    }

    fn highest(&self) -> Pending<'_, Result<Option<KeyRef>, Refusal>> {
        Box::pin(async move {
            let session = self.session().await?;
            let found = answered(session.query_typed_opt(HIGHEST, &[])).await?;
            let version = |row: &Row| -> Result<KeyRef, Cause> {
                let number: i32 = row.try_get("version")?;
                Ok(reference(row.try_get("key")?, u32::try_from(number)?)?)
            };
            let highest = found.as_ref().map(version).transpose();
            highest.map_err(Refusal::Defect)
        })
    }

    fn expired<'a>(
        &'a self,
        latest: &'a [(&'a str, Timestamp)],
    ) -> Pending<'a, Result<Vec<KeyVersion>, Refusal>> {
        Box::pin(older(self, EXPIRED, latest))
    }

    fn lock<'a>(
        &'a self,
        reference: &'a KeyRef,
        now: Timestamp,
    ) -> Pending<'a, Result<(), Refusal>> {
        Box::pin(async move {
            let session = self.session().await?;
            let named: [Parameter<'_>; 3] = [
                (&reference.key(), Type::TEXT),
                (&number(reference), Type::INT4),
                (&now.time(), Type::TIMESTAMPTZ),
            ];
            answered(session.execute_typed(LOCK, &named)).await?;
            Ok(())
        })
    }

    fn has_begun<'a>(&'a self, version: &'a KeyRef) -> Pending<'a, Result<bool, Refusal>> {
        Box::pin(async move {
            let session = self.session().await?;
            let named: [Parameter<'_>; 2] = [
                (&Operation::Create.name(), Type::TEXT),
                (&version.as_str(), Type::TEXT),
            ];
            let answer = answered(session.query_typed_one(BEGUN, &named)).await?;
            Ok(answer.try_get(0).map_err(Fault::from)?)
        })
    }

    fn keeps_house(&self) -> Pending<'_, Result<bool, Refusal>> {
        Box::pin(async move {
            let session = self.session().await?;
            let answer = answered(session.query_typed_one(KEEP_HOUSE, &[])).await?;
            Ok(answer.try_get(0).map_err(Fault::from)?)
        })
    }
}

/// Lists versions by a time that every purpose has of its own.
async fn older(
    database: &Database,
    statement: &str,
    latest: &[(&str, Timestamp)],
) -> Result<Vec<KeyVersion>, Refusal> {
    let latest = latest.iter().map(|(purpose, time)| (*purpose, time.time()));
    let (purposes, times): (Vec<&str>, Vec<OffsetDateTime>) = latest.unzip();
    let session = database.session().await?;
    let named: [Parameter<'_>; 2] = [
        (&purposes, Type::TEXT_ARRAY),
        (&times, Type::TIMESTAMPTZ_ARRAY),
    ];
    let found = answered(session.query_typed(statement, &named)).await?;
    found.iter().map(read).collect()
}

/// Returns the number of a version as the table has it.
fn number(reference: &KeyRef) -> Option<i32> {
    i32::try_from(reference.version()?).ok()
}

/// Reads a row. What does not fit was not written by this program.
fn read(row: &Row) -> Result<KeyVersion, Refusal> {
    parse(row).map_err(Refusal::Defect)
}

fn parse(row: &Row) -> Result<KeyVersion, Cause> {
    let kind = Kind::parse(row.try_get("algorithm")?);
    let version: i32 = row.try_get("version")?;
    let time = |name: &str| row.try_get(name).map(Timestamp::at);
    let time_if_any = |name: &str| {
        let time = row.try_get::<_, Option<OffsetDateTime>>(name);
        time.map(|time| time.map(Timestamp::at))
    };
    Ok(KeyVersion {
        reference: reference(row.try_get("key")?, u32::try_from(version)?)?,
        kind: kind.ok_or("an unknown algorithm in the table of keys")?,
        store: row.try_get("store")?,
        store_id: row.try_get("store_id")?,
        public_key: row.try_get("public_key")?,
        created: time("created")?,
        active_from: time("active_from")?,
        replaced_at: time_if_any("replaced_at")?,
        locked_at: time_if_any("locked_at")?,
        destroyed_at: time_if_any("destroyed_at")?,
    })
}

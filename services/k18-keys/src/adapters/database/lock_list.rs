//! What the evidence chain knows about locked versions (K18 LLD 4.7 and 6.2).

use mycelvion_callctx::Pending;
use mycelvion_contract::Cause;
use mycelvion_store::{Database, Fault, Parameter, Row, Type, answered};
use mycelvion_wire::{Hash, KeyRef, Timestamp};

use super::destructions::text;
use crate::domain::Refusal;
use crate::domain::destruction_list::hash;
use crate::domain::keys::reference;
use crate::domain::lock_list::{Lock, LockList};

const ADD: &str = "INSERT INTO lock_list (reference_hash) SELECT unnest($1) ON CONFLICT DO NOTHING";

const RETURNED: &str = "SELECT key, version FROM keys JOIN (
        SELECT reference_hash FROM lock_list UNION SELECT unnest($1)
    ) AS known (reference_hash) USING (reference_hash)
    WHERE locked_at IS NULL AND destroyed_at IS NULL ORDER BY key, version";

const UNPROVEN: &str = "SELECT key, version, locked_at FROM keys
    WHERE locked_at IS NOT NULL AND destroyed_at IS NULL AND public_key IS NOT NULL
        AND NOT EXISTS (
            SELECT FROM lock_list WHERE lock_list.reference_hash = keys.reference_hash)
        AND NOT EXISTS (
            SELECT FROM destructions
            WHERE destructions.key = keys.key AND keys.version = ANY(destructions.versions))
    ORDER BY locked_at LIMIT 100";

const HAS: &str = "SELECT EXISTS (SELECT FROM lock_list WHERE reference_hash = $1)";

impl LockList for Database {
    fn add<'a>(&'a self, locked: &'a [Hash]) -> Pending<'a, Result<(), Refusal>> {
        Box::pin(async move {
            if locked.is_empty() {
                return Ok(());
            }
            let session = self.session().await?;
            let named: [Parameter<'_>; 1] = [(&texts(locked), Type::TEXT_ARRAY)];
            answered(session.execute_typed(ADD, &named)).await?;
            Ok(())
        })
    }

    fn returned<'a>(&'a self, also: &'a [Hash]) -> Pending<'a, Result<Vec<KeyRef>, Refusal>> {
        Box::pin(async move {
            let session = self.session().await?;
            let named: [Parameter<'_>; 1] = [(&texts(also), Type::TEXT_ARRAY)];
            let found = answered(session.query_typed(RETURNED, &named)).await?;
            let found: Result<Vec<_>, _> = found.iter().map(version).collect();
            found.map_err(Refusal::Defect)
        })
    }

    fn unproven(&self) -> Pending<'_, Result<Vec<Lock>, Refusal>> {
        Box::pin(async move {
            let session = self.session().await?;
            let found = answered(session.query_typed(UNPROVEN, &[])).await?;
            let found: Result<Vec<_>, _> = found.iter().map(lock).collect();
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

fn texts(hashes: &[Hash]) -> Vec<&str> {
    hashes.iter().map(Hash::as_str).collect()
}

fn version(row: &Row) -> Result<KeyRef, Cause> {
    let number: i32 = row.try_get("version")?;
    Ok(reference(text(row, "key")?, u32::try_from(number)?)?)
}

fn lock(row: &Row) -> Result<Lock, Cause> {
    Ok(Lock {
        version: version(row)?,
        at: Timestamp::at(row.try_get("locked_at")?),
    })
}

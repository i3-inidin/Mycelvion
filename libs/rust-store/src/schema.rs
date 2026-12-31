//! The schema of a database: numbered SQL files that each run once. The table of the steps is the
//! same as that of the units in Go (`libs/go-store`).

use mycelvion_contract::Cause;
use mycelvion_wire::Hash;

use crate::{Fault, Session, answered};

/// One step: the name of its file, such as `0001_first.sql`, and its text. A step that has run
/// anywhere never changes.
pub type Step = (&'static str, &'static str);

/// Keeps instances that start together from changing the schema together. The lock ends with the
/// connection.
const LOCK: &str = "SELECT pg_advisory_lock(0x6d796365)";

const VERSIONS: &str = "CREATE TABLE IF NOT EXISTS schema_version (
    source text NOT NULL, number integer NOT NULL, name text NOT NULL, hash text NOT NULL,
    applied timestamptz NOT NULL DEFAULT now(), PRIMARY KEY (source, number))";

const KNOWN: &str = "SELECT hash FROM schema_version WHERE source = 'unit' ORDER BY number";

/// Runs the steps that the database does not have yet. A database with other or more steps than the
/// program knows is refused, because nobody knows what they mean.
pub(crate) async fn migrate(session: &Session, steps: &[Step]) -> Result<(), Fault> {
    session.batch_execute(LOCK).await?;
    session.batch_execute(VERSIONS).await?;
    let known = answered(session.query_typed(KNOWN, &[])).await?;
    if known.len() > steps.len() {
        return Err(misfit("the program is older than its database"));
    }
    let known = known.iter().map(|row| row.try_get::<_, String>(0));
    let known: Vec<String> = known.collect::<Result<_, _>>()?;
    for (index, (name, text)) in steps.iter().enumerate() {
        let number = index + 1;
        if !name.starts_with(&format!("{number:04}_")) {
            return Err(misfit(format!("{name} is in the place of step {number}")));
        }
        let hash = Hash::sha256(text.as_bytes());
        let hash = hash.as_str().trim_start_matches("sha256:");
        match known.get(index) {
            Some(before) if before == hash => {}
            Some(_) => return Err(misfit(format!("{name} was changed after it ran"))),
            None => {
                let record = format!(
                    "INSERT INTO schema_version (source, number, name, hash)
                    VALUES ('unit', {number}, '{name}', '{hash}')"
                );
                // The statements of one message are one transaction.
                session.batch_execute(&format!("{text};\n{record}")).await?;
            }
        }
    }
    Ok(())
}

/// Says why program and database do not fit together.
fn misfit(reason: impl Into<Cause>) -> Fault {
    Fault::Defect(reason.into())
}

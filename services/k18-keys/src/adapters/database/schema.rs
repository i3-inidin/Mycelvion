//! The schema of the database: numbered SQL files that each run once. The table of the steps is the
//! same as that of the units in Go (`libs/go-store`).

use mycelvion_wire::Hash;

use super::{Session, refusal};
use crate::domain::Refusal;

/// The steps in their order. One that has run anywhere never changes.
const STEPS: [(&str, &str); 4] = [
    ("0001_keys.sql", include_str!("migrations/0001_keys.sql")),
    (
        "0002_rotation.sql",
        include_str!("migrations/0002_rotation.sql"),
    ),
    (
        "0003_sections.sql",
        include_str!("migrations/0003_sections.sql"),
    ),
    (
        "0004_destructions.sql",
        include_str!("migrations/0004_destructions.sql"),
    ),
];

/// Keeps instances that start together from changing the schema together. The lock ends with the
/// connection.
const LOCK: &str = "SELECT pg_advisory_lock(0x6d796365)";

const VERSIONS: &str = "CREATE TABLE IF NOT EXISTS schema_version (
    source text NOT NULL, number integer NOT NULL, name text NOT NULL, hash text NOT NULL,
    applied timestamptz NOT NULL DEFAULT now(), PRIMARY KEY (source, number))";

const KNOWN: &str = "SELECT hash FROM schema_version WHERE source = 'unit' ORDER BY number";

/// Runs the steps that the database does not have yet. A database with other or more steps than the
/// program knows is refused, because nobody knows what they mean.
pub(super) async fn migrate(session: &Session) -> Result<(), Refusal> {
    session.batch_execute(LOCK).await.map_err(refusal)?;
    session.batch_execute(VERSIONS).await.map_err(refusal)?;
    let known = session.query_typed(KNOWN, &[]).await.map_err(refusal)?;
    if known.len() > STEPS.len() {
        let reason = "the program is older than its database";
        return Err(Refusal::Defect(reason.into()));
    }
    let known = known.iter().map(|row| row.try_get::<_, String>(0));
    let known: Vec<String> = known.collect::<Result<_, _>>().map_err(refusal)?;
    for (index, (name, text)) in STEPS.into_iter().enumerate() {
        let hash = Hash::sha256(text.as_bytes());
        let hash = hash.as_str().trim_start_matches("sha256:");
        match known.get(index) {
            Some(before) if before == hash => {}
            Some(_) => {
                let reason = format!("{name} was changed after it ran");
                return Err(Refusal::Defect(reason.into()));
            }
            None => {
                let number = index + 1;
                let record = format!(
                    "INSERT INTO schema_version (source, number, name, hash)
                    VALUES ('unit', {number}, '{name}', '{hash}')"
                );
                // The statements of one message are one transaction.
                let step = format!("{text};\n{record}");
                session.batch_execute(&step).await.map_err(refusal)?;
            }
        }
    }
    Ok(())
}

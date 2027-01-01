//! Signatures in the journal (K18 LLD 4.7).

use mycelvion_callctx::Pending;
use mycelvion_contract::Cause;
use mycelvion_store::{Database, Parameter, Row, Type, answered};
use mycelvion_wire::{Hash, Timestamp, read};

use super::destructions::text;
use crate::domain::Refusal;
use crate::domain::journal::JournalRef;
use crate::domain::signatures::{Entry, Signatures};

/// The expression is that of the index `journal_outputs`.
const FIND: &str = r#"SELECT instance, sequence, time, entry, hash FROM journal
    WHERE substring(entry FROM '"outputs":\[([^]]*)\]') = $1
        AND strpos(entry, '"result":"ok"') > 0
    ORDER BY time LIMIT 1"#;

impl Signatures for Database {
    fn find<'a>(&'a self, outputs: &'a [&'a Hash]) -> Pending<'a, Result<Option<Entry>, Refusal>> {
        Box::pin(async move {
            let quoted = outputs.iter().map(|hash| format!("\"{hash}\""));
            let members = quoted.collect::<Vec<_>>().join(",");
            let session = self.session().await?;
            let named: [Parameter<'_>; 1] = [(&members, Type::TEXT)];
            let found = answered(session.query_typed_opt(FIND, &named)).await?;
            let found = found.as_ref().map(parse).transpose();
            found.map_err(Refusal::Defect)
        })
    }
}

/// Reads an entry. One that was changed says nothing about what K18 has done.
fn parse(row: &Row) -> Result<Entry, Cause> {
    let (instance, entry) = (text(row, "instance")?, text(row, "entry")?);
    let sequence = u64::try_from(row.try_get::<_, i64>("sequence")?)?;
    let hash = Hash::parse(text(row, "hash")?)?;
    if Hash::sha256(entry.as_bytes()) != hash {
        let place = format!("entry {sequence} of the journal of {instance}");
        return Err(format!("{place} does not fit its hash").into());
    }
    Ok(Entry {
        place: JournalRef {
            instance: instance.to_owned(),
            sequence,
            hash,
        },
        time: Timestamp::at(row.try_get("time")?),
        record: read(entry.as_bytes())?,
    })
}

#[cfg(test)]
mod tests {
    use super::FIND;

    /// With another expression every question would read the whole journal.
    #[test]
    fn the_index_is_on_what_is_asked_for() {
        let step = include_str!("migrations/0007_signatures.sql");
        let (_, asked) = FIND.split_once("WHERE ").unwrap();
        let (expression, _) = asked.split_once(" = $1").unwrap();
        assert!(step.contains(&format!("hash ({expression})")));
    }
}

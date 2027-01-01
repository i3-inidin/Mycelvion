//! The tables of the unit (K18 LLD 1). The library `rust-store` has the way to the database; here
//! is what the unit keeps there, and what a fault of the database means for a call.

mod destruction_list;
mod destructions;
mod journal;
mod keys;
mod lock_list;
mod sections;
mod signatures;

use mycelvion_store::{Fault, Step};

pub use journal::Entries;

use crate::domain::Refusal;

/// The steps of the schema in their order. One that has run anywhere never changes.
pub const STEPS: [Step; 10] = [
    (
        "0001_keys.sql",
        include_str!("database/migrations/0001_keys.sql"),
    ),
    (
        "0002_rotation.sql",
        include_str!("database/migrations/0002_rotation.sql"),
    ),
    (
        "0003_sections.sql",
        include_str!("database/migrations/0003_sections.sql"),
    ),
    (
        "0004_destructions.sql",
        include_str!("database/migrations/0004_destructions.sql"),
    ),
    (
        "0005_destruction_list.sql",
        include_str!("database/migrations/0005_destruction_list.sql"),
    ),
    (
        "0006_lock_list.sql",
        include_str!("database/migrations/0006_lock_list.sql"),
    ),
    (
        "0007_signatures.sql",
        include_str!("database/migrations/0007_signatures.sql"),
    ),
    (
        "0008_removed.sql",
        include_str!("database/migrations/0008_removed.sql"),
    ),
    (
        "0009_succession.sql",
        include_str!("database/migrations/0009_succession.sql"),
    ),
    (
        "0010_ring_ends.sql",
        include_str!("database/migrations/0010_ring_ends.sql"),
    ),
];

impl From<Fault> for Refusal {
    fn from(fault: Fault) -> Self {
        match fault {
            Fault::Away(cause) => Self::Journal(cause),
            Fault::Defect(cause) => Self::Defect(cause),
        }
    }
}

//! The unit with the programs around it: PostgreSQL in a container with the TLS of an installation,
//! and stand-ins for the other components. Docker must be there.

mod container;
mod journal;
mod keys;
mod postgres;
mod schema;
mod stores;
mod unit;

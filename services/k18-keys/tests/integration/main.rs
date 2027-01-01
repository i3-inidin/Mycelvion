//! The unit with the programs around it: PostgreSQL in a container with the TLS of an installation,
//! and stand-ins for the other components. Docker must be there.

mod bench;
mod caller;
mod chain;
mod confirm;
mod destruction;
mod ended;
mod facade;
mod journal;
mod keys;
mod locks;
mod lost;
mod openbao;
mod operations;
mod other_store;
mod postgres;
mod privacy;
mod restore;
mod returned;
mod rotation;
mod running;
mod schema;
mod sections;
mod stores;
mod unit;

//! The way of a component to its own PostgreSQL database, the counterpart of `libs/go-store`: TLS
//! with the certificates of the installation, a schema that belongs to the program, and errors that
//! say whether waiting can help.

mod access;
mod database;
mod fault;
#[cfg(feature = "local-database")]
pub mod local_database;
mod schema;
mod secure;

pub use tokio_postgres::Row;
pub use tokio_postgres::types::{ToSql, Type};

pub use access::{Access, Session, SignIn};
pub use database::{Database, Parameter, answered};
pub use fault::Fault;
pub use schema::Step;

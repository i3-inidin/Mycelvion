//! The frame every Rust component runs in, so that the rules of ADR-0042 and of the interface
//! catalogue 3 to 5 exist once: a server that turns contracts into operations, a client that calls
//! other components by contract, settings from the environment, and the start, the health and the
//! orderly end of a unit.

mod client;
mod listen;
#[cfg(feature = "local-installation")]
pub mod local_installation;
mod server;
mod settings;
mod unit;

pub use client::{Client, Event, Events, Input, Provider};
pub use listen::{Unfinished, listen};
pub use server::{
    Answer, Gate, Mismatch, Outcome, Parts, Provided, Recorder, RefusedCall, Request, Server,
};
pub use settings::{Faults, Settings};
pub use unit::{Base, Component, Health, main, run};

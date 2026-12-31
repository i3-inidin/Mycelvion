//! Events of a component on their way to the event transport of its installation (ADR-0036), the
//! counterpart of `libs/go-events` for units that publish and do not follow. A unit writes an event
//! into its database together with the change that it is about; it is sent afterwards, in its order
//! and at least once.

mod channel;
mod event;
mod frame;
#[cfg(feature = "local-transport")]
pub mod local_transport;
mod outbox;
mod publisher;

pub use outbox::{Outbox, TABLE};

//! Gives a component its proof of who it is and checks the proof of its peers (interface
//! catalogue 3, K22 LLD): a certificate from K22 with one URI name
//! `spiffe://<installation>/<component>`, valid for 24 hours, and TLS 1.3 with `X25519MLKEM768`
//! and ML-DSA-65 only. There is no classical alternative (ADR-0018).
//!
//! Trust comes from one signed bundle, verified with the bundle key that was installed out of
//! band, and from revocation lists. The connections this crate opens and accepts are the only way
//! to use the certificate, so no connection exists whose peer was not checked.

mod acceptor;
mod anchors;
mod authority;
mod bundle;
mod certificate;
mod connector;
mod envelope;
mod held;
mod identity;
mod lists;
#[cfg(feature = "local-ca")]
pub mod local_ca;
mod name;
mod refusal;
mod tls;
mod trust;

pub use acceptor::Acceptor;
pub use anchors::Usage;
pub use authority::{Issued, Issuer};
pub use bundle::{Bundle, SignedBundle};
pub use connector::{Channel, Connector, Transport};
pub use envelope::BundleKey;
pub use identity::{Enrolment, Identity};
pub use name::Name;
pub use refusal::Refusal;
pub use trust::{Source, Trust};

/// The answer of a call to K22 that is still under way.
pub type Pending<'a, T> = std::pin::Pin<Box<dyn Future<Output = Result<T, Refusal>> + Send + 'a>>;

//! Compatibility tests for post-quantum TLS and signatures (K18 LLD 9, L18-6 and L18-7; guideline
//! 7.4). The tests in `tests/` open real connections between `rustls`, Go's `crypto/tls` and the
//! OpenSSL in Node.js, and exchange ML-DSA-65 signatures over an external μ. This library holds
//! what they share.

pub mod certificates;
pub mod connection;
pub mod settings;
pub mod stack;

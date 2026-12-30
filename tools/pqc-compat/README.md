# pqc-compat

Tests whether the TLS and signature stacks of this repository work together with post-quantum algorithms only ([guideline 7.4](../../docs/guidelines/07-post-quantum-cryptography.md), [K18 LLD](../../docs/components/K18-keys-package-operations/lld.md) 9, L18-6 and L18-7). CI runs them with every change to this directory, to the Go side in [`tools/pqc-compat-go`](../pqc-compat-go/README.md), and to the toolchains.

`cargo test` in this directory runs everything. It needs the Go toolchain of `.go-version`; without it the tests fail and are not skipped.

## What works

Every connection uses TLS 1.3 with `X25519MLKEM768` as the only group and ML-DSA-65 certificates on both sides.

| Server | Client | Key exchange | Certificates of both sides |
|---|---|---|---|
| `rustls` 0.23 with `aws-lc-rs` 1.20 | the same | yes | yes |
| `rustls` | Go 1.27 `crypto/tls` | yes | yes |
| Go | `rustls` | yes | yes |

| Signatures with ML-DSA-65 | Result |
|---|---|
| Rust signs over an external μ, Go verifies against the message | yes |
| Go signs over an external μ, Rust verifies against the message | yes |
| Rust and Go compute the same μ | yes |
| Rust verifies the example of RFC 9964, appendix A.1 | yes |

`rustls` 0.23.49 and `webpki` 0.103.17 verify and present ML-DSA certificates without any code of our own: the provider of `aws-lc-rs` contains the algorithm. A component only has to leave out everything else.

## What is refused

A peer that offers only classical key exchange, a peer with an ECDSA certificate even from a trusted authority, a client without a certificate, and a certificate of another authority. The tests check each of these.

## What does not work, and what is not tested

- **`aws-lc-rs` cannot sign an external μ.** Its verification code says so explicitly, and its signing code takes whole messages only. AWS-LC itself can, through `EVP_PKEY_sign`; [`libs/rust-mldsa-mu`](../../libs/rust-mldsa-mu/README.md) calls it (ADR-0041).
- **OpenSSL 3.5 is not in the tables.** Node.js, Python and PostgreSQL use it. The first unit that connects to one of them tests it there.
- **The NATS server** is a Go program of the same Go release; the event library tests it.
- **Header limits** (64 KB in total, 16 KB per field) are a property of the HTTP servers and are tested in the service libraries.

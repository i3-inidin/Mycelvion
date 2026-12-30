# pqc-compat

Tests whether the TLS and signature stacks of this repository work together with post-quantum algorithms only ([guideline 7.4](../../docs/guidelines/07-post-quantum-cryptography.md), [K18 LLD](../../docs/components/K18-keys-package-operations/lld.md) 9, L18-6 and L18-7). CI runs them with every change to this directory, to the other sides in [`tools/pqc-compat-go`](../pqc-compat-go/README.md) and [`tools/pqc-compat-node`](../pqc-compat-node/README.md), and to the toolchains.

`cargo test` in this directory runs everything. It needs the Go toolchain of `.go-version` and the Node.js of `.nvmrc`; without them the tests fail and are not skipped.

## What works

Every connection uses TLS 1.3 with `X25519MLKEM768` as the only group and ML-DSA-65 certificates on both sides.

| Server | Client | Key exchange | Certificates of both sides |
|---|---|---|---|
| `rustls` 0.23 with `aws-lc-rs` 1.20 | the same, Go, Node.js | yes | yes |
| Go 1.27 `crypto/tls` | `rustls`, Node.js | yes | yes |
| Node.js 26 with OpenSSL 3.5 | `rustls`, Go | yes | yes |

| Signatures with ML-DSA-65 | Result |
|---|---|
| Rust signs over an external μ, Go verifies against the message | yes |
| Go signs over an external μ, Rust verifies against the message | yes |
| Rust and Go compute the same μ | yes |
| Rust verifies the example of RFC 9964, appendix A.1 | yes |

`rustls` 0.23.49 and `webpki` 0.103.17 verify and present ML-DSA certificates without any code of our own: the provider of `aws-lc-rs` contains the algorithm. A component only has to leave out everything else.

A Go program has to set `tlsauth=pq` and `tlskex=pq` in its `go.mod` (guideline 7.6). Without the first it does not say that it takes ML-DSA in certificates, and OpenSSL then sends it none.

## What is refused

A peer that offers only classical key exchange, a peer with an ECDSA certificate even from a trusted authority, and a client without a certificate: the tests check each of these with every stack. A certificate of another authority they check with `rustls`.

## What does not work, and what is not tested

- **`aws-lc-rs` cannot sign an external μ.** Its verification code says so explicitly, and its signing code takes whole messages only. AWS-LC itself can, through `EVP_PKEY_sign`; [`libs/rust-mldsa-mu`](../../libs/rust-mldsa-mu/README.md) calls it (ADR-0041).
- **Node.js does not tell a server which group a connection uses.** Its settings allow only one, and its client in these tests checks it.
- **Node.js sends the certificate of its authority after its own**, because it finds it among those it trusts. This makes a handshake about 5.5 KB longer, and every stack accepts it.
- **PostgreSQL and the NATS server** are not in the tables. Every run of the platform in CI connects units to both, with certificates of the installation (ADR-0043).
- **Python** is not in the tables either, because there is no unit in it. The first one brings its side of these tests.
- **Header limits** (64 KB in total, 16 KB per field) are a property of the HTTP servers and are tested in the service libraries. Node.js takes only 16 KB in total unless a server sets `maxHeaderSize`.

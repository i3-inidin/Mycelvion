# rust-identity

## Purpose

Gives a Rust component its certificate from K22 and checks the certificates of its peers ([K22 LLD](../../docs/components/K22-certificate-authority/lld.md) 3 to 5, [guideline 7.4](../../docs/guidelines/07-post-quantum-cryptography.md)): enrolment, renewal, trust bundle, revocation lists, and TLS 1.3 with `X25519MLKEM768` and ML-DSA-65 only. It is the counterpart of [`go-identity`](../go-identity/README.md) and behaves the same. Consumers: `rust-service`, K18.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k22.certificates.v1` | 0.1 | used (enrolment, renewal, bundle, lists) |

## Run locally

Not a program. The feature `local-ca` gives tests an authority inside the process; name it only under `dev-dependencies`.

## Test

`cargo test --all-features` in this directory. The tests open real TLS connections. The calls to K22 are tested with its stand-in in `services/k22-standin`, which the test builds, so the Go toolchain is needed.

## Configuration

None; the service passes `Enrolment` (name, address of K22, credential, bundle key, state file).

## Operations

With `Enrolment::state`, certificate and key survive a restart of the process in a file on the unit's own memory file system; without it a restarted unit needs a new credential. `Identity::run` renews after two thirds of the certificate's life and refreshes the bundle every 10 minutes and the lists every 5. `Identity::degraded` says what is out of date.

A client asks a connection on which nothing has come for 5 seconds whether its other end is still there, and gives it up without an answer in the next 5. So calls get to another instance soon when a host is gone without a word. A new connection goes to the first address of a host at which the component proves its name. All addresses share 10 seconds, so an instance that does not answer does not hide the others. When the caller gives up sooner, the next attempt begins with another address.

## Security notes

- The bundle key comes with the package. The key inside K22's answer is never used.
- The certificate can be used only through `Acceptor`, `Connector` and `Transport`. They check chain, algorithms, use and name during the handshake, and the revocation right after it, before they hand out the connection.
- Peers are known by their URI name, not by DNS name.
- Without a list younger than one hour a new peer is refused; a peer that was already checked stays accepted at most until its certificate ends.
- No key of a withdrawn certificate is trusted, also not through another certificate for the same key.
- Sessions are never resumed, so every connection passes all checks.
- Certificate keys are created in the process and never leave the unit. The state file is readable by the unit's user only and belongs on a memory file system.

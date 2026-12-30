# go-identity

## Purpose

Gives a component its certificate from K22 and checks the certificates of its peers ([K22 LLD](../../docs/components/K22-certificate-authority/lld.md) 3 to 5, [guideline 7.4](../../docs/guidelines/07-post-quantum-cryptography.md)): enrolment, renewal, trust bundle, revocation lists, and TLS 1.3 with `X25519MLKEM768` and ML-DSA-65 only. Consumers: every Go service, `go-service`, the development stand-in of K22, and all tests with real connections.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k22.certificates.v1` | 0.1 | used (enrolment, renewal, bundle, lists) |

## Run locally

Not a program. `localca` gives tests an authority inside the process.

## Test

`go test ./...` in this directory; no containers. The tests open real TLS connections. The HTTP calls to K22 are tested with the stand-in in `services/k22-standin`.

## Configuration

None; the service passes `Enrolment` (name, address of K22, credential, bundle key).

## Operations

With `Enrolment.State`, certificate and key survive a restart of the process in a file on the unit's own memory file system; without it a restarted unit needs a new credential. `Identity.Run` renews after two thirds of the certificate's life and refreshes the bundle every 10 minutes and the lists every 5. `Identity.Degraded` says what is out of date.

A client asks a connection on which nothing has come for 5 seconds whether its other end is still there, and gives it up without an answer in the next 5. So calls get to another instance soon when a host is gone without a word. A new connection goes to the first address of a host at which the component proves its name. All addresses share 10 seconds, so an instance that does not answer does not hide the others.

## Security notes

- The bundle key comes with the package. The key inside K22's answer is never used.
- Peers are known by their URI name, not by DNS name; the chain, the name, the algorithms, withdrawn authorities and the revocation list are checked on every connection.
- Without a list younger than one hour a new peer is refused; a peer that was already checked stays connected at most until its certificate ends.
- Certificate keys are created in the process and never leave the unit. The state file is readable by the unit's user only and belongs on a memory file system.
- `localca` is for tests and for the profile `development` only.

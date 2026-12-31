# k22-standin

## Purpose

Development stand-in of K22, the certificate authority ([K22 LLD](../../docs/components/K22-certificate-authority/lld.md) 7, [ADR-0021](../../docs/decisions/ADR-0021.md)). It gives the components of a development or test installation their certificates over the same contract as Catenarch, which is K22 in every other profile. It refuses to start in any profile but `development`.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k22.certificates.v1` | 0.1 | provided |

## Run locally

The unit runs in a container with the other units of a test installation. At its first start it creates an authority and writes, for each component in `MYCELVION_K22_COMPONENTS`, the files `<name>/credential` and `<name>/bundle-key.pem` into the credential directory. For a component with several instances that know each other, e.g. `k14:3`, the directories are `k14-1` to `k14-3`, and all credentials are for the name `k14`. Give each instance only its own directory.

At every start a component gets a new credential if its last one was used or has expired. So a restart of the stand-in is the way to let a component enrol again whose certificate has ended.

## Test

`go test ./...` in this directory; no containers. The tests run the whole unit and components that enrol, renew and get revoked over the network.

## Configuration

Besides the settings of every unit ([go-service](../../libs/go-service/README.md)):

| Variable | Default | Meaning |
|---|---|---|
| `MYCELVION_K22_PROFILE` | – | Must be `development` |
| `MYCELVION_K22_ADDRESS` | `https://k22:8443` | Address in the certificates for revocation lists |
| `MYCELVION_K22_AUTHORITY_DIR` | – | Directory with the authority, its key and its records |
| `MYCELVION_K22_CREDENTIAL_DIR` | – | Directory that receives credentials and the bundle key |
| `MYCELVION_K22_COMPONENTS` | – | Names that get a credential, separated by commas, with the number of instances if there are several: `k13,k14:3` |

## Operations

Health as in every unit. One log line per request: operation, caller, status, reason.

## Security notes

- The key of the authority lies in a file. Whoever reads the authority directory can issue certificates, so the stand-in must never run for real data.
- A credential is bound to one component name, valid once and for a week; only its digest is kept.
- Renewal needs a current certificate that is not revoked, and a key that was never certified before.
- Only `k14` can revoke certificates.
- Differences to Catenarch: one authority without an intermediate, one revocation list, no approvals, no audit ledger. It says like every unit of ours whether it can do its work (`k18.unit-health.v1`); Catenarch does not, so nobody may count on it.

# k18-installer

## Purpose

`mycelvion-installer readiness` checks whether an installation has everything it needs ([K18 LLD](../../docs/components/K18-keys-package-operations/lld-operations.md) 5.5). A person starts it, after the installation and whenever something has changed at the IdP or in Microsoft 365. It goes through the items of the [installation guide](../../docs/operations/installation.md) and says for each one what it has found: `pass`, `fail` or `unknown`. An item that has not passed also says what somebody has to do, and in which steps of the guide. It repairs nothing, and it never guesses: what it could not see is `unknown`.

It does not know what runs the units. It asks them over their contracts, at the addresses that somebody has written down for it.

| Package | Task |
|---|---|
| `src/domain/readiness` | The items of the guide, and how the result of a report comes about |
| `src/domain/installation` | Where an installation answers |
| `src/adapters/authority` | What it means when K22 gives the check no certificate |
| `src/adapters/units` | R-01: whether every unit answers under its own name and is ready |
| `src/api` | The report, as a document and as text |
| `src/config` | The command line and the files it names |

What this version looks at: R-01, and what people confirm for R-12 to R-14, R-17 and R-18. All other items are `unknown`.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k18.installation.v1` | 0.1 | read: where the installation answers |
| `k18.readiness.v1` | 0.2 | written: the report as a document |
| `k22.certificates.v1` | 0.1 | consumed, for the certificate of the check |
| `k18.unit-health.v1` | 0.1 | consumed: every unit says whether it is ready |

## Run locally

```
go build -o mycelvion-installer ./src
./mycelvion-installer readiness -bundle-key bundle-key.pem -credential credential -report report.json installation.json
```

In the image of this program it is `/unit readiness ...`.

The file about the installation comes from whoever runs the units, best from the same source as the addresses that the units themselves get:

```json
{
  "installation": "example",
  "units": [
    { "workload": "k22", "addresses": ["https://k22:8443"] },
    { "workload": "k14-halt", "addresses": ["https://k14-halt:8443", "https://k14-halt-1:8443", "https://k14-halt-2:8443"] }
  ]
}
```

| Option | What it names |
|---|---|
| `-bundle-key` | File with the key that verifies the trust bundle of the installation. It comes with the package, never from K22 |
| `-credential` | File with a credential of K22 for the name `k18-installer`. K22 takes it once |
| `-state` | File in which the check keeps its certificate and its key. As long as the certificate is valid, at most 24 hours, the next check needs no new credential |
| `-confirm` | `R-12=<where the record is>`: a person confirms what no program can see. For R-12, R-13, R-14, R-17 and R-18; may be named several times |
| `-report` | New file for the report as a document. A file that is already there stays as it is, and nothing is checked |

The report goes to the standard output. For another program the result is a number:

| Returned | Meaning |
|---|---|
| 0 | `pass`: everything was seen and is right |
| 1 | `fail`: something is wrong or missing |
| 2 | Not done: the command line or a file it names cannot be used, or the report cannot be written |
| 3 | `unknown`: nothing wrong was seen, but not everything could be looked at |

## Test

`go test ./...` in this directory; no container is needed. The tests run the whole program against an installation inside the process, with real certificates and connections, and put something else in the place of a unit.

## Configuration

None. Everything is on the command line.

## Operations

- **Ways.** For the time of the check it needs a way to every address in the file. No unit has such a way (K18 LLD 6.3), so whoever runs the units opens it for the check and closes it again.
- **Time.** The check ends after five minutes at the latest. What it has not reached by then is `unknown`.
- **A unit that is not ready** says since when, and for which other components it waits (K18 LLD 5.6). When many wait for the same one, look at that one first. A unit that waits for nobody has a reason of its own, and its log names it. The check does not wait: a unit that still starts is not ready.
- **K22** has no operation for that. It proves its name at each of its addresses, and the certificate of the check shows that it works.
- **A unit that does not know the question**, because it is older, or that refuses it, stays `unknown`. The cause has its answer.

## Security notes

- The certificate of the check has the name `k18-installer` and gives no rights beyond those that a contract gives a component of K18. It is in no database and has no user on the event transport.
- The file named by `-state` contains the private key of this certificate. Only its owner can read it; delete it when the checks are over.
- The credential is sent only after K22 has proved its name with the trust bundle.
- Whatever answers in the place of a unit can put text into an error. The report shows it on one line, cut, and without characters that a terminal would obey.
- The report names units, addresses and errors of the installation. It contains no secret, but it is not for the public.

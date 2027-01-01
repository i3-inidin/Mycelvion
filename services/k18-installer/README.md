# k18-installer

## Purpose

Four commands for an installation, which a person starts:

- `mycelvion-installer audiences` writes for which components each unit gets access tokens, as K02 needs it in its configuration, or compares such a configuration with it (K18 LLD part 5, 3). It reads the package and asks nobody.
- `mycelvion-installer transport` writes the configuration of the server of the event transport, with the rights of each unit (K18 LLD part 5). The server needs it before it starts, so this command asks nobody and needs no certificate.
- `mycelvion-installer prepare` makes what the units need before they start ([K18 LLD part 5](../../docs/components/K18-keys-package-operations/lld-preparation.md)): databases with their logins and passwords, and the streams and consumers of the event transport. It says for each one whether it has made it, found it right or found it different, and names those that no unit needs. It changes and deletes nothing that is there. It also says whether the event transport works with the rights of this release.
- `mycelvion-installer readiness` checks whether an installation has everything it needs (K18 LLD 5.5).

The check runs after the installation and whenever something has changed at the IdP or in Microsoft 365. It goes through the items of the [installation guide](../../docs/operations/installation.md) and says for each one what it has found: `pass`, `fail` or `unknown`. An item that has not passed also says what somebody has to do, and in which steps of the guide. It repairs nothing, and it never guesses: what it could not see is `unknown`.

The program does not know what runs the units. It asks them over their contracts, at the addresses that somebody has written down for it.

| Package | Task |
|---|---|
| `src/domain/readiness` | The items of the guide, and how the result of a report comes about |
| `src/domain/installation` | Where an installation answers |
| `src/adapters/authority` | What it means when K22 gives the check no certificate |
| `src/adapters/events` | The configuration, the streams and the consumers of the event transport, with [go-events](../../libs/go-events/README.md) |
| `src/adapters/tokens` | How the list of tokens in the configuration of K02 differs from what the units need |
| `src/adapters/units` | R-01: whether every unit answers under its own name and is ready |
| `src/api` | What the commands say: the report as a document and as text, and what was prepared |
| `src/config` | The command line and the files it names |

What the check of this version looks at: R-01, and what people confirm for R-12 to R-14, R-17 and R-18. All other items are `unknown`.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k18.installation.v1` | 0.1 | read: where the installation answers |
| `k18.readiness.v1` | 0.2 | written: the report as a document |
| `k02.configuration.v1` | of the package | read by `audiences` with the option `-document`, and checked with the contract in the package |
| `k22.certificates.v1` | 0.1 | consumed, for the certificate of the program |
| `k18.unit.v1` | 0.14 | read with [go-installation](../../libs/go-installation/README.md): what the units need |
| `k18.unit-health.v1` | 0.1 | consumed: every unit says whether it is ready |

## Run locally

```
go build -o mycelvion-installer ./src
./mycelvion-installer audiences -package descriptions
./mycelvion-installer audiences -package descriptions -document k02.json
./mycelvion-installer transport -package descriptions -output nats.json -certificate /run/identity.pem -key /run/identity.pem -anchor /run/anchors.pem -store /data installation.json
./mycelvion-installer prepare -bundle-key bundle-key.pem -credential setup -state setup.pem -package descriptions -passwords passwords -database-password administrator installation.json
./mycelvion-installer readiness -bundle-key bundle-key.pem -credential credential -report report.json installation.json
```

In the image of this program it is `/unit readiness ...`.

The file about the installation, which `audiences` does not need, comes from whoever runs the units, best from the same source as the addresses that the units themselves get:

```json
{
  "installation": "example",
  "units": [
    { "workload": "k22", "addresses": ["https://k22:8443"] },
    { "workload": "k14-halt", "addresses": ["https://k14-halt:8443", "https://k14-halt-1:8443", "https://k14-halt-2:8443"] }
  ],
  "database": "k18-database:5432",
  "events": "k18-nats:4222"
}
```

Options of `audiences`:

| Option | What it names |
|---|---|
| `-package` | Directory with the descriptions of the units and their contracts, as for `prepare` |
| `-document` | The configuration of K02. Without it the command writes the list, with it the command says what differs |

Options of `transport`, all of them needed:

| Option | What it names |
|---|---|
| `-package` | Directory with the descriptions of the units and their contracts, as for `prepare` |
| `-output` | File for the configuration, in JSON, which NATS reads like its own form |
| `-certificate`, `-key`, `-anchor` | Where **the server** finds its certificate with the name `k18-nats`, the key of it, and the trust anchors (PEM) |
| `-store` | The directory in which the server keeps the events |

Options of `prepare` and `readiness`:

| Option | What it names |
|---|---|
| `-bundle-key` | File with the key that verifies the trust bundle of the installation. It comes with the package, never from K22 |
| `-credential` | File with a credential of K22, for the name `k18-setup` (`prepare`) or `k18-installer` (`readiness`). K22 takes it once |
| `-state` | File in which the command keeps its certificate and its key, one for each command. As long as the certificate is valid, at most 24 hours, the next time needs no new credential. Name it for `prepare`: a start that fails after K22 has answered has used up the credential |

Options of `prepare`:

| Option | Default | What it names |
|---|---|---|
| `-package` | – | Directory with the descriptions of the units and their contracts, from the package (K18 LLD 5.1). The root of the sources of a release is one as well |
| `-passwords` | – | Directory for the passwords of the logins, each in `<unit>/password`. Name the same one every time |
| `-database-user` | `postgres` | The administrator of the database server. It has to be a superuser |
| `-database-password` | – | File with the password of this administrator. It is only read |
| `-other-login` | – | A login of the database server that no unit needs but its operation does, such as that of a replica or of the monitoring. May be named several times |
| `-replicas` | `1` | How many servers keep each stream: 1, or 3 in a cluster |
| `-retention` | `168h` | How long events stay |
| `-stream-bytes` | `1073741824` | The largest size of a stream; the oldest events go first |

Whoever sets one of the last three once sets it every time; otherwise the streams are `different`.

Options of `readiness`:

| Option | What it names |
|---|---|
| `-confirm` | `R-12=<where the record is>`: a person confirms what no program can see. For R-12, R-13, R-14, R-17 and R-18; may be named several times |
| `-report` | New file for the report as a document. A file that is already there stays as it is, and nothing is checked |

All write to the standard output. For another program the result is a number:

| Returned | `audiences`, `transport`, `prepare` | `readiness` |
|---|---|---|
| 0 | Everything was written, was made or is right | `pass`: everything was seen and is right |
| 1 | Something is different, or no unit of this release needs it | `fail`: something is wrong or missing |
| 2 | Not done, or not to the end: the last line names the cause | Not done: the command line or a file it names cannot be used, or the report cannot be written |
| 3 | – | `unknown`: nothing wrong was seen, but not everything could be looked at |

## Test

`go test ./...` in this directory, with Docker: the tests of `prepare` start PostgreSQL and NATS in containers. Those of `readiness` run the whole program against an installation inside the process, with real certificates and connections, and put something else in the place of a unit.

## Configuration

None. Everything is on the command line.

## Operations

- **The list for K02.** Run `audiences` before the first start and before every update, and put what it writes into the configuration of K02. When an entry is missing, K02 refuses these tokens with `invalid_target`, and people cannot work there. With `-document` the command names what is missing and what no unit of this release needs. Take the latter out when the last unit of the release before is gone: it lets a component that somebody has taken over get further than it has to. K02 reads its configuration only when it starts.
- **The configuration of the event transport.** Run `transport` before the server starts for the first time and before every update. It contains no secret, so it goes through a review like every other setting. When it is `different`, look at what differs (for each user it names the rights that are missing or too much), move the old file away and run the command again. `right` is said about the **file**. The server takes a new one only with the signal `HUP`, without a new start; whether it did, `prepare` says with the item `rights on the event transport`. It is `unknown` when the server did not answer that question; then `prepare` ends with the error and makes no stream.
- **In an update the server needs the rights of both releases,** because one component after the other is replaced. The new file has only those of the new one. So put into it what `transport` has called too much or needed by nobody, except the right of `k18-setup` that begins with `k18-setup.rights.`, before the server gets it. When the last old unit is gone, take it out again. Keep the old file: to go back to the release before, the server needs it again, with a `HUP`.
- **A unit that must not reach the events any more**, for example because its certificate was revoked: take its user out of the file and send the signal; the server then closes its connections. `transport` says that the user is missing, until somebody puts it back. **At an update `transport` writes a new file with every unit of the release, also this one: take its user out again before the server gets the new file.**
- **`k18-setup` between updates.** Only `prepare` needs this user, and it may delete every stream. Take it out of the file afterwards and send the signal, and put it back before the next `prepare`. `transport` calls it missing in the meantime.
- **A cluster:** the configuration is that of one server. What several servers need to find each other is not in it (K18 LLD part 5, 4).
- **When.** `prepare` runs before the units start for the first time and before every update; then a second start finds everything right. Each time somebody has K22 issue a new credential for `k18-setup`, because the certificate of the last time is valid for 24 hours at most.
- **Before it takes the credential** `prepare` asks whether the database server and the event transport take a connection at all. If not, it stops, and the credential is still good. Everything else, such as a wrong password of the administrator, shows only with the certificate; then the next start needs the file named by `-state` or a new credential.
- **Not needed.** `prepare` calls a stream, a consumer, a login or a database `different` when no unit of this release needs it. In an update that is normal as long as a unit of the release before still runs. When it is gone, and nobody wants to go back to that release, delete them with the tools of NATS and PostgreSQL; the events and the data in them are gone then. Name logins that belong to the operation of the server with `-other-login`.
- **What it says** begins with the installation, the time, the version of the program, the directory of the package and the servers. The package has no version of its own yet; the program is from the same release. Keep the text: nothing else records a preparation.
- **Different.** Nobody knows from outside whether the units can work with it. For a stream, look at the settings that `prepare` names, and either call it with the limits that you want to keep or change the stream with the tools of NATS. For a login or a database, find out who has changed it. When every login may connect to a database, the text has the statement that ends this. When a single other login may, take the right from it (`REVOKE CONNECT`), or the membership that gives it the right.
- **The passwords.** Whoever runs the units gives each directory only to the units that work with this database, and nobody else. Back them up like every other secret of the installation: without the file of a login `prepare` stops, because it cannot get the password back and makes no new one.
- **One at a time.** A second `prepare` at the same database server ends at once and has made nothing. Start it again when the first one has ended.
- **After a crash.** When a login is missing and its file is empty, incomplete, readable for others or not that of the user who starts `prepare`, `prepare` stops and says so. Delete the file and start again: no login needs it, and there is a new password then. When the login exists, never delete the file; put it back from a backup.
- **Ways.** `prepare` needs a way to K22, to the database server and to the event transport. For the time of the check the program needs a way to every address in the file. No unit has such a way (K18 LLD 6.3), so whoever runs the units opens it for the check and closes it again.
- **Time.** The check ends after five minutes at the latest. What it has not reached by then is `unknown`.
- **A unit that is not ready** says since when, and for which other components it waits (K18 LLD 5.6). When many wait for the same one, look at that one first. A unit that waits for nobody has a reason of its own, and its log names it. The check does not wait: a unit that still starts is not ready.
- **K22** has no operation for that. It proves its name at each of its addresses, and the certificate of the check shows that it works.
- **A unit that does not know the question**, because it is older, or that refuses it, stays `unknown`. The cause has its answer.

## Security notes

- `prepare` makes the passwords with the randomness of the operating system (256 bits) and writes each one once, into a file that only its owner can read. The database server gets a verifier, never the password; if it logs the statements of administrators, protect this log like its data (K18 LLD part 5, 1). No password is in the output, in an error or in a log.
- Files of Windows have no such rights: there, whoever may read the directory of `-passwords` may read the passwords. Set its rights before the first start.
- `prepare` signs in only at a server that asks for the password with SCRAM-SHA-256. When the rules of the server (`pg_hba.conf`) say `trust` or `password`, it sends none and says what to change.
- The password of the administrator of the database server opens every database. `prepare` keeps it nowhere; take its file away afterwards.
- `k18-setup`, the name of `prepare`, may make and change every stream, so it can reach every event. K22 gives out a credential for it only when somebody prepares an installation.
- A unit can have answers of the event transport stored in the stream of another component (K18 LLD part 5, 4).
- The certificate of the check has the name `k18-installer` and gives no rights beyond those that a contract gives a component of K18. It is in no database and has no user on the event transport.
- The file named by `-state` contains the private key of a certificate. Only its owner can read it; delete it when the work is over.
- The credential is sent only after K22 has proved its name with the trust bundle.
- Whatever answers in the place of a unit can put text into an error. The report shows it on one line, cut, and without characters that a terminal would obey.
- The report names units, addresses and errors of the installation. It contains no secret, but it is not for the public.

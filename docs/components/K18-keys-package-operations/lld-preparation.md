# K18 Keys, package and operations: low-level design, part 5: preparation of an installation

| | |
|---|---|
| **Status** | Draft |
| **Part 1** | [lld.md](lld.md) · **Part 2** [lld-features.md](lld-features.md) · **Part 3** [lld-secrets.md](lld-secrets.md) · **Part 4** [lld-operations.md](lld-operations.md) |
| **Decisions** | [ADR-0036](../../decisions/ADR-0036.md) (event transport), [ADR-0043](../../decisions/ADR-0043.md) (descriptions of the units) |
| **Contracts** | [`k18-unit.schema.yaml`](../../../contracts/k18-unit.schema.yaml), [`k18-installation.schema.yaml`](../../../contracts/k18-installation.schema.yaml) |

---

## 1. Preparation

A person starts `mycelvion-installer prepare` once K22, the database server and the event transport run, and before the units start; again before every update. It makes what the descriptions of the units ask for (part 4, 5.1) and what no unit may make itself.

- **What it reads:** the descriptions from the package, and where the installation answers ([`k18.installation.v1`](../../../contracts/k18-installation.schema.yaml)). Everything comes from files that whoever runs the units gives it; it does not know what runs them.
- **Databases and logins:** one database and one login for each unit that has a database, also for a program that is not ours (part 4, 5.1). The database belongs to the login, and both have the name of the unit. Units that work with the same database share its login. PostgreSQL lets every login connect to a new database; the installer takes this right away (`CONNECT` of `PUBLIC`), so only the login of a database comes into it. A program's own tables are not made here: whoever runs it runs its commands (part 4, 5.1).
- **Passwords:** the installer makes one for each new login, with 256 bits from the operating system, and keeps it in a new file that only its owner can read: `<directory>/<unit>/password`. On Windows the rights of the directory decide instead. The file and its name are on the disk before the login is made. The server gets only the verifier for SCRAM-SHA-256, so the password is in no statement and in no log of the server. The verifier is in a statement: a server that logs such statements (`log_statement` from `ddl` on) has it in its log. Nobody finds the password from it, but whoever has it can play the server towards this login, if they have its certificate as well, and can sign in once they have seen one sign-in inside TLS. So such a log is protected like the data of the server. A file that is there is never replaced. For a login that exists it is used as it is; without it, or when it is empty, the preparation ends, because nobody can get the password back. For a login that is still missing the installer takes only a file that it can have written itself: a whole password in its own form, which belongs to the user who starts the installer and which nobody else can read. Otherwise it ends and says that the file can be deleted, because no login needs it. So neither half a file after a crash nor a password that somebody thought of, chose or could read comes into use. Only one preparation works on a server at a time: a lock of the server makes a second one end at once, before it makes anything. Whoever runs the units gives each directory only to the units that work with this database; the installer shows no password anywhere. That the installer makes the passwords is the present choice: K18 as the place for them would need K18 before its own database, and K18 has one.
- **The administrator of the database server** is a login that the customer makes together with the server, with the right to make logins and databases for others (in PostgreSQL a superuser). The installer reads its password from a file, uses it for this one start and keeps it nowhere. It sends a password only to a server that asks for it with SCRAM-SHA-256. A server with the method `trust` would let any password look right, and one with `password` would read it: for the administrator this ends the preparation, for a unit its login is `different`, and the text says what to change in the rules of the server.
- **Streams and consumers (ADR-0036):** one stream for each component that publishes, and for each subject that a unit follows a consumer that keeps its place. The operator can set how long events stay, how large a stream becomes, and how many servers keep it.
- **What it says for each of them:** `made`, `right` or `different`. What is different is named setting by setting and stays as it is, because a shorter retention or a smaller stream deletes events. A login is `different` when it has a right beyond its database, when it is a member of another role or somebody is a member of it, or when the server does not let it in with the password in its file. A database is `different` when somebody else owns it, when every login may connect to it (then the text has the statement that ends this), or when a single other login may. A person decides. The installer never deletes anything.
- **What no unit of this release needs** is `different`, too: a stream, a consumer, a login or a database. It can be one of the release before, whose units still run during an update, or one that somebody has made by hand. The first login of the server, the administrator of this start and the databases that PostgreSQL brings along are never named. The server is there for the installation only. Logins that belong to its operation, for a replica or for the monitoring, the operator names at each start; they are still named when they may connect to the database of a unit.
- **Again and again:** it looks before it makes something, so a second start finds everything right. After an error it stops, names the cause and shows how far it came. It tries nothing a second time.
- **The credential** is good for one start. So the installer first asks whether the servers take a connection at all, and only then K22. What else can go wrong shows only with the certificate. With a file for it (`-state`) the next start goes on with the same one; without it the error says that a new credential is needed.
- **Identity:** a certificate with the name `k18-setup` (K22 LLD 3). The configuration of the event transport names it as the only one that may make streams. The readiness check has another name and no such right (part 4, 5.5).
- **Open: how to change a password.** Nothing changes one yet. It takes a moment in which the login and all its units change together, or a second login for each unit.
- **Evidence:** none, because K13 cannot run before that. What it says is the record: the installation, the time, the version, the servers, and everything that was made or found. Whoever starts it keeps it.

---

## 2. Deviations

| Design | Code | Reason |
|---|---|---|
| The package has the descriptions of the units (part 4, 5.1) | There is no build of a package yet. The installer reads them from the sources of the release | Not built yet |

Registered exceptions (guideline 7.6):

| Exception | External party | Why | Where its use shows | Review |
|---|---|---|---|---|
| Units and the installer prove with **SCRAM-SHA-256** (PBKDF2 and HMAC with SHA-256) that they know the password of their login | PostgreSQL | It finds a login by the subject of a certificate, and certificates of the installation have none (K22 LLD 3). It has no other method that keeps the password from the server. Nothing in it is a public key, and it works only inside TLS with `X25519MLKEM768` and certificates with ML-DSA on both sides. The password has 256 random bits, so a recorded sign-in or a stolen verifier tells nobody the password | Every unit with a database (`database` in its description); the access rules of the server allow no other method. [`verifier.go`](../../../libs/go-installation/databases/verifier.go) makes the verifier as RFC 5802 and RFC 5803 describe it, with `crypto/pbkdf2`, `crypto/hmac` and `crypto/sha256` of Go: PostgreSQL would need the password in a statement for that, which its log can keep | 30 Jun 2027 |

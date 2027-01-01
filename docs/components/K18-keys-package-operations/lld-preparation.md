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

## 2. Rights on the event transport

A person of customer IT starts `mycelvion-installer transport` before the server of the event transport starts for the first time, and again before every update. It writes the configuration of the server into a file.

- **Why not in the package:** the server knows each unit by the name in its certificate, and the name of the installation is a part of it. **Why not `prepare`:** it needs the server, and the server needs its rights before it starts.
- **What a unit may do** follows from its description and the contracts (part 4, 5.1): publish the subjects of its own contract; read and confirm at its own place in each subject that it follows; listen to the subjects that it watches; get its own answers. Nobody but `k18-setup` may make streams and consumers, and a certificate without a user has no way in. A unit that publishes nothing is refused every subject in words, because the server takes an empty list for no limit.
- **What else is in the file:** TLS 1.3 with `X25519MLKEM768` only, and that every connection needs a certificate of the installation. Where the server finds its own files is said on the command line.
- **`made`, `right` or `different`** as for everything else (1). It names every setting and every user that differs, for a user also the rights that are missing or too much, and leaves the file as it is. So rights that somebody has added by hand show at the next update. This is said about the file, not about the server.
- **The file** contains no secret and goes through the same review as the settings of the units. Whoever runs the server gives it the file; the server takes a new one without a new start. The command writes it beside its place and then gives it its name, so a crash leaves no half file there.
- **Whether the server has read the file** shows in `prepare`. The server takes a new file only with the signal `HUP`, and nobody can read its rights from it. So the file gives `k18-setup` one more right: to publish to a subject with the SHA-256 of everything that the release decides in the file: the users of the units, the other rights of `k18-setup` and the TLS settings, but not where the server finds its files. `prepare` sends an empty message there. A server that refuses it still has the file of another release, and the item `rights on the event transport` is `different`. When the server does not answer, the item is `unknown`, and the preparation ends with the error before it makes a stream. Nobody can listen to this subject, and no stream keeps it.
- **The order in an update:** a new credential for `k18-setup`; the file, through the review, without the units whose certificates were revoked; the server with the signal; `prepare`; the units, one component after the other.
- **Both releases at the same time:** old and new units run side by side (part 4, 6.1), and the new file has only the rights of the new release. What `transport` calls too much or needed by nobody goes into the new file by hand, and out again when the last old unit is gone. To go back to the release before, the server needs the old file again, so it is kept until then.
- **Taken out by hand:** a unit whose certificate was revoked, because the server does not know the revocation list, and `k18-setup` as long as nobody prepares anything. The server closes the connections of a user that is not in the file any more. A new file has every user again, so a revoked unit has to be taken out of it before the server gets it.

---

## 3. Who gets tokens for whom

K02 gives a component access tokens only for the components that its configuration lists (`audiences` in `k02.configuration.v1`, [K02 LLD 5.4 and 7.3](../K02-identity/lld.md)), and does not start without this list. A person of customer IT starts `mycelvion-installer audiences` when they write that configuration, and again before every update.

- **Why a command:** the list follows from what the units call and from which of these calls the contracts let somebody be behind. So it is different in every release, and nobody has anything to decide. A missing entry stops the work of people with the error `invalid_target`; one that is too much lets whoever has taken over a component get further than this component has to.
- **Without a document** it writes the list as JSON, a line for each component, so that a review shows what a release changes. It is the member `audiences` of the configuration.
- **With the configuration of K02** it says for each component `right` or `different`, and names every component for which a token is missing or not needed by any unit of this release. First it checks the whole document against the contract in the package, and ends with the error when K02 would not start with it. It changes nothing in it.
- **It asks nobody:** it needs no certificate and no running unit, and says nothing about what a running K02 has read. K02 reads its configuration when it starts.
- **Both releases at the same time:** until the last unit of the release before is gone, the configuration needs the entries of both. What is called not needed only because of them stays until then.

---

## 4. Deviations

| Design | Code | Reason |
|---|---|---|
| The package has the descriptions of the units (part 4, 5.1) | There is no build of a package yet. The installer reads them from the sources of the release | Not built yet |
| Three servers in the profile `standard` (part 4, 5.1) | The configuration is that of one server | How the servers find each other and which names their certificates have is not designed |
| A unit publishes only the subjects of its own contract (part 4, 5.1) | A unit that publishes or follows can name any subject outside `$JS.>` for the answers of the server, also one of another component. The answer, or an event that the unit follows, is then stored in that component's stream | NATS checks the rights of the unit for what it publishes, not for the subject of the answer. A unit cannot make an event of its own that way: followers refuse what is not in the contract. It can let an old event come again after newer ones, which a follower recognises only among the last 1,000 since its start; it can take space, so that the oldest events of a full stream go early; and it can cause notices in the health report of followers. Nothing relies on events for proof or for a halt (ADR-0036) |

Registered exceptions (guideline 7.6):

| Exception | External party | Why | Where its use shows | Review |
|---|---|---|---|---|
| Units and the installer prove with **SCRAM-SHA-256** (PBKDF2 and HMAC with SHA-256) that they know the password of their login | PostgreSQL | It finds a login by the subject of a certificate, and certificates of the installation have none (K22 LLD 3). It has no other method that keeps the password from the server. Nothing in it is a public key, and it works only inside TLS with `X25519MLKEM768` and certificates with ML-DSA on both sides. The password has 256 random bits, so a recorded sign-in or a stolen verifier tells nobody the password | Every unit with a database (`database` in its description); the access rules of the server allow no other method. [`verifier.go`](../../../libs/go-installation/databases/verifier.go) makes the verifier as RFC 5802 and RFC 5803 describe it, with `crypto/pbkdf2`, `crypto/hmac` and `crypto/sha256` of Go: PostgreSQL would need the password in a statement for that, which its log can keep | 30 Jun 2027 |

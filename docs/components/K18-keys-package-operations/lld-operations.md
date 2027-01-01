# K18 Keys, package and operations: low-level design, part 4: package and operations

| | |
|---|---|
| **Status** | Draft |
| **Part 1** | [lld.md](lld.md) · **Part 2** [lld-features.md](lld-features.md) · **Part 3** [lld-secrets.md](lld-secrets.md) · **Part 5** [lld-preparation.md](lld-preparation.md) |
| **Decisions** | [ADR-0002](../../decisions/ADR-0002.md) (one package per customer), [ADR-0011](../../decisions/ADR-0011.md) (licences), [ADR-0036](../../decisions/ADR-0036.md) (event transport), [ADR-0043](../../decisions/ADR-0043.md) (one description per unit) |
| **Contracts** | [`k18-unit.schema.yaml`](../../../contracts/k18-unit.schema.yaml), [`k18-installation.schema.yaml`](../../../contracts/k18-installation.schema.yaml), [`k18-readiness.schema.yaml`](../../../contracts/k18-readiness.schema.yaml), [`k18-unit-health.openapi.yaml`](../../../contracts/k18-unit-health.openapi.yaml) |

The sections have the numbers that they had in part 1. Every other number, such as 4.8, is a section of part 1.

---

## 5. Package

### 5.1 Structure

```
charts/mycelvion/
  Chart.yaml                  version = platform version
  values.yaml                 defaults
  profiles/
    small.yaml                k3s, one VM, one instance per service, OpenBao
    standard.yaml             Kubernetes, highly available, ≥ 2 instances
    development.yaml          store-test allowed, CI only
  sites/
    a-azure.yaml              Key Vault, Workload Identity, Azure Disk/Files
    b-datacentre.yaml         HSM or Sigillarch, customer storage classes
    c-inidin.yaml             Sigillarch, remote access for operation by us
  charts/                     sub-charts per component (k01 … k21) and per data store
  key-rules.json              only to replace the key rules of the release (4.3), signed
  feature-catalogue.yaml      switchable features and hard limits (part 2), signed
  network.yaml                allowed connections (6.3), made from the descriptions of the units
descriptions/                 what each unit needs, for the installer (part 5)
```

- Each unit describes in its `unit.json` ([`k18.unit.v1`](../../../contracts/k18-unit.schema.yaml), ADR-0043) which contracts it provides and calls, which events it publishes and follows, whether it has a database, what it reaches outside, and who comes in from outside; the last is true only of units of K01. Several units provide the same contract only if each of them says that it is one of several, such as the connectors of K09; whoever calls it gets the address of each. A unit that takes requests without a contract of ours, such as a guardian of K20 those to its tool, says at which port it waits for them and which member of its configuration names the senders (`senders`). Who they are is the operator's choice, so this way is opened from the document that configures the unit, and a name that is no unit is a fault. Allowed connections, event rights and addresses are made from these descriptions and the contracts; nobody writes them a second time. A program that runs as several units has one description for each, `unit.<part>.json` beside the first; they have the database and the configuration in common. Units of one component with programs of their own can work with one database as well, as the two of K09 do; one of them has it, the other names that one. A program that people start themselves, such as the verifier of K13, says so, and no installation runs it. The same holds for a set of files that another unit gives out, such as the web application of K01, which runs in the browsers of people: it names that unit, and its files are in the image of that unit.
- **Programs that are not ours**, such as a search engine, an object store or text extraction, have a description as well: image, user, port, and what they may write to. Most of them know no certificates with ML-DSA, so none is in the network of the components itself. The unit `k18-companion` stands before each of them (L18-6): it has the certificate of the program, e.g. `k09-search`, lets in only the units that use it, bounds their requests, records everyone else in K13, and reaches the program over a way that no other unit has. It tells the program in the header `Mycelvion-Caller` who calls. A program is asked over HTTP, and one that speaks gRPC, such as the engine of K07, over HTTP/2 with the outcome of each call. Files such as the configuration of a program lie beside its description, which also names the commands of the image that check them, e.g. the tests of alert rules: a program does not start with files that it does not accept. A program that every unit uses, the collector of K15, says so in its description, and every unit gets its address. A program that people open through another component, such as the dashboards of K15 through K01, names that component as a consumer; otherwise only units of its own component may use it. PostgreSQL and NATS need no companion; their TLS stacks verify ML-DSA certificates.
- **Calls of such a program**, for example of the collector to the stores of K15, go through its companion as well. The program asks it for `/<workload>/<path>` at an address that leads only from the program to the companion, and the companion passes the call on with the certificate of the program. It does so only for the workloads named for the program; every other wish is refused and recorded like a stranger at the entrance. The companion sets the call context, because the program knows none: the purpose `system.program-call`, a run, a trace and a deadline. The limits are those of the requests to the program, counted for themselves.
- **The database of such a program**, for example of the engine of K07, is a database of the installation like any other: one database and one role for the program, a certificate and a password for every connection. The program gets neither of them. It asks its companion, which signs in at the server and then passes the connection on. A program that wants several databases gets a schema for each in the one it has. Its description can name an image and commands that make and renew its tables; whoever runs the program runs them before every start, in the place of the program.
- **A program that ends by itself** although nothing in it is broken, such as the engine of K07 when its database is not there yet, says so in its description, with the reason. Whoever runs it starts it again whenever it ends, and reports every such start. For every other program, and for every unit of ours, an end is a fault that has to be seen: nobody hides it by starting them again.
- An installation is created from `values.yaml` + a profile + a site + the customer's values.
- **The descriptions are in the package as files**, in `descriptions/` with the paths that they have in the repository: every `unit.json` with the files beside it, the contracts in the form that the units embed, and the shipped rules of K03. The installer (part 5) and whoever runs the units read the same files. They are signed with the package.
- Data stores run via operators (e.g. CloudNativePG for PostgreSQL). Which data store each component uses is set by the LLDs of K09, K12 and K13. K18 requires: containers, encryption with `<component>.data`, backup per 6.2.
- **Event transport (ADR-0036):** NATS with JetStream as a sub-chart; one server in `small`, three nodes with stream replication 3 in `standard`. mTLS only with K22 certificates (TLS 1.3, `X25519MLKEM768`); each SPIFFE ID maps to a NATS user that may publish only under `mycelvion.<kNN>.>` and subscribe only to the subjects its contracts consume. The readiness check verifies the mapping and that an unknown certificate is refused.

### 5.2 Build pipeline (at INIDIN OÜ)

1. Reproducible build per component; base images without a shell (distroless) where possible.
2. **SBOM** per image (CycloneDX) and provenance (SLSA provenance).
3. **Licence check** against the allow list from ADR-0011; a violation fails the build. Code adopted from our own projects is listed with origin and commit in `NOTICE` (ADR-0016).
4. Signing of images, chart, SBOM and provenance with cosign. The signing key lives in an HSM or Sigillarch at INIDIN OÜ, not in CI.
5. Storage in INIDIN OÜ's OCI registry in the EU. Customers can mirror into their own registry.

### 5.3 Offline package

A signed archive with chart, descriptions of the units (5.1), all images, SBOMs, signatures, the cosign verification key and verification instructions. For installations without internet; updates arrive the same way. Time stamps for K13 are then added later (ADR-0006).

### 5.4 Deployment site A: Azure

- **Variant A1:** offered as a Kubernetes application in Azure Marketplace on the customer's AKS. The deployment installs Flux and the chart with profile `standard` and site `a-azure`.
- **Variant A2:** for small customers, a template (Bicep) that creates a VM with k3s and installs the chart with profile `small`.
- Access to Key Vault via Workload Identity, without stored secrets.
- Whether we operate as a Managed Application or the customer operates themselves is a contractual question; the package supports both.

### 5.5 Readiness check

A person starts `mycelvion-installer readiness`. It goes through the items of the [installation guide](../../operations/installation.md) and says for each one whether something is missing, where, and why. It repairs nothing, changes no configuration and does not know what runs the units: it asks the units, the database and the event transport over their contracts.

- **Results.** `pass`: everything that belongs to the item was seen and is right. `fail`: something is wrong or missing. `unknown`: nothing wrong was seen, but not everything could be looked at. The worst finding is the result of an item, the worst item that of the report. What the check cannot see never counts as passed.
- **Report.** Every item with its findings, in plain words and with the exact cause: as text for people and as a document ([`k18.readiness.v1`](../../../contracts/k18-readiness.schema.yaml)).
- **Where the installation answers** is in a document that whoever runs the units makes from their descriptions (5.1): [`k18.installation.v1`](../../../contracts/k18-installation.schema.yaml). They also open the way to all units for the time of the check; no unit has such a way (6.3).
- **Identity.** The program has a certificate of its own with the name `k18-installer` (K22 LLD 3), and no other rights: no access token, no purpose in the key service, no user of the database or of the event transport.
- **What to do.** An item that has not passed says what somebody has to do, and in which steps of the guide. CI compares the items and their steps with the guide, so no step by hand is left out of the report.
- **People** confirm what no program sees: R-12 to R-14, R-17 and R-18. What they say about it is in the report; the evidence chain gets only the numbers of these items.
- **Evidence.** Two entries `k18.readiness` in one run. The first one comes before everything else and shows that K13 takes entries; the second one has the results and the hash of the report. When K13 does not take one of them, `chain` fails and the report says so.
- **When.** After the installation, after every change at the IdP or in Microsoft 365, and before each update of an installation in the channel `fast`.

| Item | What the check looks at |
|---|---|
| R-01 | Every address of every unit: the unit proves its name with a valid certificate, and it is ready (5.6) |
| R-02 | K18 serves all purposes. The signatures of a checkpoint made during the check are valid, so the key store has just signed |
| R-03 | The database proves its name and lets nobody in without a password; the object storage can be written |
| R-04 | The public address shows a certificate for its name from an authority that counts for this installation, valid for at least 30 more days |
| R-06 | The checkpoint with the last time stamp. The stamp must be valid with one of the certificates that the person has taken from the trusted list of the EU |
| R-08, R-09 | What K02 says about its connection to the IdP and about the groups there |
| `chain` | The first entry of the check is in the tree of a new checkpoint with valid signatures; K13 signs without delay, and no gap in the time stamps is open |
| `events` | The event transport proves its name, and refuses a stranger as well as a certificate without rights there, such as the one of the check; every unit has the rights of its contracts and no others (5.1) |
| Others | What the guide says |

### 5.6 Health of a unit

Every unit answers one question of other components itself: can you do your work, since when, and if not, for whom do you wait ([`k18.unit-health.v1`](../../../contracts/k18-unit-health.openapi.yaml))? The frame of the units answers, so no component has code for it; for a program that is not ours, its companion does.

- **Ready** is a unit that has started and lacks nothing it needs: a current certificate and revocation list (K22), the halt state (K14), the cut-off list of tokens (K02), its database, and what its component adds. It looks at all of this every ten seconds and whenever somebody asks.
- **At its start** a unit waits for whom it needs, however long that takes. So the units can start in any order, also all at once after a loss of power, and nobody has to start one again because another came later. Only a refusal ends the start, such as a wrong certificate or a setting that is missing.
- **For whom it waits:** the name of each missing component and the code with which the unit answers its own callers meanwhile, no addresses and no texts of errors. A reason of its own, such as a program behind it that does not answer, names nobody. The whole reason is in the log of the unit and in the health report on its machine.
- **At any time:** a unit answers as soon as it has its certificate, also while it starts, during a halt and without the trust kernel, because then somebody wants to know. Until its component is there, everything else gets `unavailable.starting`; the callers report that to K15, not the unit.
- **Who may ask:** the readiness check (5.5) and K15. Everyone else gets `forbidden.edge`. That is in the log and raises an alert, but it is no entry in the evidence chain: the answer must not depend on K13.
- **K22** does not have the operation. Whoever has got a certificate has seen that it works.

---

## 6. Operations

### 6.1 Updates

| Step | Setting |
|---|---|
| Channels | `stable` (default, every 2 weeks) and `fast` (weekly); security fixes immediately in both |
| Source | Flux `OCIRepository` with cosign signature verification against INIDIN OÜ's verification key; unsigned charts are never applied |
| Before | Backup (6.2) and check that all contracts of the new version satisfy the n-1 rule. Then, with the new package: `mycelvion-installer audiences` for the configuration of K02 (part 5, 3); a new credential for `k18-setup`, `mycelvion-installer transport`, its file through the review and to the event transport with the signal `HUP`, `mycelvion-installer prepare` (part 5; [installation guide](../../operations/installation.md), 4) |
| Databases | Only "expand, then contract": version n adds, version n+1 at the earliest removes. So n-1 keeps running on the new schema. |
| Rollout | Component by component; health checks: readiness, error rate, contract probes, no gap in the K13 chain. Until the last unit of version n-1 is gone, the event transport has the rights of both versions (part 5, 2) and K02 the list of tokens of both (part 5, 3) |
| Rollback | Automatic by Flux if a health check fails for 10 minutes. The event transport and K02 need their old files again (part 5, 2 and 3). Exception: the update of K14 to the halts with revisions is never rolled back, because the version before cannot read the new log and everything would halt (K14 LLD 3.8) |
| Proof | Every update and rollback as a `k18.update.*` event in K13 |
| Customer controls | Maintenance window, channel, deferral up to 30 days (security fixes up to 7 days) |

**One release after another.** An update goes from a release to the next one only. An installation that is several releases behind goes through each of them in order, and the package refuses a jump: version n+1 may remove what n-1 still uses, in the databases as well as among the entries that K13 takes. Before each step the entries that wait for K13 have been sent.

**The order of the components does not matter**, neither for the update nor for a rollback, also of a single component. K13 takes the entries of the release before, of its own and of the next one ([K13 LLD 2.2](../K13-evidence-chain/lld.md)), and a caller that meets an older provider waits ([interface catalogue 2](../../02-interface-catalog.md)).

**The exception** is a release that brings a new version of an entry and writes it at once, because the change cannot wait. The release says so. Then K13 is updated first, and the others follow when its health checks are through. K13 is not rolled back alone: the whole release goes back, and K13 last. A type whose entries somebody reads cannot come in this way, because the older readers would stop at the new entries after that (K13 LLD 2.2). Whatever carries out the update has to be able to do that; without it there is no such release.

K13 takes the entries of three releases, and CI compares the catalogue with that of the last one, which it finds by its tag (K13 LLD 2.2). After a release `tools/contracts/released.py --release` names it in the file of released versions. Until that is merged CI fails, on purpose. Neither the check of the jump nor the order of the exception is built (K13 LLD 10, L13-14). There is no release yet, so no installation is affected.

### 6.2 Backup and restore

- Velero backs up the Kubernetes objects; each data store additionally backs up with its own method (e.g. CloudNativePG with continuous backup). All backups are encrypted with `k18.backup`.
- Default: daily full, continuous for databases, retention 30 days. Restore targets: data loss at most 15 minutes, duration at most 4 hours.
- The facade tracks for each key which backups still contain it. This yields `backup_free_from` (4.8).
- **The database and the key store of K18 are always put back together,** from the same time. The comparison in step 1 looks at the table of keys: when only the key store is an older one, a destroyed key can be in it again, and nobody destroys it.
- **The order of a backup:** all databases, that of `k13-acceptor` last, then the key store and the volume of the log of `k13-acceptor`. A log ahead of the index is filled in; an index ahead of the log looks like a loss (K13 LLD 6.1).
- **After every restore**, before any crossing reopens. The steps for operators, in one order, are in [Restore from a backup](../../operations/restore.md):
  1. The facade reapplies the destruction list from K13. Keys destroyed after the backup are locked immediately and destroyed again (I-09):
     - **Every instance compares** its table of keys with the entries `k18.key.destroyed` and `k18.key.locked`, over all epochs (K13 LLD 5.1): at its start, and then every minute. It begins an hour before the last comparison that the database knows. That time is one of the clock of the database and goes back together with it, so nothing is left out. The locks and the sections of the journal have such times of their own, because a version from before them moves only the first one: after an update all of them are read. A time that has not come yet counts for nothing, and everything is read. Until the first comparison has succeeded, rings and purposes that sign (4.3, item 6) answer `k18.halted.evidence`; so they do again when a comparison fails after the database was put back. Any other failure of an instance that has compared before is only a notice. **Keys that do not wait for the comparison are rotated meanwhile**, because K13 can need a new `k13.checkpoint` before it answers at all.
     - **A restart is no restore.** The database also has the time at which an instance whose keys all work has used it last, renewed at least every minute; a backup has the time from before it was made. When K13 does not answer at the start or is halted, that time is at most five minutes ago and has come already, and nothing that K18 has found is left to destroy or to lock, all keys work. **No ring is created meanwhile** (`k18.halted.evidence`): the chain can call the number ended that the ring would get, and the next comparison would destroy it together with new data. The health report says that the keys are not compared yet, and K18 asks again every 5 s. A refusal of K13, and an entry that cannot be used, are answers: they take this permission back. The holders of personal data have no such rule yet: a gate of theirs opens only when K17 has answered (K17 LLD 3.6). The rule leaves one case open: with a backup younger than five minutes, or with a clock of the database that is behind by the age of the backup, and K13 away, a key destroyed or locked since then works until K13 answers, for at most 15 minutes: then nothing works without K13 (4.6).
     - **What counts as an order:** only an entry that the unit `k18` has written itself (both types are exact, K13 LLD 2.2), and only about what K18 destroys by its rules: a ring, a version of the key of a ring, or a replaced version of a purpose with `keep_days`. An entry about a lock counts only for a signing key. Whoever has the certificate of another unit of K18 must not have a key destroyed or locked with it: K13 refuses its entry, and the reader of `rust-trust` looks again. Anything else stops the comparison, and nothing follows from it. It is an answer of K13 and never its silence, so it also closes what was assumed after a restart. No setting skips an entry, because whoever can change it could have a true one skipped, too, and a restore would bring the key back; a new version of the program has to know the one entry (L18-9). K18 keeps nothing of such an entry in its database, so that version goes on at once.
     - **What is there again** gets a new destruction, with the reason of the first one and its certificate as `request`. Nobody asks for legal holds again. When the data of a ring has ended, that is every version up to the number in the entry (`until`, 4.8), also one that no certificate names. The new destruction takes this number over and never one of its own time: a higher version is a ring that somebody has made since, and it lives. The list keeps such an end also when the database has nothing of the ring, because the next backup can bring it. A version of K18 that does not know such ends yet passes over them: when it compares after a restore, they are not read again after the next update, and somebody has to have the ring destroyed once more. The versions are locked at once, also during the halt of the restore. A wrapping key that was destroyed for `compromise` stays locked, and a person decides (4.8), unless its whole ring was destroyed later to end the data. The list keeps everything that K13 says about a version, and such an end counts more than the rest, also when it came after another restore. All versions that fall under one certificate get one order; a version that the list learns of later gets an order with a `request` of its own. The store destroys them after that halt, because nothing is destroyed during one (4.3). The new certificate has a `backup_free_from` of its own: that of the first one was right only until the restore.
     - **Numbers are not used again.** They come from the time (4.7), so a new version has none that a lost one had, also when neither the database nor the chain knows that there was one. When only the database is an older one, the key store still has the lost version, and nobody uses it (L18-12).
     - **A destruction that the backup has only begun** is done again under its own certificate, with the dates of the second time. K13 gets a second entry for it, so the certificate still ends with its proof.
     - **The journal:** the same comparison finds out which sections of it K13 has, and tells K13 what the database has lost of it (4.6).
     - **What the comparison cannot repeat:** a destruction that was not yet in K13 (a certificate without `evidence`), so its requester has to ask again, and gets another certificate also when the ring is gone with the restore; and one that the chain itself has lost (K13 LLD 6.1, step 7), which also holds for a lock. **Three signing purposes do not wait** for the comparison, so a locked key of theirs can sign until K13 answers: `k13.checkpoint` and `k18.journal`, because K13 needs them (K18 signs its certificates of destructions with the second one as well), and `k01.edge-tls`, because without it nobody reaches K01 and reads what is wrong. Whoever has stolen the edge key uses it without K18, so to refuse it hinders only K01; the comparison locks it all the same. The first two are also rotated meanwhile. The new version is not one that the chain calls locked, because its number comes from the time (4.7). An entry that does not say which keys it is about stops the comparison, unless the database has its certificate or an administrator has added what it means to the destruction list ([README](../../../services/k18-keys/README.md)).
     - **A key that is back is not called destroyed** before the store has destroyed it again. Until then it is locked (`k18.forbidden.state`), so its owner gives nothing up too early (4.10, K12 LLD 2.3).
     - **A ring that was created after the backup,** or a newer version of one, is gone with it, and K18 cannot tell it from one that never was: its owner gets `k18.invalid.not_found`. K12 then neither opens the personal store of this person nor begins a new one. An administrator first looks for a later backup of K18, database and key store together; only that brings the data back. If there is none, what the ring has sealed is lost for good: they delete the row of the person in `personal.store` in the database of K12, and the next entry begins a new store. K12 never does this by itself, because a later backup can still bring the ring back (L18-10). When the data of the person is to end, no backup does that: the order also ends a ring that K18 does not know (4.8). K13 creates a missing ring anew and goes on; what the lost one has sealed does not open any more.
  2. K19 revokes all open action tokens (HLD K19). K02 does not compare its database with the chain: sessions, delegations and suspensions that ended after the backup count again until people end them again ([K02 LLD part 4](../K02-identity/lld-sign-in.md), L02-19).
  3. K13 checks the chain for gaps and records the restore.
  4. Whoever puts a database back **starts every unit that works with it again, all instances of each**. Most units that run on do not see that their database is an older one, and nothing in this section stops them. The table below names those that see it, and what they do about it. K18, K13 and K02 come first, because steps 1 to 3 need them. Once K18 has compared its keys, no destroyed one opens anything, whatever has come back with the other databases. Personal data that was not sealed with such a key is still there. So K17 comes next, before the other holders of personal data: they ask it at their start what they have to erase again, and one that takes the gate for that answers nobody before K17 has answered (K17 LLD 3.6). The start of the others counts as done when no instance from before is left: some become ready only after the halt, because they have to write into the chain (K13 LLD 6.1), and until then they answer nothing. The table below says what is missing without the start.
  5. K14 lifts the halt only after these four steps, with an observation phase.
  6. People look at features, secrets and policy sets at once after that, because nobody can look at them or change them during a halt (part 2, 4.4; K03 LLD 3.1).
- **What units do only at a start** (step 4):

  | Unit | Without a new start after its database was put back |
  |---|---|
  | `k05-assistant` | Conversations that were deleted can be read again (K05 LLD 3.2) |
  | `k09-ingest`, `k09-retrieval` | Documents that were deleted are found again (K09 LLD 3.4) |
  | `k19-token` | The ledger is not compared with the chain, so a token that was used can count as unused. Only the announcement `k18.restore` makes it begin a new epoch while it runs (K19 LLD 6) |
  | `k11-action` | If the backup is older than the last change of its rules, guardians get older rules than those by which K11 decides (K11 LLD 3.2) |
  | `k21-reports` | If the backup is older than the last change of its configuration, the rules of before count (K21 LLD 2.1) |
  | `k12-experience` | If the backup is older than the first record of an area in a year, an instance goes on with a hash key that the database does not have any more, and another one makes a new key |
  | `k18-keys` | For up to a minute, until the next comparison, it uses keys that are destroyed. If the backup is older than the last update, keys that came with it are missing: the unit creates only those of purposes that have not worked since its start |
  | `k13-acceptor` | The log is not compared with the last checkpoint, and no new epoch can begin (K13 LLD 4.1, 6.1) |
  | `k07-temporal` | The engine is a program that is not ours and has parts of its database in memory. What it does with an older one while it runs is not tested |
  | Every holder of personal data that uses `libs/go-privacy` (K01, K02, K05, K09, K12, K16, K21) | It notices within a minute that its database was put back, and erases again. If the backup or the standby is not even a minute old, it does not notice; what was erased for a person since can then be read until it asks K17 again, which it does every hour (K17 LLD 3.6) |
  | Every other unit with a database | If the backup is older than the last update, tables or columns are missing: a unit brings its database to its own version only when it starts |

  K03, K17 (requests of people, legal holds) and K18 (keys, feature switches, secrets) also compare their databases with the chain every minute while they run. What K17 finds missing stands in its health report, and as long as a legal hold is among it nothing is erased (K17 LLD 3.6). The nodes of K14 are never put back from a backup (K14 LLD), and a guardian begins with an empty database (K20 LLD 2.5).
- Restore is drilled quarterly per installation: by us for site C, for A and B with a tool the customer can run.

### 6.3 Network

- Default in every namespace: all traffic denied (NetworkPolicy). Only what is listed in `network.yaml` is allowed: the ways from the descriptions of the units and, for a unit with `senders`, from its configuration (5.1).
- Ingress from outside only to K01 (and to the JWKS endpoint for target systems and guardians).
- Egress to the outside only for: K09 (sources), K10 (model providers), K11 (targets, stage 2), K13 (time-stamping service), K02 (IDM), K01 `k01-front` (external agents on an area's allow-list, K01 LLD part 2, 5; the operator's customer app backend and the domains of domain-bound agent keys, part 2, 3.1; stage 3), K01 `k01-voice` (call control API of the telephony provider of each configured voice line, K01 LLD part 3, 2; stage 4), K20 (each guardian only the one tool that it guards, K20-D5, stage 2; the operator's smarthost and SMS provider for one-time codes, ADR-0030, stage 3), Flux (registry). Per target as a list of host names via an egress proxy. The `k01-front` list is generated from the allow-list entries and the operator's app backend, and the `k01-voice` list from the line's adapter; neither accepts a host from an agent or a requester. Fetches of domain-bound agent keys use a separate path-pinned rule of the egress proxy: `k01-front` may GET only `https://<domain>/.well-known/mycelvion-agent-keys.json` for a domain that K09 returned from the CRM for the conversation's reference, port 443, no redirects, at most 64 KiB (K01 LLD part 2, 3.1; G-51).
- Internally: only mTLS with K22 certificates (4.9).

### 6.4 Observability

- OpenTelemetry Collector as part of the package; tracing, metrics and logs of all components.
- Logs contain no content and no real names; people only as pseudonyms. Evaluation per person is excluded (I-12); K15 aggregates.
- K18 metrics: signatures per purpose, facade latency (target: 95th percentile ≤ 20 ms excluding store latency), error rate per adapter, age of the oldest pending journal takeover, days until the next rotation per key.

### 6.5 Access by us

- For site A (if we operate) and C: access only on request, time-limited (default 4 hours), approved by the customer and recorded as an event in K13. No permanent access.
- Even then there is no access to content and the personal store (I-13, 4.5).

# K18 Keys, package and operations: low-level design, part 5: preparation of an installation

| | |
|---|---|
| **Status** | Draft |
| **Part 1** | [lld.md](lld.md) · **Part 2** [lld-features.md](lld-features.md) · **Part 3** [lld-secrets.md](lld-secrets.md) · **Part 4** [lld-operations.md](lld-operations.md) |
| **Decisions** | [ADR-0036](../../decisions/ADR-0036.md) (event transport), [ADR-0043](../../decisions/ADR-0043.md) (descriptions of the units) |
| **Contracts** | [`k18-unit.schema.yaml`](../../../contracts/k18-unit.schema.yaml), [`k18-installation.schema.yaml`](../../../contracts/k18-installation.schema.yaml) |

---

## 1. Preparation

A person starts `mycelvion-installer prepare` once K22 and the event transport run, and before the units start; again before every update. It makes what the descriptions of the units ask for (part 4, 5.1) and what no unit may make itself.

- **What it reads:** the descriptions from the package, and where the installation answers ([`k18.installation.v1`](../../../contracts/k18-installation.schema.yaml)). Everything comes from files that whoever runs the units gives it; it does not know what runs them.
- **Streams and consumers (ADR-0036):** one stream for each component that publishes, and for each subject that a unit follows a consumer that keeps its place. The operator can set how long events stay, how large a stream becomes, and how many servers keep it.
- **What it says for each of them:** `made`, `right` or `different`. What is different is named setting by setting and stays as it is, because a shorter retention or a smaller stream deletes events. A stream or a consumer that no unit of this release needs is `different`, too: it can be one of the release before, whose units still run during an update, or one that somebody has made by hand. A person decides. The installer never deletes anything.
- **Again and again:** it looks before it makes something, so a second start finds everything right. After an error it stops, names the cause and shows how far it came. It tries nothing a second time.
- **The credential** is good for one start. So the installer first asks whether the servers take a connection at all, and only then K22. What else can go wrong shows only with the certificate. With a file for it (`-state`) the next start goes on with the same one; without it the error says that a new credential is needed.
- **Identity:** a certificate with the name `k18-setup` (K22 LLD 3). The configuration of the event transport names it as the only one that may make streams. The readiness check has another name and no such right (part 4, 5.5).
- **Evidence:** none, because K13 cannot run before that. What it says is the record: the installation, the time, the version, the servers, and everything that was made or found. Whoever starts it keeps it.

---

## 2. Deviations

| Design | Code | Reason |
|---|---|---|
| The package has the descriptions of the units (part 4, 5.1) | There is no build of a package yet. The installer reads them from the sources of the release | Not built yet |

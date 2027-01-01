# k13-checkpoint

## Purpose

Signs the tree of the evidence chain while it grows, so that nobody can change or remove an entry afterwards without contradicting a checkpoint ([K13 LLD](../../docs/components/K13-evidence-chain/lld.md) 4.1). It believes neither the log nor its own register: a tree is signed only after a proof that it contains the last one that was signed, and that one counts only with its signatures.

Every 15 minutes it gets a time stamp for the last checkpoint from an authority outside of the installation, so that not only our own keys say when a checkpoint existed (LLD 4.2). Checkpoints never wait for that. A time stamp that is missing for too long is a gap, and the evidence chain says so.

| Package | Task |
|---|---|
| `src/domain/checkpoints` | When a tree is signed, what it is compared with before, what is known about it from outside, when a new epoch is taken, and what a contradiction leads to |
| `src/domain/stamps` | When a time stamp is asked for, and what is a gap |
| `src/adapters/acceptor` | Tree and proofs from `k13-acceptor`, and entries for it |
| `src/adapters/authorities` | Asks the time-stamping authorities (RFC 3161 over HTTP) |
| `src/adapters/vault` | The keys for checkpoints in K18 |
| `src/adapters/register` | What was signed, its time stamps and the gaps, in PostgreSQL |
| `src/api` | The operations of the contract |

The notes and the time stamps themselves are written and checked by [go-checkpoint](../../libs/go-checkpoint/README.md), which `k13-verifier` uses as well.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k13.checkpoints.v1` | 0.5 | provided |
| `k13.configuration.v1` | 0.2 | read at the start |
| `k13.evidence.v1` | 0.11 | called: `treeHead`, `consistencyProof`, for the beginning of an epoch `getEntry` and `inclusionProof`, and `writeEntry` for `k13.timestamp`, `system.timestamp.gap`, `system.checkpoint_key` and refused calls |
| `k13.events.v1` | 0.5 | published: `k13.checkpoint.created`, `k13.timestamp.received` and `k13.halted` |
| `k18.key-service.v1` | – | called through [go-trust](../../libs/go-trust/README.md) to sign with the purpose `k13.checkpoint`, and after a halt of its key for the locked keys and the confirmation of signatures |
| RFC 3161 | – | called: the time-stamping authorities that the operator has chosen |

## Run locally

The unit runs in a container with the other units of an installation. It needs K22, a PostgreSQL database of its own and a configuration. It starts and answers without `k13-acceptor`, K18 and the event transport, and signs as soon as the first two answer. It works without an authority for time stamps, but says so. [`tests/configuration.json`](tests/configuration.json) is what the test installation gives it.

## Test

`go test ./...` in this directory. The tests of the register and of the whole unit start PostgreSQL and NATS in containers and need Docker. The tests of the signer run it with a clock of their own over a real tree and change the log, the register or both. Time stamps come from an authority that exists only in the tests.

## Configuration

Besides the settings of every unit ([go-service](../../libs/go-service/README.md)), of its database ([go-store](../../libs/go-store/README.md)) and of the event transport ([go-events](../../libs/go-events/README.md)), with the prefix `MYCELVION_K13_`:

| Variable | Default | Meaning |
|---|---|---|
| `MYCELVION_K13_K13_ADDRESS` | – | Address of `k13-acceptor` |
| `MYCELVION_K13_K18_ADDRESS` | – | Address of K18 |
| `MYCELVION_K13_CONFIGURATION_FILE` | – | File with the configuration of the installation |

The configuration is a JSON document of the contract [`k13.configuration.v1`](../../contracts/k13-configuration.schema.yaml). It says where time stamps come from and, after a restore, what is known from outside. It holds no secret. `{}` is an installation without time stamps:

```json
{
  "time_stamps": {
    "authorities": [{ "address": "http://stamps.example.org/tsa" }],
    "certificates": "-----BEGIN CERTIFICATE-----\n...\n-----END CERTIFICATE-----\n",
    "interval_minutes": 15
  }
}
```

| Part | Meaning |
|---|---|
| `authorities` | One time-stamping service or two. The second one is asked when the first one gave no time stamp. The host name is the name of the provider in the evidence chain. With `https` the service also needs a `trust_anchor`: the certificates of those whose word counts for its TLS certificate |
| `certificates` | The certificates that count for time stamps, from the EU trusted list: those of the services or of who certifies them |
| `interval_minutes` | Time between two time stamps, 5 to 60 minutes; without it 15 |

After a restore the document also has `known_checkpoints`, a list with one checkpoint or two that were kept outside (see Operations). Each is the answer of the unit as it was.

Others reach this unit through a setting `K13_CHECKPOINT_ADDRESS` of their own; the name in its certificate is `k13-checkpoint`.

## Operations

The unit is ready when its database answers. It looks at the tree every 5 seconds and signs one that has grown when the last checkpoint is a minute old or 10,000 entries are new. A look that takes longer than 8 seconds has failed; the next one starts from the beginning.

How the signing goes is in `health` of the contract, and as a notice in the readiness report when it does not go on:

| State | What happened | What to do |
|---|---|---|
| `ready` | Every tree that has grown gets its checkpoint | Nothing |
| `delayed` | `k13-acceptor`, K18 or the database did not answer, K18 is still locking the key of the last checkpoint, or a checkpoint from outside does not count | Look at the one the notice names. Entries are still taken; signing goes on by itself |
| `halted` | The tree does not contain the last checkpoint, that checkpoint was changed, a new epoch says less about a loss than was signed, or nobody knows who has signed the last checkpoint (`checkpoint_key`, see below) | An incident. K14 has stopped the installation. Keep volume, databases and logs as they are and find out what was changed; after a restore follow LLD 6.1 |

A halt ends by itself only when the comparison is right again, for example after the right volume was put back. Nobody can acknowledge it away.

**After a halt of the key `k13.checkpoint`** in K14, K18 locks this key for good and makes a new one (K18 LLD 4.7). The unit then asks K18 whether it has signed the last checkpoint, and goes on with the new key (LLD 4.1). For some seconds it may be `delayed`. The log has the warning `K18 has confirmed the last checkpoint by a locked key, a new one goes on`, and the evidence chain the entry `system.checkpoint_key`. Nothing has to be done, and both units of K13 may be started at any time.

**`halted` with the reason `checkpoint_key`** says that K18 has no record of the last checkpoint, and that its key is locked or unknown. `k13-acceptor` halts for the same reason when it starts. There are two explanations, and the unit cannot tell them apart:

- **K18 is older than the checkpoint**, after a restore of its database or when a standby took over that did not have everything yet. Put a newer state of it back, with the storage of its key store from the same backup. As soon as K18 finds the signatures, everything goes on by itself.
- **Somebody else has signed the checkpoint** and written it into the register. This is an incident. Compare it with the checkpoints that were kept outside, and with the last time stamp.

Delete nothing from the register. A database without checkpoints would only hide that the log is not compared with anything. What is possible when there is no newer state of K18:

| | No entries are lost | Entries are lost as well |
|---|---|---|
| **The key is locked**, and K18 has no record | K13 stays halted | A new epoch can begin (LLD 6.1). The log has the error `a new epoch has begun after a checkpoint by a locked key that K18 has no record of`, and the evidence chain the entry `system.checkpoint_key` with `confirmed: false`. The readiness report of `k13-acceptor` says so as long as the epoch waits for the two people |
| **K18 does not know the key at all** | K13 stays halted | K13 stays halted, and no epoch begins (LLD, L13-15). There is no setting against it |

**Keep checkpoints outside of the installation.** After log and register came back from the same backup, they fit together, and nothing inside shows which entries are lost. So fetch these two answers regularly, for example every hour, and keep the last ones where neither the administrators nor the backup of the installation can change them. No certificate is needed for that:

- `GET /v1/checkpoints/latest`
- `GET /v1/checkpoints/latest?stamped=true`, the last checkpoint with a time stamp, which others believe too

After a restore write them into `known_checkpoints` of the configuration before the unit starts. It checks their signatures with the keys of K18 and adds them to its register. Until that is done it answers questions for checkpoints with `k13.halted.provider`, so `k13-acceptor` waits. If the log does not contain them, K13 halts, and LLD 6.1 says how to go on. If it does, nothing is lost and everything goes on by itself. Afterwards the two may stay in the document or be taken out.

**A new epoch** begins in `k13-acceptor` when a restore has lost entries (LLD 6.1). There is nothing to do here: the unit reads the first entry of the new tree, compares what it says is lost with its register, and signs the tree that came back and the new one in one step. Its log has the warning `a new epoch has begun`, with the number of lost entries. The checkpoints about lost entries stay in the register, because others may hold them too. All checkpoints of an epoch can be read from its end with `GET /v1/checkpoints/latest?epoch=1&within=<size>`: the next answer is that for a size one smaller than the last one. An epoch that says less than the register knows is not signed, and K13 halts; only a time stamp from the last hour before it may be missing. An epoch may say more. Then the log has a warning: `entries are lost that no checkpoint in the register is about` when the acceptor still knew of them, or when the register is older than what was kept outside, and `the register does not have the time stamp that the new epoch names`.

An event that could not be sent is not sent later. K14 hears of a halt again every 5 seconds.

Notices in the readiness report about time stamps:

| Notice | What happened | What to do |
|---|---|---|
| `time stamps` | No authority is set, or the last question brought no time stamp. The notice has the answer of each authority | Look at the authority, at the way to it, and at the certificates in the configuration. The unit asks again every minute |
| `entries` | `k13-acceptor` does not take the entries about time stamps | Look at `k13-acceptor`. They wait in the database and are sent as soon as it takes them |

In normal operation there are 96 time stamps a day, because the entry about each one is a new entry in the tree. For the same reason the latest checkpoint mostly has none; `health` names the one with the last time stamp, and `getCheckpoint` returns it with the token. `health` also says since when a gap is open. A warning in the log says when the clock of an authority and ours are more than a minute apart.

The register has one row for each checkpoint, at most half a million a year with 5 KB each, and one for each time stamp, about 35,000 a year with 8 KB each. Nothing is deleted. Back up this database apart from that of the acceptor: whoever restores both together loses the comparison between them. Two instances may run at the same time, for example during an update; the register takes only one successor of each checkpoint.

## Security notes

- A checkpoint from the configuration counts only with both signatures by keys that K18 publishes. Whoever can change the configuration can hide a loss by leaving it out, but cannot make one up.
- Checkpoints hold only hashes, so everybody may read them without a certificate.
- The private keys never leave K18. The unit checks both signatures against the keys K18 publishes before it keeps a note.
- Whoever can change the log and this database, but has no key of K18, is found at the next checkpoint at the latest. Whoever can use the keys as well is found only from outside, through time stamps and the witness.
- With an empty register the unit signs the tree as it is, and writes a warning to its log if the tree has 10,000 entries or more. A lost register looks like a new installation from inside; only checkpoints that were kept outside show the difference.
- What leaves the installation is a SHA-256 of a checkpoint and a random number. Authorities are asked over HTTP without TLS, because theirs is classical where they have one (LLD 11); with `https` only those answer whose TLS is post-quantum and leads to the trust anchor of the configuration. Whom the system trusts does not count. Somebody on the way can keep time stamps away, but cannot make one.
- A time stamp counts only with a certificate from the configuration, or one that was certified by such a certificate. Whether it was revoked is not asked, so take a provider out of the configuration when it leaves the EU trusted list.
- Refused calls are recorded as `system.refused` through the acceptor. If that fails, the caller gets a halt instead of the refusal.

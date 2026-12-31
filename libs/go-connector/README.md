# go-connector

## Purpose

What every connector worker of the knowledge layer does the same way ([K09 LLD, part 2](../../docs/components/K09-knowledge-layer/lld-connectors.md)): it keeps K09 in step with one source, whatever that source is. A connector adds an adapter for its standard and a few lines of `main`. Owner: K09. Consumers: the workers `k09-connector-…`. No other component uses it.

| Package | What it does |
|---|---|
| `connector` | What an adapter has to answer: changes, content, and who may read an item |
| `syncs` | The timetable, the comparison with K09, and the reaction to every failure |
| `keeper` | K09 behind `k09.ingest.v1` |
| `worker` | The unit around an adapter: settings, `k09.connector.v1`, health, measurements |
| `connectortest` | A stand-in for K09, a source in memory, and the tests that every connector passes; for tests only |

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k09.connector.v1` | 0.6 | provided: `startSync` and `health`; the other operations answer `k09.unavailable.not_built` |
| `k09.ingest.v1` | 0.8 | called: the source of the worker, items, rights, deletions, state of the syncs |
| `k09.errors.v1` | 0.2 | errors |

The unit also needs what every unit does ([go-trust](../go-trust/README.md)): halts from K14, evidence for refusals from K13, and the issuer of K02.

## Run locally

Not a program.

## Test

Runs in CI: `tools/ci/check-go.sh libs/go-connector`. The tests of `syncs` run in virtual time, those of `connectortest` with real connections between the units.

A connector calls `connectortest.Check` with a simulation of its source. That runs the tests which hold for all of them: what is new, changed and gone; a restart; K09 away; the source away or stopped; and the contract.

## Configuration

Settings that every connector has besides those of [go-service](../go-service/README.md):

| Variable | Default | Meaning |
|---|---|---|
| `MYCELVION_K09_CONNECTOR` | the name of the program | Workload name of the deployment, `k09-connector-<name>`. It is in the certificate, and the source names it as its connector |
| `MYCELVION_K09_K09_INGEST_ADDRESS` | – | Address of `k09-ingest` |
| `MYCELVION_K09_SYNC_INTERVAL` | `15m` | Time between two syncs, 1 second to 24 hours |
| `MYCELVION_K09_FULL_SYNC_INTERVAL` | `168h` | Time after which the whole source is compared again, 1 hour to 90 days |
| `MYCELVION_K09_ITEMS_AT_A_TIME` | 4 | How many items are worked on at a time, 1 to 32 |
| `MYCELVION_K09_ITEM_MB` | 32 | Largest item in megabytes, 1 to 60. It must not be above the same setting of `k09-ingest` |

## Operations

- **Health.** The notice `source` says why the source is not in step: nobody has set up a source for this name, the source has another standard, it is away, or K09 takes nothing. The unit stays ready, because only an administrator or the other side can change that.
- **Measurements.** `mycelvion.k09.items` counts items by `outcome` (`delivered`, `confirmed`, `deleted`, `left_out`); `mycelvion.k09.sync.lag` is how many seconds ago the last sync began that came to its end. An alarm belongs on the lag: when it is above the time that rights may age, K09 releases nothing of the source any more.
- **Log.** `sync begins` and `sync ended` with kind, number of items and items left out; `item left out` with the error code and the hash of the item's ID; `source is not in step` and `k09 takes nothing at the moment` once per fault. To find the item behind a hash, compare it with the SHA-256 of the IDs in the source.
- **Memory.** `MYCELVION_K09_ITEMS_AT_A_TIME` times the largest item, twice, and about 200 bytes for every item of the source during a full sync.

## Security notes

- The worker calls K09 with its certificate and no token. K09 lets it deliver only for the source that names this workload.
- Readers reach K09 before the content does, and rights that cannot be read are reported as unknown, so nobody reads an item by rights that are gone.
- The log has no names and no content of items. Errors of an adapter go to the log, so an adapter must not put names into them.
- A worker never holds more of an item than K09 takes, whatever the source says about its size.

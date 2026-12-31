# k07-temporal

## Purpose

The engine of K07: keeps the state of every run, its timers and the signals it waits for, and hands the next piece of work to `k07-workflow` ([K07 LLD](../../docs/components/K07-workflows-apps/lld.md) 1 and 7). It knows nothing about definitions, people or rights.

This is a program that is not ours: [Temporal](https://github.com/temporalio/temporal), licence MIT. `unit.json` says how it runs, `files/server.yaml` what it does, and `files/dynamic.yaml` what it can change while it runs. The companion ([k18-companion](../k18-companion/README.md)) stands before it with the certificate `k07-temporal`; only `k07` may use it.

## How it runs

All services of Temporal (frontend, history, matching, worker) run in one process and find each other in their container. Two of its interfaces for gRPC can be reached:

| Path | Port | What for |
|---|---|---|
| `/temporal.api.workflowservice.v1.WorkflowService` | 7233 | Workflows, for `k07-workflow` |
| `/grpc.health.v1.Health` | 7233 | The question of the client whether the engine works |

Everything else goes to the port of the HTTP interface (7243), which has the same calls for workflows and a few for operators. The companion asks there for the state of the engine. The interface for administrators has no way in: whoever operates Mycelvion does not operate Temporal.

It reports only warnings and errors. A few lines `shard status unknown` at the start are normal: a part asked before another one was there.

`numHistoryShards` can never be changed for an installation that has run once. 64 is enough for several hundred steps a second.

## When it ends by itself

At its start it looks once whether its tables have the right version. When the companion is not there yet or has no database, for example after everything has lost its power, it ends with code 1, and it has no setting to wait. So `unit.json` says in `start_again` that whoever runs it starts it again whenever it ends, and reports that. Until it answers, its companion is not ready, and K07 waits.

## Its database

It has a database of its own and reaches it through its companion, without a password (K18 LLD 5.1). It uses two, `temporal` and `temporal_visibility`, which are two schemas in there. The commands under `prepares` make the tables and bring them to the version of the program before every start; when nothing has changed they change nothing.

## Before a new version

1. Read the release notes of the server for changes to its configuration, its tables, and the order of versions: Temporal goes up one minor version at a time.
2. Set version and digest of both images in `unit.json`, which must have the same version.
3. The platform run in CI makes the tables from nothing and starts the engine. An update with runs in the database has to be tried by hand as long as no release of Mycelvion exists.

## Security notes

- The engine has no sign-in of its own (`--allow-no-auth`): the companion lets in only the certificate of K07.
- What a run works with is encrypted by `k07-workflow` before it gets here. The names of runs and steps, times and states are readable.
- The program runs without root and without privileges, with a file system it cannot write to, and has no way out of the installation. It does not ask whether there is a newer version.

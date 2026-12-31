# k15-dashboards

## Purpose

Shows people what the stores of K15 hold ([K15 LLD](../../docs/components/K15-observability-quality/lld.md) 1): whether the platform works, how long it takes, and what a run has done in all components.

This is a program that is not ours: [Grafana](https://github.com/grafana/grafana), licence AGPL-3.0, unchanged. `unit.json` says how it runs, `files/grafana.ini` what it may do. The image without a shell (`distroless`) is used: in it is the program with its plugins and nothing else that could be started. The companion ([k18-companion](../k18-companion/README.md)) stands before it with the certificate `k15-dashboards` and passes its questions on to the stores.

**People cannot open it yet.** They come in through K01, which the description names as a consumer, but K01 has no way for it so far (K15 LLD 7, L15-4).

## Dashboards

| Dashboard | Question |
|---|---|
| `overview` | Does the platform work, and what does not? Alerts, halts, requests, errors, budgets, certificates, and what was unusual |
| `unit` | How is one unit? Its state, its requests and calls with their errors, its events, its warnings in the log |
| `run` | What has a run caused, and where did it fail first? Log lines of all units, traces and their steps |
| `times` | How long does the platform take, compared with the targets in the designs? |
| `quality` | How good are the answers to the test sets, compared with the pilot targets? |

Each is a file in `files/dashboards/`. Grafana reads them at its start, and nobody can save a change there: a change is a change of the file. `tools/check_contracts.py` lets a panel use only what [`k15.telemetry.v1`](../../contracts/k15-telemetry.yaml) says is measured, so no person can become a dimension of a panel. The platform run in CI asks every question of every panel.

## Operations

- **State.** Grafana keeps nothing. What it writes is in memory and gone after a restart.
- **Questions of one's own.** Whoever opens a dashboard can ask the stores more under "Explore", and saves nothing.
- **Backup.** None.

## Before a new version

1. Read the notes on breaking changes, above all to the form of dashboards, to provisioning, and to access without a sign-in.
2. Set version and digest in `unit.json`.
3. The platform run in CI opens every dashboard and asks its questions. How it looks, a person has to check.

## Security notes

- Everyone who gets here is a viewer without a name, and can read all three stores. They hold no content and no person (K15 LLD 2), but the steps of single runs, and a run is the doing of one person. So K01 must keep the review role of K17 away from the dashboard `run` and from "Explore": it may see only counts of at least five people (K15-D4).
- The dashboard `quality` shows the test sets of all areas, by name and with their numbers. The questions that went wrong are only at `k15-quality-runner`, which shows them to people of the area (K15 LLD 4.4).
- There is no administrator, no password, no way to install a plugin and no way outside. Of the data sources that come with the image, only the three we need run. Grafana keeps no secret, so its key for secrets is the one of its makers.

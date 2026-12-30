# k14-halt

## Purpose

The kill switch of the installation: it takes orders to halt and to release, keeps the halts in force on several nodes and gives every component the current state. Design: [HLD](../../docs/components/K14-kill-switch/hld.md), [LLD](../../docs/components/K14-kill-switch/lld.md).

The unit is being built. It has its rules so far (`src/domain/halts`): what a halt is, who has to agree, when it ends, and what every change leaves for the evidence chain and for other components.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k14.halt.v1` | 0.4 | the form of a halt and of the state |
| `k14.events.v1` | 0.2 | the form of the events |
| `k13.event-types.v1` | 0.35 | the fields of the entries `k14.halt` and `k14.release` |

## Run locally

Not yet.

## Test

`go test ./...` in this directory; no containers. Every command of a test goes to a node that has been running all the time and to one that was restored from a snapshot; both must have the same book afterwards.

## Configuration

None yet.

## Operations

None yet.

## Security notes

- The texts of people stay in the book. The evidence chain gets their hashes, components get neither texts nor people.
- The rules ask for no time, no chance and no other component, so that every node comes to the same result.

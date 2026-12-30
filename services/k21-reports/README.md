# k21-reports

## Purpose

Collects reports and findings, opens incidents and has their consequences carried out. Design: [HLD](../../docs/components/K21-reporting-system/hld.md), [LLD](../../docs/components/K21-reporting-system/lld.md).

The rules are built: those of the configuration come into force with their proof, and people read them and propose others. No signals come in yet, so nothing follows from the rules. Every other operation answers `k21.unavailable.not_built`.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k21.incidents.v1` | 0.3 | provided |
| `k21.report.v1` | 0.2 | published |
| `k21.configuration.v1` | 0.1 | read at the start |
| `k02.identity.v1`, `k03.decision.v1`, `k13.evidence.v1`, `k14.halt.v1`, `k18.key-service.v1` | – | called through [go-trust](../../libs/go-trust/README.md) |

## Run locally

The unit runs in a container with the other units of an installation. It needs K22, K02, K03, K13, K14, a PostgreSQL database of its own and the event transport.

## Test

`go test ./...` in this directory, with Docker: the tests start PostgreSQL in a container. K02, K03, K13 and K14 are the stand-ins of [go-trust](../../libs/go-trust/README.md); K03 plays the rules that every installation starts with.

## Configuration

Besides the settings of every unit ([go-service](../../libs/go-service/README.md)), of the trust kernel ([go-trust](../../libs/go-trust/README.md)), of the database ([go-store](../../libs/go-store/README.md)) and of the event transport ([go-events](../../libs/go-events/README.md)), all with the prefix `MYCELVION_K21_`:

| Variable | Default | Meaning |
|---|---|---|
| `MYCELVION_K21_CONFIGURATION_FILE` | – | File with the configuration of the installation |

The configuration is a JSON document of the contract [`k21.configuration.v1`](../../contracts/k21-configuration.schema.yaml). It says what follows from which signals. The product brings a rule for every signal ([`product.json`](src/config/product.json)), so `{}` is enough to begin with. An installation writes only what it wants to have otherwise:

```json
{
  "obligations": { "acknowledge_hours": { "high": 4 } },
  "rules": [
    {
      "state": "active",
      "rule": {
        "id": "guardian-block-revalidate",
        "pattern": { "kind": "guardian_block", "threshold": 3, "window_hours": 24 },
        "severity": "high",
        "consequences": ["revalidate"]
      }
    }
  ]
}
```

This example lets a rule count that the product only lets watch: after three blocks in a day the agent has to pass its tests again. A rule with the ID of a product rule takes its place completely; any other ID adds a rule. The kinds of signals are in section 1 of the [LLD](../../docs/components/K21-reporting-system/lld.md).

| State | Effect |
|---|---|
| `active` | The rule sets the severity, and its consequences follow |
| `shadow` | Nothing follows; an incident says that the rule would have applied. New rules with `halt` or `revalidate` should begin like this |

A unit with a rule that can never work, such as a halt of a tool for signals that name no tool, does not start and says which rule it is.

The configuration of the unit that started last counts. Give all instances the same one.

## Operations

Health as in every unit. One log line per request, without content.

The notice `rules of the configuration` in the health report says that new or changed rules are not in force yet, and why: a rule counts only when the evidence chain has it. Until then the rules of before count, and the unit tries again every 5 seconds.

| What does not answer | What the unit does |
|---|---|
| K02, K03 | Requests answer `halted.provider` |
| K13 | No rule changes: `halted.evidence`, and the notice above |
| K14 | Requests answer `halted.halt_state`, and the unit is not ready |
| Database | Requests answer `halted.provider`, and the unit is not ready |

## Security notes

- A call needs the certificate of a consumer of the contract, and the token of the person or agent behind it where the contract says so.
- K03 decides who reads the rules (`incident.read`) and who proposes one (`incident.manage`). A proposal only watches; it counts when the operator has put it into the configuration.
- No rule and no version of a rule is in force without its entry in the evidence chain.

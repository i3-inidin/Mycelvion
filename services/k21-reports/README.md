# k21-reports

## Purpose

Collects reports and findings, opens incidents and has their consequences carried out. Design: [HLD](../../docs/components/K21-reporting-system/hld.md), [LLD](../../docs/components/K21-reporting-system/lld.md).

What is built:

- **Rules:** those of the configuration come into force with their proof, and people read them and propose others.
- **Signals:** the unit follows the events of K02, K05, K06, K09, K10, K11, K12, K13, K15 and K20, makes signals of them and groups them into incidents with their severity. Every incident is proven, and other components hear of it. A notification is handed to K01.
- **Responsibility:** K02 says who answers for an agent, K04 for a tool. When they do not answer, the incident opens all the same, operations is told, and the unit asks again.
- **Halts:** when a rule asks for one, K14 is ordered to halt the agent, the tool or the action type. The halt counts as done when K14 has answered. An order that K14 does not take is an incident of its own, and is repeated until K14 answers.
- **Incidents for people:** those who answer for an agent or a tool see its incidents, operations and auditors those of their area, and K03 decides about each. They acknowledge and close incidents. K08 reads the signals of an incident for a revalidation.
- **Reports:** everybody who is signed in reports the behaviour of an agent, a tool or a component of the platform. The report is a signal like the others, takes effect only with its proof, and the answer does not say whether the agent or tool exists.
- **Revalidation:** by rule, or because somebody who handles the incident asks for it, K04 is asked to block the agent until it has passed its tests again. The incident is `revalidating` when K04 has reported the block, and `acknowledged` when the agent runs again. If K04 does not report it in time, the revalidation has failed, which is an incident of its own. An agent that is not admitted, or that runs outside the platform and has no tests, is not blocked: the incident says so, and nothing else follows.
- **Obligations:** somebody has to acknowledge an incident, K11 has to find out how an execution ended, an agent needs a new responsible person, a passed revalidation has to be confirmed, an admission has to be renewed before its last day, and somebody has to decide whether a legal hold is still needed. Those who answer for it see until when. What nobody has done in time is an incident.
- **Data of people:** the unit is a holder of personal data. For a person who asks K17 for it, K21 hands over or erases their reports and notes and the incidents and obligations that they answer for. The incidents themselves stay.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k21.incidents.v1` | 0.6 | provided |
| `k21.report.v1` | 0.2 | published |
| `k21.configuration.v1` | 0.2 | read at the start |
| `k02.events.v1`, `k04.events.v1`, `k05.events.v1`, `k06.events.v1`, `k08.events.v1`, `k09.events.v1`, `k10.events.v1`, `k11.events.v1`, `k12.events.v1`, `k13.events.v1`, `k14.events.v1`, `k15.events.v1`, `k20.events.v1` | – | followed; the subjects are in [`unit.json`](unit.json) |
| `k04.registry.v1` | 0.11 | called for those who answer for a tool or another entry, and for the admission of an agent |
| `k14.halt.v1` | 0.7 | called to order halts, and followed |
| `k17.privacy.v1`, `k17.events.v1` | – | called and followed through [go-privacy](../../libs/go-privacy/README.md): requests of people, their confirmation, and legal holds with their reviews |
| `k02.identity.v1`, `k03.decision.v1`, `k13.evidence.v1`, `k18.key-service.v1` | – | called through [go-trust](../../libs/go-trust/README.md) |

## Run locally

The unit runs in a container with the other units of an installation. It needs K22, K02, K03, K13, K14, K17, a PostgreSQL database of its own and the event transport.

## Test

`go test ./...` in this directory, with Docker: the tests start PostgreSQL and NATS in containers. They speak as the components whose events the unit follows. K02, K03 and K13 are the stand-ins of [go-trust](../../libs/go-trust/README.md); K03 plays the rules that every installation starts with. K17 is the one of [go-privacy](../../libs/go-privacy/README.md). The tests themselves play K04, K14 and what K02 knows of agents.

## Configuration

Besides the settings of every unit ([go-service](../../libs/go-service/README.md)), of the trust kernel ([go-trust](../../libs/go-trust/README.md)), of the database ([go-store](../../libs/go-store/README.md)) and of the event transport ([go-events](../../libs/go-events/README.md)), all with the prefix `MYCELVION_K21_`:

| Variable | Default | Meaning |
|---|---|---|
| `MYCELVION_K21_CONFIGURATION_FILE` | – | File with the configuration of the installation |
| `MYCELVION_K21_K04_ADDRESS` | – | Address of the registry |
| `MYCELVION_K21_FACTS_ADDRESS` | `K02_ADDRESS` | Address of K02's directory, if the installation runs it apart |
| `MYCELVION_K21_K17_ADDRESS` | – | Address of K17, which has the requests of people and the legal holds |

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

`MYCELVION_K21_DATABASE_CONNECTIONS` has to be larger than nine: up to seven connections wait for K03, K13, K17 or the event transport, and signals and readers need others.

## Operations

Health as in every unit. One log line per request, without content.

| Notice in the health report | Meaning |
|---|---|
| `rules of the configuration` | New or changed rules are not in force yet, because the evidence chain does not have them. The rules of before count, and the unit tries again every 5 seconds. A new installation takes signals only when its first rules are in force; until then they wait at the event transport |
| `work that is due: owners` | K02 or K04 cannot say who answers for some incidents. Only operations was told of them; the unit asks again, at first after seconds and then every 5 minutes |
| `work that is due: halts` | K14 has not taken orders to halt something. **What should be halted still runs**, and there is a critical incident about it. The unit repeats the orders every few seconds for up to 24 hours. Halt it at K14 as soon as a node there answers |
| `work that is due: revalidations` | K02 does not say which entry of the registry an agent has, so K04 has not been asked to block it. **The agent still runs.** After the time of the configuration there is a critical incident about it |
| `work that is due: renewals` | K04 does not say who answers for an entry whose admission ends soon, so nobody has been reminded yet. The unit asks again |
| `evidence of incidents` | Entries wait because K13 does not take them. Incidents open all the same; their events wait for the entries |
| `events of incidents` | Events wait because the event transport does not take them, so K01 has not told anybody yet |
| `events` | The unit cannot follow the events of others, or has refused one that does not match its contract |
| `data requests` | Requests of people wait, most likely because K17 or K13 does not answer. Nothing is erased before they do, but every request has a due date |

A signal that names something in a form that no contract can carry counts without it; its codes say `unreadable.` and the part.

| What does not answer | What the unit does |
|---|---|
| K02, K03 | Requests answer `halted.provider`: nobody sees or changes incidents and rules. Signals go on |
| K13 | No rule changes, and nobody reports something or handles an incident: `halted.evidence`. Signals go on, see the notice above |
| K14 | Signals and reports go on; halts wait, see the notice above. K03 decides nothing without K14, so nobody sees or changes incidents after some seconds |
| K02, K04 | An incident opens without its owners, and no agent is blocked for its tests, see the notices above |
| K17 | Nothing changes for signals and people. Requests of people about their data wait |
| Database | Requests answer `halted.provider`, and the unit is not ready. Events come again until it is back |
| Event transport | Signals wait there, up to 7 days |

## Security notes

- A call needs the certificate of a consumer of the contract, and the token of the person or agent behind it where the contract says so.
- K03 decides who reads the rules (`incident.read`) and who proposes one (`incident.manage`). A proposal only watches; it counts when the operator has put it into the configuration.
- No rule and no version of a rule is in force without its entry in the evidence chain.
- Only K08 reads an incident without a person behind the call, and never what people wrote.
- Somebody who may not read an incident gets the same answer as for one that does not exist.
- K21 keeps who reported something or wrote a note, only for requests of these people about their own data, and shows it to nobody.
- Only K17 gets what names a person, and only for an access request that it has sent itself. It does not hear who else is named there.
- Nothing is erased while a legal hold keeps it, or without its entry in the evidence chain. The entry names the records and not the person.
- The unit checks no halts itself: people have to be able to report something while everything else stands still.
- K21 orders halts only by a rule that is in force, on its own account and never for the whole installation. It cannot release one.
- No signal and no incident names a person as its subject. K21 never reads the place of an action in a target system, because it can hold an address.

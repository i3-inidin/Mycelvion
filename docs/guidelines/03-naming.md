# 3. Naming

A name is the cheapest documentation there is. One concept has one name everywhere: in the glossary, the design, the contract, the code, the logs and the user interface.

## 3.1 Words

- **MUST** use the terms of the [glossary](../glossary.md) and the HLD: `principal`, `purpose`, `run`, `area`, `action token`, `access token`, `evidence entry`, `checkpoint`, `key ring`. No synonyms (`tenant` for area, `owner` for principal, `ticket` for token).
- A new domain term is added to the glossary in the same pull request that introduces it.
- English only. Spell out words; abbreviations only when they are more common than the long form (`id`, `url`, `http`, `jwt`, `kem`).
- Names say what something is or does, not how it is built: `checkpoint_signer`, not `checkpoint_manager_impl`.
- Booleans read as a question: `is_revoked`, `has_approval`, `can_unwrap`.
- Functions with side effects start with a verb (`sign_hash`, `rotate_key`); pure queries may be nouns (`effective_rights`).
- Units are part of the name when the type does not carry them: `timeout_ms`, `max_size_bytes`, `ttl_seconds`.

## 3.2 Casing

| What | Rule | Example |
|---|---|---|
| Service directory | `<kNN>-<unit>`, kebab case | `k19-token-service` |
| Files | idiom of the language | Rust and Python `snake_case.rs`, TypeScript `kebab-case.ts`, Go `lowercase.go` |
| Types, classes, traits | `PascalCase` | `ActionToken`, `KeyStore` |
| Functions, variables | idiom of the language | `snake_case` in Rust and Python, `camelCase` in TypeScript and Go |
| Constants | `SCREAMING_SNAKE_CASE` (Go: `PascalCase` or `camelCase`) | `MAX_TOKEN_TTL` |
| Contract identifiers | `<kNN>.<interface>.v<major>` | `k18.key-service.v1` |
| Event types | as listed in `contracts/k13-event-types.yaml` and `contracts/k13-event-types.operations.yaml` | |
| HTTP paths | kebab case, plural nouns | `/v1/action-tokens/{id}` |
| JSON fields | `snake_case`, as in the existing contracts | `rotation_due` |
| HTTP headers | `Mycelvion-<Name>` | `Mycelvion-Purpose` |
| Environment variables | `MYCELVION_<KNN>_<NAME>` | `MYCELVION_K18_STORE_URL` |
| Key purposes (K18) | `<kNN>.<purpose>` | `k13.checkpoint` |
| Metrics | OpenTelemetry semantic conventions, prefix `mycelvion.<kNN>.` | `mycelvion.k11.actions.executed` |
| Branches | `<type>/<short-topic>` | `feat/k18-rotation` |

## 3.3 Identifiers from the design

Code that implements a rule from the design names it in a comment with its identifier, so the trail can be followed both ways: invariants (`I-07`), decisions (`ADR-0017`, `K18-D4`), LLD sections (`K18 LLD 4.2`), open points (`L18-3`).

# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- A fresh sign-in: who changes providers, models or routing rules must have signed in at the IDM in the last five minutes. To withdraw a provider or a model needs none.
- One credential belongs to one provider. K10 refuses a `credential_ref` that another provider has, also a withdrawn one. Providers that share one from before keep it until one of them gets another, and nothing reports them. **For administrators:** look once whether two providers name the same `credential_ref`, and give each its own.
- The event `k10.rules.changed`: the routing rules of an area were set or replaced, so whoever was refused can ask again.
- `rerank`: how well documents answer a query. Personal data in them is masked with numbers, so that the model can still tell who a document is about.
- Masking: patterns of the operator for one area or for all, e.g. for customer numbers.
- The quality runner reads the models of the catalogue with its certificate.
- K17 reads providers and models with its certificate, for the fact sheet about the installation.
- Masking: a model that may not have personal data gets placeholders, and the answer comes back with the values. Without the analyzer such a model gets nothing.
- Calls of agents: each carries out the step that its token names, once, and ends with a result (`t.step`).
- Every call ends before the token behind it does, because its evidence needs that token.
- `generate`: answers of models, as a whole or as a stream, with passages as marked data. A stream ends with `done` only when the entry in the evidence chain is written.
- The state of the providers: `health` for K15 and the event `k10.provider.state`.
- `embed`: vectors for texts, from the first model in the order that answers, within the budget of K16, with evidence for every provider that got the texts.
- The order in which K10 tries the models for a call, and a circuit breaker for every provider.
- `listUsableModels`: the models that a person or agent may use for a data class, by the catalogue, the rules of the area, the admissions of K04 and the decision of K03.
- The catalogue: providers, models, quality results and routing rules, with the right `model.manage`, evidence, events, and revisions against lost updates.
- The unit as a hull: identity, contracts, halts, evidence and events; its operations are not built yet.

### Fixed

- **An admission no longer goes along with a changed entry.** Until now one person could give a provider another address, program, family or location, or a model another provider, name or version, and everything that K04 had admitted for the old one held for the new one. K10 now refuses this with `k10.conflict.needs_new_entry`; another address or version is a new entry, which K04 has to admit. A provider with the location `local` must also name its `program`. **Check once whether somebody has done it before:** a member of `auditors` searches the evidence chain for the type `k10.catalogue` (`searchEntries` of K13, for every epoch and every area) and looks for the object `provider` or `model` with the change `changed`. The entry says who and when, but not which field. So compare the address, location and version in the catalogue today with what K04 has admitted. A provider with `revision` 1 was never changed; for a model this does not hold, because quality results raise its revision. Where something differs, withdraw the entry and add a new one.
- **A provider with the location `local` and without `program` gets no call any more.** Its entry says that a host outside is part of the installation, so texts could go there that must not leave. The health report of K10 names it (`providers`). Withdraw it and add a new one: with the program of the installation in front of the model server, or with its real location. K04 has to admit its models.
- Masking leaves the lines around a passage alone. The analyzer read them with the passage and could take their random mark for a name, in one of the two lines and not in the other. Such a model did not know where a passage ended or which one it was, and an assistant had no answer although the source was there.
- A call to a provider whose end is missing in the evidence chain, because an instance has died or K13 was away, is closed with the reason `k10.internal.lost`.
- A call to a provider is in the evidence chain before the provider gets it, not only when it has ended, and nothing leaves without that. When the access of a person ends during the call, K10 writes the end on its own account, and the error `k10.halted.call_unproven` says that data may have left. **Update K10 before K13, or stop K10 for the update:** K13 takes only its own version of an entry type. A K10 of the version before still sends data, and an updated K13 then refuses its entry at the end. The other way round nothing leaves until K13 is updated.
- An analyzer that reads a long text no longer counts as out of order. It gets at most 50,000 bytes at a time, so that others are answered in between.

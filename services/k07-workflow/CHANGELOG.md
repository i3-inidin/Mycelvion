# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- `registerDefinition` and `listDefinitions`: a definition is checked, registered in K04 and proposed for admission there; people see which admitted ones they may start. The question to K03 about that names the data class `internal`.
- The unit as a hull: identity, contracts, halts, evidence and events; its operations are not built yet, except those on definitions.
- The engine as a program of its own, `k07-temporal`, and the connection with it: a run goes on at its time or when there is news, and stands still while K07 cannot work. No run uses it yet.
- Definitions are read from YAML and from K04. Whatever can be known before a run is checked: order, names and times, what the expressions read and give, and what a person sees for a task.
- The binding of a decision, in a form that is proposed and not confirmed yet (K07 LLD 8, L07-4), and the steps that a task shows and that the run has gone past. No operation uses them yet.
- **Breaking for definitions:** every step with an agent, and the record of a campaign, names its data class (`data_class`, `k07.definition.v1` 0.3). There is no default. The inputs (`inputs_data_class`) and each form can name one, and otherwise have that of content without a label; no step may have a lower class than what it reads. A definition that does not fit is refused, and one that is admitted already is no longer offered; its author registers a new version. The rule is proposed and not confirmed yet (K07 LLD 8.1).
- The rules for inputs, form values, messages and tasks, which do not depend on where a run keeps its state. No operation uses them yet.
- More checks of definitions: limits of values fit their type and leave room for a value, reminders come before the deadline of their campaign, and confirmations are recorded elsewhere only for `compliance-attestation`. A workflow that is admitted already and fails one of them is no longer offered (K07 LLD 3); the log says why, and its author registers a corrected version.
- The unit waits for its engine for as long as that is away at the start, and ends at once when somebody else answers in its place.
- The contracts of stage 2: `k07.workflow.v1` 0.7.0, `k07.definition.v1` 0.3, `k07.events.v1` 0.2.

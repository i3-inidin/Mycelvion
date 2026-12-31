# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- Requests of people from K17: kept in the database of the component, carried out by its duties in steps, confirmed until K17 has the result.
- An erasure that K17 asks for a second time, because K02 has erased the person only after the component had confirmed.
- `Parts.Ended`, with which K01 hears how requests end and tells the person.
- A note with every answer (`Noting`), and in the cases for every holder a component that says at the end of each erasure what it could not look for.
- After a restore of the database: erasures that the component has confirmed and its database does not know are carried out again. K17 learns what has become of data that had come back, also when a legal hold keeps it. `Holder.Complete` returns a gate that keeps the unit closed until then. A running unit asks again every hour.
- The question before every step whether a request still counts, so that one that came back with a backup, or whose old event comes again, is not carried out after the controller has refused it.
- Legal holds: the question before every step of an erasure and before deletions at the end of retention.
- Registry of the components that keep data of people, from `k17.holders.v1`, and of those that no request asks: K17 itself, K18 and K19.
- Stand-in for K17, cases for every holder and a simulated holder for tests.

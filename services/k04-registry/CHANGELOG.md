# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- The unit as a hull: identity, contracts, halts, evidence and events; its operations are not built yet.
- Entries: people register, change, retire and read them as far as K03 allows; components read them on their own account. Every change is proven, then announced.
- Setting `MYCELVION_K04_KINDS` for the kinds that can be registered.
- The subject of a tool has the form that K11 uses and never that of an ID, so that a halt can name it.
- Versions with their manifests, which are checked for their kind, their entry and the catalogues of K03. A version never changes.
- Admissions: somebody asks for one, a second person admits or rejects it, and both can only make the limits narrower and the time shorter. One admission of an entry is in force in an area. Retiring an entry revokes its admissions.
- Applications: only one that is in force has the namespace of a package of action types.
- Whoever manages or admits an entry can suspend and revoke its admissions; a suspended one comes back only through a second person. A patch version that changes nothing but text takes over the admissions of the version before it.
- Agents of the platform: K04 asks K08 for the test run that a version names. Only a passed run of exactly this manifest lets somebody propose it, or lets a patch version take over an admission.
- Revalidation: an incident of K21 blocks an agent of the platform until K08 has passed it with the cases of the incident and the responsible person has confirmed that run.
- Tools say what an agent can read with them (`k04.manifest.v1` 0.4): name, description and parameters of each reading operation, which an agent gets exactly as they are admitted. K04 refuses a name that is there twice, a schema that leads out of its own text and one that is too long. A tool that only reads needs neither action types nor an outcome. No patch version of a tool takes over an admission any more when anything in its manifest is different, because an agent reads its description.
- The check for components: is something admitted in an area, where does its version come from, and within which limits. An admission whose last day is over is not, and is then ended with proof and event.

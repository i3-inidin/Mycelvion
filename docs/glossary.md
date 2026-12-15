# Glossary

Terms used across the Mycelvion documents. The German term is given because the authoritative sources [R1] and [R2] are written in German.

| Term | German (sources) | Meaning |
|---|---|---|
| Access (K01) | Zugang | The one door through which people and agents enter the platform |
| Access decision (K03) | Zugriffsentscheidung | The single place that decides authorisation |
| Access token | Zugangstoken | Token issued by K02 that says who acts for whom at which service; reusable until expiry; never authorises an action on its own |
| Action token | Aktions-Token | Token issued by K19 for exactly one action, after authorisation, rulebook and approval |
| Area | Bereich | A strictly separated partition within one installation (formerly "tenant") |
| Audit package | Prüfpaket | Signed export of evidence entries with proofs, for auditors and authorities |
| Authoritative / reviewed / proven / proposal | maßgeblich / geprüft / bewährt / Vorschlag | The four statuses of a knowledge or memory entry |
| Checkpoint | Kontrollpunkt | Signed state of the evidence log (size and root hash), witnessed by a time stamp |
| Co-determination | Mitbestimmung | Participation rights of employee representatives, e.g. works councils |
| Crossing | Übergang | One of the three guarded routes to the outside world: knowledge (K09), models (K10), actions (K11) |
| Deployment site | Betriebsort | A: customer's Azure tenant, B: customer's data centre, C: our EU cloud |
| Destruction certificate | Vernichtungsnachweis | Signed proof that a key has been destroyed |
| Evidence chain (K13) | Nachweiskette | Tamper-evident log of every decision, retrieval and action |
| Execution receipt | Ausführungsbeleg | Signed receipt from the action gateway, bound to token, target and content hash |
| Experience store | Erfahrungsspeicher | Pseudonymised store of the learning loop (K12) |
| Guardian (K20) | Guardian | Last barrier in front of a target system; can only block |
| Installation | Installation | One customer's platform: one package at one deployment site, with its own keys; exactly one customer per installation (I-15) |
| Key ring | Schlüsselring | Group of keys destroyed together, e.g. per user |
| Key service | Schlüsseldienst | The K18 interface for signing, wrapping and destroying keys |
| Kill switch (K14) | Notausschalter | Halts agents, tools, tokens or the whole installation |
| Principal | Auftraggeber | The person on whose behalf something happens |
| Purpose | Zweck | The declared purpose of a call, checked by K03 |
| Reporting system (K21) | Meldesystem | Collects anomalies and triggers revalidation |
| Rulebook | Regelwerk | Code of conduct and prohibitions for agent behaviour, enforced in K11 and K20 |
| Run | Lauf | One question, action or background job, identified by a run ID |
| Sequence number | Laufnummer | Position of an entry in the evidence log |

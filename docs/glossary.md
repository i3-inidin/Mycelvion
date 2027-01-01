# Glossary

Terms used across the Mycelvion documents. The German term is given because the authoritative sources [R1] and [R2] are written in German.

| Term | German (sources) | Meaning |
|---|---|---|
| Access (K01) | Zugang | The one door through which people and agents enter the platform |
| Access decision (K03) | Zugriffsentscheidung | The single place that decides authorisation |
| Access mode | Zugriffsart | What a delegated scope allows to do with a resource: `read`, `write`, `change`, `delete` or `disclose`; independent of each other (ADR-0022) |
| Access token | Zugangstoken | Token issued by K02 that says who acts for whom at which service; for agents single use per plan step (step token); never authorises an action on its own |
| Action token | Aktions-Token | Token issued by K19 for exactly one action, after authorisation, rulebook and approval |
| Approval | Freigabe | What an agent holds: permission to obtain a right for a mandate, never the right itself; only crossings hold credentials (I-22) |
| Agent directory | Agenten-Adressbuch | K04 list of agents that may be asked, for whom they act and what they answer (ADR-0022) |
| Action type package | Aktionstyp-Paket | An installation's own action types (e.g. `hr.leave-request`) with parameters, routes and kinds, admitted with a K04 app (ADR-0023) |
| Admission | Zulassung | The decision of a second person that one version of a registry entry may be used in one area, within limits and until a day; it only restricts (K04, I-16) |
| Area | Bereich | A strictly separated partition within one installation (formerly "tenant"), e.g. a legal entity; departments are groups, not areas (ADR-0024) |
| Audit package | Prüfpaket | Signed export of evidence entries with proofs, for auditors and authorities |
| Authoritative / reviewed / proven / proposal | maßgeblich / geprüft / bewährt / Vorschlag | The four statuses of a knowledge or memory entry |
| Certificate authority (K22) | Zertifizierungsstelle | Issues the certificates with which components prove who they are; built from Catenarch (ADR-0021) |
| Checkpoint | Kontrollpunkt | Signed state of the evidence log (size and root hash), witnessed by a time stamp |
| Co-determination | Mitbestimmung | Participation rights of employee representatives, e.g. works councils |
| Credential binding | Schlüsselbindung | One entry that binds a passkey or an agent's public key to a customer reference for E1 verification, kept in the platform or in the operator's CRM; not an account (ADR-0031) |
| Crossing | Übergang | One of the three guarded routes to the outside world: knowledge (K09), models (K10), actions (K11) |
| Data protection officer | Datenschutzbeauftragte Person | Whoever handles the data requests of an area; in Mycelvion everybody with the K03 action `privacy.manage` (K17) |
| Data request | Betroffenenanfrage | What a person asks about their personal data: access, erasure, rectification or objection (GDPR Art. 15 to 17 and 21); K17 asks all holders and answers within one month |
| Deletion watermark | Löschstand | Number of the last deletion that K09 took into account; deletions are numbered without gaps |
| Department | Abteilung | An organisational unit; modelled as an IDM group, not as an area (ADR-0024) |
| Deployment site | Betriebsort | A: customer's Azure tenant, B: customer's data centre, C: our EU cloud |
| Destruction certificate | Vernichtungsnachweis | Signed proof that a key has been destroyed |
| Draft (of an agent) | Entwurf | Definition and test set of an agent on the way to a version; it runs only in tests (K08 LLD 2) |
| Error catalogue | Fehlerkatalog | List of all error codes a component can return, each with status, reaction, message for the person and text for the administrator (ADR-0042) |
| Evidence chain (K13) | Nachweiskette | Tamper-evident log of every decision, retrieval and action |
| Execution receipt | Ausführungsbeleg | Signed receipt from the action gateway, bound to token, target and content hash |
| Experience store | Erfahrungsspeicher | Pseudonymised store of the learning loop (K12) |
| External party | Externe Partei | Someone outside the installation who asks a front agent in one conversation, at identity level E0, E1 or E2; never an account (ADR-0027) |
| Feature switch | Funktionsschalter | The operator's on or off state of a switchable feature in one area; off takes one step, on a deliberate step; every change is evidenced (K18, ADR-0028) |
| Fire (of a trigger) | Auslösung | One attempt of a trigger to start its task: for a time of its schedule, an event or the request of its person; it starts one session or none, and stays with the reason (K06 LLD 5) |
| Front agent | Frontagent | An organisational agent that answers outside parties (website visitors, customers' and partners' agents) in the area "public front" (ADR-0027) |
| Guardian (K20) | Guardian | Last barrier in front of a target system; can only block |
| Hand-over | Übergabe | K01 passes a front conversation to people of the front agent's service team: a live call transfer or a K07 person task; a channel function of K01, never an agent action (ADR-0029) |
| Hard limit | Harte Grenze | A limit that applies everywhere or bounds the product, e.g. no emotion inference at work (AI Act Art. 5); never a switchable feature (ADR-0028) |
| Holder (of personal data) | Datenhaltende Komponente | A component that keeps personal data; it is in the holder registry of K17, takes part in every data request and confirms what it handed over or erased |
| Inbound request | Eingehende Anfrage | A request from another agent or client to a person's agent; it carries no rights and runs under the receiving person's delegation and inbound order (ADR-0022) |
| Index generation | Indexgeneration | All indexes of an area that were built with the same extraction and the same embedding model; a new one replaces the old one in one step (K09) |
| Installation | Installation | One customer's platform: one package at one deployment site, with its own keys; exactly one customer per installation (I-15) |
| Key ring | Schlüsselring | Group of keys destroyed together, e.g. per user |
| Key service | Schlüsseldienst | The K18 interface for signing, wrapping and destroying keys |
| Kill switch (K14) | Notausschalter | Halts agents, tools, tokens or the whole installation |
| Knowledge space | Wissensraum | A named part of the knowledge of an area: the sources assigned to it and the statements about them, with the groups that write and read statements there; a delegation can be limited to it (K09) |
| Legal hold | Aufbewahrungssperre | Keeps the data of named people in named components for a legal claim (GDPR Art. 17(3)(e)); two people set and release it in K17, and nothing it covers is erased (K17 LLD 3.1) |
| Mandate | Auftrag | Reason for an agent to act now: the person's request, a standing order fire, an inbound request covered by an inbound order, or a workflow step (ADR-0020, ADR-0022) |
| Need (of a template) | Bedarf (einer Vorlage) | A tool or a knowledge space without which a template does not work and which has another name in every installation; whoever begins a draft names it (K08 LLD 3.1) |
| Operator | Betreiber | The organisation that runs an installation and decides on and is responsible for its use, normally the customer; at deployment site C we operate only technically (ADR-0028) |
| Organisation-wide right | Unternehmensrecht | Right every person has, such as reading the address book or free/busy times; a default K03 rule, used by an agent only when the delegation names it (ADR-0022) |
| Origin (of an error) | Fehlerursprung | The component, code and evidence entry where an error first arose; kept while the error is passed on (ADR-0042) |
| People-related agent | Personenbezogener Agent | An agent that plans with people's availability (leave, shifts, resources); availability only, never ranking or assessment (ADR-0026) |
| Personal instance | Persönliche Instanz | The deployment of an agent admitted as `personal` (e.g. the personal assistant) for one person, with its own handle; one admission serves all instances (K01 LLD 2.7) |
| Principal | Auftraggeber | The person on whose behalf something happens |
| Proof package | Nachweispaket | Signed archive that shows how a data request was carried out: confirmations of all holders, destruction certificates and entries of the evidence chain (K17 LLD 3.4) |
| Purpose | Zweck | The declared purpose of a call, checked by K03 |
| Reaction | Reaktion | The one predefined behaviour a caller shows for an error code: abort, halt, wait once, queue or person (ADR-0042) |
| Readiness check | Bereitschaftsprüfung | Goes through the items of the installation guide and says for each one what is missing; a person starts it, it repairs nothing, and what it could not see is unknown (K18 LLD 5.5) |
| Reading operation (of a tool) | Leseoperation (eines Werkzeugs) | Something an agent can look up with a tool and that changes nothing there; its name, description and parameters are admitted with the version of the tool, and the agent reads exactly these texts (K04 LLD 2.1) |
| Ready (of a unit) | Bereit | A unit that has started and lacks nothing it needs for its work; each one says so itself, and since when, or for which components it waits (K18 LLD 5.6) |
| Registry entry | Registereintrag | An agent, model, tool, skill, knowledge space, app or workflow that K04 knows, with the people who answer for it, its risk class and its versions |
| Reporting system (K21) | Meldesystem | Collects anomalies and triggers revalidation |
| Rulebook | Regelwerk | Code of conduct and prohibitions for agent behaviour, enforced in K11 and K20 |
| Run | Lauf | One question, action or background job, identified by a run ID |
| Sandbox | Sandbox | The closed place in which the program of one agent session runs; it reaches only the session proxy, holds no right and ends with the session (K06) |
| Sequence number | Laufnummer | Position of an entry in the evidence log |
| Service account | Dienstkonto | Non-person principal of one area that holds a function's rights for an organisational agent; owned by an accountable lead with a deputy, used by a list of people (ADR-0025) |
| Standing order | Dauerauftrag | Recurring task, task that an event starts, or rule for answering inbound requests, that the person signs with passkey and personal key; at most 90 days, own resources only; replaces a stored refresh token (ADR-0020, ADR-0022) |
| Step token | Schritt-Token | Single-use access token for one step of a task plan and one target; lifetime from the estimate, capped at 30 s for reads and 180 s for model calls and writes |
| Subject (of a registry entry) | Bezeichner | The name under which other components ask K04 about an entry, e.g. the ID in the model catalogue of K10 (K04 LLD 2.3) |
| Switchable feature | Abschaltbare Funktion | A feature whose use may be legally restricted depending on country, jurisdiction or time; listed in the K18 feature catalogue and off in a new installation (ADR-0028) |
| Task plan | Arbeitsplan | List of all steps of a mandate (crossing, target, scope, estimated duration), checked by K02 and signed by K18; closed when the task ends |
| Template | Vorlage | A definition of an agent with its tests that many organisations can begin with; part of the program of K08 (K08 LLD 3.1) |
| Test set | Testsatz | The cases of an agent, each with what has to come of it; part of its draft, and every version names the run that has passed it (K08 LLD 3) |
| Voice adapter | Sprachadapter | Small process per telephony provider family that translates the provider's calls and audio into `k01.voice.v1`; runs inside the installation (ADR-0029) |
| Voice line | Sprachleitung | Phone numbers bound to one front agent, with AI notice, recording mode, transfer list and limits; set with four eyes (K01 LLD part 3) |

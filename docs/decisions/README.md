# Architecture decision records (ADRs)

ADR-0001 to ADR-0019 were made on 14 Dec 2026, ADR-0020 to ADR-0031 on 15 Dec 2026. ADR-0032 to ADR-0036 on 16 Dec 2026.

| ADR | Title | Origin |
|---|---|---|
| [ADR-0001](ADR-0001.md) | Technology stack and data storage | E-01 in high-level design 0.1 |
| [ADR-0002](ADR-0002.md) | Operating model: one package per customer | E-02 in high-level design 0.1 |
| [ADR-0003](ADR-0003.md) | Connectors per open standard | E-03 in high-level design 0.1 |
| [ADR-0004](ADR-0004.md) | Identity: external IDM for people, delegation and action tokens for agents | E-04 in high-level design 0.1 |
| [ADR-0005](ADR-0005.md) | Rulebook for agent behaviour, guardians and reporting system | E-05 in high-level design 0.1 |
| [ADR-0006](ADR-0006.md) | External witness for the evidence chain | E-06 in high-level design 0.1 |
| [ADR-0007](ADR-0007.md) | Provider-open model gateway with routing | E-07 in high-level design 0.1 |
| [ADR-0008](ADR-0008.md) | Separate service for the experience store | E-08 in high-level design 0.1 |
| [ADR-0009](ADR-0009.md) | Pilot targets | E-09 in high-level design 0.1 |
| [ADR-0010](ADR-0010.md) | Starting values for promoting learned entries | E-10 in high-level design 0.1 |
| [ADR-0011](ADR-0011.md) | Licence AGPL-3.0 | E-11 in high-level design 0.1 |
| [ADR-0012](ADR-0012.md) | User interfaces in stage 1 | E-12 in high-level design 0.1 |
| [ADR-0013](ADR-0013.md) | Complete model gateway in stage 1 | E-13 in high-level design 0.1 |
| [ADR-0014](ADR-0014.md) | Corrections from the analysis of Custos, Actarius and Mnemosarch | Analysis of 14 Dec 2026, high-level design 0.3 |
| [ADR-0015](ADR-0015.md) | Microsoft Graph as a stage 1 interface | Decision by Yves on 14 Dec 2026 |
| [ADR-0016](ADR-0016.md) | Adopting code from Custos, Actarius, Mnemosarch, Keyportis and Sigillarch | Clarification by Yves on 14 Dec 2026 |
| [ADR-0017](ADR-0017.md) | Rulebook, tokens and key service | O-01, O-02, O-05, P-04 and P-05 in high-level design 0.3 |
| [ADR-0018](ADR-0018.md) | Coding guideline, coding agents and post-quantum cryptography | Request by Yves on 14 Dec 2026 |
| [ADR-0019](ADR-0019.md) | Agent sandbox lifecycle and patterns from the GoSec review | Review requested by Yves on 14 Dec 2026 |
| [ADR-0020](ADR-0020.md) | Trust model: approvals, not permissions | Review of the trust core and of delegation with Yves on 15 Dec 2026 |
| [ADR-0021](ADR-0021.md) | Catenarch as the platform's certificate authority (K22) | Decision by Yves on 15 Dec 2026 |
| [ADR-0022](ADR-0022.md) | Outbound and inbound agent requests, and access modes in delegations | Decision by Yves on 15 Dec 2026 |
| [ADR-0023](ADR-0023.md) | Customer action type packages and disclosure about the requester | Use-case simulation run 01, wave 2 approved by Yves on 15 Dec 2026 |
| [ADR-0024](ADR-0024.md) | Areas are strict partitions; organisation-wide reads may cross them | Decision D1 by Yves on 15 Dec 2026 |
| [ADR-0025](ADR-0025.md) | Service accounts for organisational agents | Decision D2 by Yves on 15 Dec 2026 |
| [ADR-0026](ADR-0026.md) | People relations and the boundary for HR and management agents | Decision D4 by Yves on 15 Dec 2026 |
| [ADR-0027](ADR-0027.md) | Outward-facing agents and the external agent interface | Decision D5 (revision 2, S1 to S5) by Yves on 15 Dec 2026 |
| [ADR-0028](ADR-0028.md) | Operator feature switches instead of legal sign-off as a go-live gate | Decision by Yves on 15 Dec 2026 |
| [ADR-0029](ADR-0029.md) | Phone agent through a connected telephony provider | Request by Yves on 15 Dec 2026 (UC-EXT-03, voice channel of ADR-0027) |
| [ADR-0030](ADR-0030.md) | One-time codes for E1 are a K01 channel function | Gap OI-24 of the development plan; route chosen by Yves on 15 Dec 2026 |
| [ADR-0031](ADR-0031.md) | Verification methods for E1, and credentials bound to a customer reference | Proposal by Yves on 15 Dec 2026 |
| [ADR-0032](ADR-0032.md) | Stage 0, a technical validation of the trust kernel before stage 1 | External architecture review of 16 Dec 2026; option chosen by Yves on 16 Dec 2026 |
| [ADR-0033](ADR-0033.md) | Guardians are transparent proxies and hold no credentials | Clarification by Yves on 16 Dec 2026 |
| [ADR-0034](ADR-0034.md) | Outcome guarantees per tool, and unknown outcomes of actions | External architecture review of 16 Dec 2026; continued by Yves on 16 Dec 2026 |
| [ADR-0035](ADR-0035.md) | Rights freshness by data class, and pending revocations | External architecture review of 16 Dec 2026; continued by Yves on 16 Dec 2026 |
| [ADR-0036](ADR-0036.md) | NATS JetStream as the event transport | Decision by Yves on 16 Dec 2026 |
| [ADR-0037](ADR-0037.md) | Source trust follows who can write, not where content is stored | External architecture review of 16 Dec 2026; continued by Yves on 16 Dec 2026 |
| [ADR-0038](ADR-0038.md) | Caller authentication per operation, a secret interface in K18, and one retry reference | Validation of the component connections on 16 Dec 2026; option chosen by Yves on 16 Dec 2026 |
| [ADR-0039](ADR-0039.md) | Promotion thresholds by effect class | External architecture review of 16 Dec 2026; continued by Yves on 16 Dec 2026 |
| [ADR-0040](ADR-0040.md) | Response-time targets per question class | External architecture review of 16 Dec 2026; continued by Yves on 16 Dec 2026 |
| [ADR-0041](ADR-0041.md) | Libraries, toolchains and CI for the first code (proposed) | Start of development, requested by Yves on 30 Dec 2026 |
| [ADR-0042](ADR-0042.md) | Errors carry their origin, and every reaction is predefined (proposed) | Requirement by Yves on 17 Dec 2026 |
| [ADR-0043](ADR-0043.md) | The skeleton before the floors, and one description per unit (proposed) | Requirement by Yves on 17 Dec 2026 |
| [ADR-0044](ADR-0044.md) | A directory of files as a source (proposed) | First connector of stage 1 |

# High-Level-Design Mycelvion

| | |
|---|---|
| **Stand** | 14.12.2026, Entwurf 0.3 |
| **Grundlagen** | [R1] Architekturbild A4 (14.12.2026)<br>[R2] Bericht „Wissensgewinnung und lernendes System“ (14.12.2026)<br>[E] Entscheidungen [ADR-0001 bis ADR-0017](entscheidungen/)<br>[A] Analyse von Custos, Actarius und Mnemosarch (14.12.2026; Prüfungen P-01 bis P-03; Nachträge Keyportis P-04 und Sigillarch P-05) |
| **Zweck** | Gesamtbild der Plattform: Komponenten, Grenzen, Datenflüsse, Abhängigkeiten und Regeln. Grundlage für ein eigenes High-Level- und Low-Level-Design je Komponente. |

Kennzeichnung: Was direkt aus [R1], [R2] oder einer Entscheidung [E] stammt, ist mit der Quelle markiert. **[Annahme]** markiert Ergänzungen, die in den Grundlagen nicht stehen und im Low-Level-Design zu bestätigen sind.

**Änderungen in 0.3** (nach der Analyse [A] der Vorbilder):
- Das Aktions-Token entsteht erst nach Berechtigung, Regelwerk und gegebenenfalls Freigabe (3.3).
- Das Gateway verbraucht das Token vor der Ausführung und stellt einen Ausführungsbeleg aus, den der Guardian prüft (I-17).
- Eine dritte Grenze für Agentenrechte kommt hinzu: die Zulassung im Register (I-16).
- Schreibende Tokens binden die exakten Parameter.
- Guardians (K20) und Meldesystem (K21) sind neu entworfen.
- K02, K11, K13, K14 und K19 übernehmen konkrete Muster aus Custos und Actarius, K09 und K12 aus Mnemosarch.
- Microsoft Graph gehört zu den Schnittstellen in Stufe 1.
- Code aus Custos, Actarius und Mnemosarch darf übernommen werden.
- „Mandant“ heißt jetzt „Bereich“ bzw. „Installation“.

**Änderungen in 0.2:**
- Die Entscheidungen E-01 bis E-13 sind eingearbeitet.
- Neu sind K19 Token-Dienst, K20 Guardians und K21 Meldesystem.
- Agenten handeln nur mit delegierten Benutzerrechten.
- Das Modell-Gateway ist anbieteroffen, routet und gehört zu Stufe 1.
- Es gibt ein Paket je Kunde mit drei Betriebsorten.
- Die Konnektoren arbeiten je offenem Standard.

---

## 1. Systemkontext

Die Plattform berührt die Außenwelt an drei Übergängen: Wissen, Modelle und Handlungen. Menschen und Agenten kommen durch dieselbe Tür ([R1]). Vor den Zielsystemen steht zusätzlich eine letzte Sperre, die Guardians ([E] ADR-0005).

```mermaid
flowchart TB
  subgraph Nutzer["Eingang 1"]
    M[Menschen<br/>Web, Teams, später Slack]
    A[KI-Agenten<br/>MCP, A2A, REST]
    T[Auslöser<br/>Zeitpläne, Webhooks, Ereignisse]
  end
  AV[Aufsicht und Verwaltung<br/>Admins, Revision, Mitbestimmung, Datenschutz]
  IDM[Externes IDM<br/>OIDC, SAML, SCIM]

  subgraph P["Plattform, eine Installation je Kunde"]
    Z[K01 Zugang] --> IR[K02 Identität, K03 Zugriff, K19 Token-Dienst]
    IR --> RM[K04 Register und Marktplatz]
    RM --> AR[Arbeit: K05 Assistent, K06 Agenten-Laufzeit,<br/>K07 Abläufe, K08 Agent Builder]
    AR --> U1[Übergang 1<br/>K09 Wissensschicht]
    AR --> U2[Übergang 2<br/>K10 Modell-Gateway]
    AR --> U3[Übergang 3<br/>K11 Handlungs-Gateway]
    AR -.-> LS[K12 Lernschleife]
    NS[Nachweis und Steuerung<br/>K13–K18, K21]
  end

  M & A & T --> Z
  IDM -- "Benutzer und Gruppen" --> IR
  AV --> NS
  Q[Quellsysteme<br/>offene Standards] -- "Eingang 2: Inhalte und Rechte" --> U1
  U2 <--> MO[Modelle<br/>beliebige Provider und lokal]
  U3 -- "Ausgang 2: Handlungen" --> G[K20 Guardians] --> ZS[Zielsysteme]
  ZS -. "Protokolle für den Abgleich" .-> U3
  Z -- "Ausgang 1: Antworten, Ergebnisse" --> M & A
  NS -- "Ausgang 3: Nachweise, Export" --> EX[Nachweise und Export]
  NS -. "Kontrollpunkte" .-> TS[eIDAS-Zeitstempeldienst]
```

| Grenze | Richtung | Inhalt | Quelle |
|---|---|---|---|
| Eingang 1 | herein | Fragen, Aufträge, Agentenaufrufe, Ereignisse | [R1] |
| Eingang 2 | herein | Inhalte und Zugriffsrechte der Quellsysteme über offene Standards, laufend | [R1], [E] ADR-0003 |
| IDM | herein | Benutzer und Gruppen über OIDC, SAML, SCIM | [E] ADR-0004 |
| Ausgang 1 | hinaus | Antworten mit Quelle und Status (F6), Ergebnisse | [R1] |
| Ausgang 2 | hinaus | Handlungen in Zielsystemen, über Guardians | [R1], [E] ADR-0005 |
| Ausgang 3 | hinaus | Nachweise, Prüfpaket, vollständiger Datenexport | [R1] |
| Modelle | beide | Modellaufrufe zu beliebigen Providern, nur über das Modell-Gateway | [R1], [E] ADR-0007 |
| Zeitstempel | hinaus | Hashes der Kontrollpunkte der Nachweiskette | [E] ADR-0006 |
| Aufsicht | herein | Regeln, Freigaben, Halt | [R1] |

---

## 2. Bausteine

Die Kennungen K01 bis K21 sind die Einheiten, für die je ein eigenes High-Level- und Low-Level-Design entsteht. Die Spalte „Stufe“ nennt die Baustufe, in der die Komponente zuerst gebraucht wird.

### 2.1 Zugang und Vertrauen

| ID | Komponente | Aufgabe | Stufe | Quelle |
|---|---|---|---|---|
| K01 | **Zugang (F1)** | Eine Tür für alle. Für Menschen: Web-App und Teams-Einbindung als Chatbot (Stufe 1), Slack ab Stufe 2. Für Agenten: MCP-Server, A2A und REST. Für beide gelten dieselben Regeln. | 1 | [R1], [E] ADR-0012 |
| K02 | **Identität (F2)** | *Menschen:* Benutzer und Gruppen kommen aus einem externen IDM über OIDC, SAML und SCIM, unabhängig vom Produkt (z. B. Entra ID, Google Workspace, Keycloak); eine eigene Anmeldung mit Passkeys bleibt möglich. *Verzeichnis:* Menschen, Dienste und Agenten sind Identitäten; Bereiche sind hart getrennt. *Agentenidentität* (Muster Custos): dreistufig aus Definition, Bereitstellung und Laufzeit. Eigentümer, verantwortlicher Mensch, Autonomie-Obergrenze und Höchstdauer sind **Pflichtfelder**. Die Laufzeit hat einen eigenen, kurzlebigen Schlüssel, der an das Zugangstoken und an das Aktions-Token gebunden wird. *Zugangstoken* (Muster Keyportis, Token-Tausch nach RFC 8693): K02 stellt es aus; es nennt den Benutzer als `sub`, den Agenten als `act`, genau eine registrierte Zielgruppe und einen Umfang, der beim Tausch nur kleiner wird. Unbekannte Zielgruppen werden abgelehnt, es gibt kein Refresh-Token für Agenten, die Sitzung wird bei jedem Tausch geprüft. Laufzeit für Agenten standardmäßig höchstens 2 Minuten, für Vermittler wie den MCP-Server höchstens 5 Minuten und nie länger als das Ausgangstoken. Ein Zugangstoken ersetzt nie ein Aktions-Token. Eine Delegationsantwort ohne Verweis, Zeitpunkt oder Ende gilt als Fehler, nie als Erlaubnis. Fällt der Mensch weg, stoppt der Agent. *Delegation* als eigener, dauerhaft gespeicherter Datensatz mit Umfang (Aktion und Ressource), Grund, Ablauf, Prüftermin und Widerruf. Nur Menschen delegieren, Agent an Agent ist verboten, und empfangene Rechte werden nicht weitergegeben. Ein Agent handelt **immer im Kontext eines Benutzers und nur mit delegierten Rechten, nie mit eigenen**. Seine wirksamen Rechte sind die Schnittmenge aus drei Grenzen (I-16). Die Aufsicht durch den verantwortlichen Menschen wird bei jeder Entscheidung geprüft. Der Widerruf gilt mit Stichzeitpunkt. | 1 | [R1], [E] ADR-0004, ADR-0014, [A] |
| K03 | **Zugriffsentscheidung (F2)** | Eine Stelle entscheidet, wer was sehen und welche Aktion anstoßen darf, nach Rolle, Attribut, Beziehung und Zweck. Verbot schlägt Erlaubnis. Entschieden wird hier, durchgesetzt an den Übergängen. Sie regelt die **Berechtigung**, nicht den Inhalt einer Handlung (der gehört zum Regelwerk in K11). Feste Reihenfolge der Prüfschritte; jede Entscheidung trägt Regelkennung und Richtlinienversion; Änderung und Nachweis in derselben Transaktion (Muster Custos). | 1 | [R1], [E] ADR-0005, [A] |
| K19 | **Token-Dienst** | Stellt ein Aktions-Token erst aus, **nachdem** Berechtigung (K03), Regelwerk (K11) und gegebenenfalls die menschliche Freigabe zugestimmt haben (siehe 3.3). Absender, Agent und Auftraggeber übernimmt er aus der geprüften Identität, nie aus der Anfrage. *Felder* nach dem Vertrag `capability.v1` aus Custos: Auftraggeber, Agent, Laufzeitschlüssel, Zweck, Handlungstyp, Werkzeug, Ziel. Bei schreibenden Handlungen werden die **exakten Parameter** über einen Hash gebunden. Bei lesenden Handlungen gilt ein Rahmen mit Budget. *Lebenszyklus* nach dem Grant aus Actarius: signiert, vor der Ausgabe im Nachweis versiegelt, Gültigkeit Sekunden bis wenige Minuten (Standard 5 Minuten). Einmalige Verwendung ist Standard für Schreibzugriffe; die Zustände sind reserviert, verbraucht und ungültig. Nach einer Wiederherstellung werden alle offenen Tokens widerrufen. *Schlüssel:* K19 hält **keinen privaten Schlüssel**, sondern lässt jedes Token über den Schlüsseldienst aus K18 signieren. Dasselbe gilt für Zugangstokens (K02), den Ausführungsbeleg (K11) und die Kontrollpunkte (K13). | 2 | [E] ADR-0004, ADR-0014, [A] |
| K04 | **Register und Marktplatz** | Ein Katalog für Menschen und Agenten: Agenten, Werkzeuge, Skills, Wissensräume, Modelle und Apps, je mit Eigentümer, Zweck, Risikoklasse und Kosten. Nur Eingetragenes und Freigegebenes läuft. Zuerst ein interner Katalog, später ein Marktplatz über Kundengrenzen. Gelernte Verfahren werden hier als versionierte Skills geführt. In Stufe 1 gibt es ein minimales Register für Modelle und Agenten. | 1 (minimal), 2 | [R1], [R2] |

### 2.2 Arbeit

| ID | Komponente | Aufgabe | Stufe | Quelle |
|---|---|---|---|---|
| K05 | **Assistent (F3)** | Beantwortet Fragen nur aus freigegebenen Belegen, nennt Quelle und Status und enthält sich, wenn Belege fehlen oder sich widersprechen. | 1 | [R1], [R2] |
| K06 | **Agenten-Laufzeit** | Jede Sitzung läuft abgeschottet, delegiert oder autonom. Höchstens zwei von drei zugleich: ungeprüfte Eingaben, sensible Daten, Außenwirkung. Auch autonome Sitzungen und solche aus Auslösern laufen im Namen ihres Benutzers, mit einer vorab erteilten, befristeten Delegation. | 2 | [R1], [E] ADR-0004 |
| K07 | **Abläufe und Standard-Apps** | Auslöser, Schritte und Freigaben durch Menschen. Standard-Apps werden angebunden, nicht nachgebaut. | 2 | [R1] |
| K08 | **Agent Builder** | Vorlagen, Tests und Qualitätsmessung. Veröffentlicht wird in das Register, nie direkt in den Betrieb. | 2 | [R1] |

Zwischen der Arbeit und den Übergängen gilt: **Jeder Aufruf trägt Identität, Auftraggeber und Zweck** ([R1]).

### 2.3 Übergänge

| ID | Komponente | Aufgabe | Stufe | Quelle |
|---|---|---|---|---|
| K09 | **Wissensschicht (Übergang 1)** | *W1 Konnektoren* je offenem Standard statt je Produkt: MCP, REST mit OpenAPI, OData, Microsoft Graph, WebDAV, IMAP, Git und S3 in Stufe 1; Sonderwege wie Browser-Automatisierung für Altsysteme ab Stufe 2. Zugriffsrechte werden übernommen, entweder durch Live-Abruf im Namen des Benutzers (OAuth On-Behalf-Of, die Quelle prüft selbst) oder durch Indexierung nur mit Rechteangabe. *W2 Quellenspeicher:* Das Original ist maßgeblich. *W3 Ableitungen:* Volltext- und Vektorindex, Aussagen, Glossar und Graph, versioniert und neu erzeugbar, in getrennten Spezialsystemen je Zweck. *F4 Abruf:* Rechte und Zweck werden je Treffer unmittelbar vor der Herausgabe geprüft; Verweigertes bleibt unsichtbar. *Aussagen mit Status:* Quelle, Verantwortliche, Gültigkeit, Zweitprüfung; Beziehungen stützt, widerspricht, ersetzt. *Gedächtnis* als Ableitung mit Quellenbezug. Löschen pflanzt sich auf alle Ableitungen fort; Ableitungen aus mehreren Quellen werden ungültig, sobald eine davon gelöscht wird, und nach einer Wiederherstellung werden Löschungen erneut angewendet. *Muster aus Mnemosarch:* fester Abfragestand je Abfrage (Daten, Rechte, Löschungen), belegte Textstellen, Herkunft jeder Ableitung, keine Andeutung verborgener Treffer, auch nicht über Zähler. Mnemosarch ist Kandidat für Originale und Volltext; das LLD vergleicht es mit Standardsystemen, ohne feste Abhängigkeit in Stufe 1. | 1 | [R1], [E] ADR-0001, ADR-0003, ADR-0015, [A] |
| K10 | **Modell-Gateway (Übergang 2, F5)** | Ein Weg zu allen Modellen, **anbieteroffen**: beliebig viele kommerzielle Provider und lokal betriebene Modelle. *Modellregister* mit Fähigkeiten (z. B. Text, Reasoning, Code, Bild, Recherche), Preisen, Datenstandort und Qualitätswerten aus eigenen Tests. *Routing* nach Aufgabe, Komplexität, Kosten und Verfügbarkeit, fest vorgegeben oder automatisch (bestes geeignetes bzw. günstigstes erreichbares Modell), mit Ausweichweg bei Ausfall. *Regeln und Budgets* je Bereich, Gruppe und Benutzer. *Datenklasse vor Routing:* Die Richtlinie prüft je Aufruf, ob diese Datenklasse zu diesem Provider darf. *Maskierung* personenbezogener Daten. Kein Aufruf geht am Gateway vorbei. | 1 | [R1], [E] ADR-0007, ADR-0013 |
| K11 | **Handlungs-Gateway (Übergang 3)** | *H1 erklären:* Der Agent meldet eine typisierte Handlung mit Parametern und Zweck an. *H2 entscheiden:* erst die Berechtigung über K03 (Benutzerrecht, Delegation, Zulassung des Agenten), dann das Verhalten nach dem Regelwerk (Muster Actarius). Das Regelwerk besteht aus signierten, versionierten Regeldokumenten mit Eigentümer, Grundcode und drei Stufen (Grundregel, Standard, Ausnahme); eine Ausnahme hebt nie eine Grundregel auf. Ergebnis: erlauben, ablehnen oder vorlegen. *Vorlage:* Ein Mensch, der nicht der Auftraggeber ist, bestätigt mit Begründung. Danach meldet der Agent **neu** an und erhält eine eigene Entscheidung. *H3 freigeben:* Nur bei „erlauben“ stellt K19 das Aktions-Token aus. *H4 ausführen:* Das Gateway prüft die Signatur, berechnet den Parameter-Hash selbst und prüft den Inhalt. Dann prüft es Halt und Uhr, **verbraucht das Token vor der Ausführung**, prüft den Halt erneut und führt aus. Das Token wird erst verbraucht, wenn alle anderen Prüfungen bestanden sind, damit eine fehlerhafte Anfrage kein gültiges Token entwertet (Muster Sigillarch). Nach einem Absturz ist eine Handlung höchstens „ungeklärt“, nie doppelt. Anhalten ist etwas anderes als Ablehnen: Fällt eine Abhängigkeit aus, wird angehalten. Für das Ziel stellt das Gateway einen signierten **Ausführungsbeleg** aus, gebunden an Token, Ziel und Inhalts-Hash. *Benutzerkontext:* Bei Postfach, Dateien und ähnlichen Zielen handelt das Gateway mit einem Token des Benutzers (z. B. OAuth On-Behalf-Of über Entra ID), sonst mit eigenen Zugangsdaten. Agenten erhalten nie Zugangsdaten. Der Weg ist im LLD neu zu entwerfen. *H5 nachprüfen:* Ein Beobachter gleicht die Protokolle der Ziele mit den Tokens ab. Werkzeugklassen werden danach eingeteilt, was das Ziel beweisen kann. Werkzeuge hängen als MCP-Server oder API dahinter. Das Gateway begrenzt, welche persönlichen Gedächtniseinträge in welchen Werkzeugaufruf gelangen. Abgelehnte Inhalte und Befunde gehen an K21. | 2 | [R1], [R2], [E] ADR-0005, ADR-0014, [A] |
| K20 | **Guardians** | Letzte Sperre vor den Zielsystemen; neu entworfen, weil das Vorbild in Actarius im Prozess des Gateways läuft und keine Tokens prüft. *Unabhängig:* eigener Prozess, eigene Konfiguration und eigene Schlüssel; Betrieb getrennt vom Gateway. *Prüft:* Signatur des Aktions-Tokens, den Ausführungsbeleg des Gateways (passen Ziel und Inhalts-Hash?) und den Inhalt gegen die Verbote des Regelwerks. *Darf nur einschränken, nie erlauben.* *Form:* als vorgeschalteter Dienst vor einem Ziel oder als Erweiterung eines (Reverse-)Proxys. Weil ein Proxy nur HTTP sieht und keine typisierte Handlung, braucht es je Protokoll einen Übersetzer (z. B. Microsoft Graph, SMTP, REST eines Zielsystems). *Erkennungsprofil:* Was erkannt wird und was ausdrücklich nicht (z. B. Umschreibungen, Bilder), ist veröffentlicht. *Probe:* Regelmäßige Testhandlungen (z. B. alle 15 Minuten) prüfen, ob der Guardian noch blockiert; eine fehlgeschlagene Probe ist ein Vorfall für K21. *Begrenzungen* wie Sendungen je Agent und Empfänger im Zeitraum. | 2 | [E] ADR-0005, ADR-0014, [A] |

### 2.4 Lernen

| ID | Komponente | Aufgabe | Stufe | Quelle |
|---|---|---|---|---|
| K12 | **Lernschleife** | Vierter Weg neben F, W und H, mit sechs Schritten von L1 Aufzeichnen bis L6 Messen und Zurückrufen (siehe 3.4). Der Erfahrungsspeicher ist ein **eigener Dienst** mit eigenem, pseudonymisiertem Speicher, getrennt von Nachweiskette und Wissensschicht. Der Status „bewährt“ und der automatische Aufstieg werden hier geführt, nicht in der Wissensschicht. Was ein Agent speichert, ist immer als „erzeugt“ gekennzeichnet und braucht eine Quelle; ein Modellvorschlag wird nie selbst „geprüft“, sondern ein Mensch legt eine neue Aussage an. Ergebnisse gehen als Aussagen mit Status in die Wissensschicht (K09) und als versionierte Skills ins Register (K04). | 1 (L1, persönliches Gedächtnis), 2–4 | [R2], [E] ADR-0008, [A] |

### 2.5 Nachweis und Steuerung

Jede Schicht schreibt hierher. Nichts wirkt nach außen ohne Eintrag ([R1]).

| ID | Komponente | Aufgabe | Stufe | Quelle |
|---|---|---|---|---|
| K13 | **Nachweiskette** | Jede Entscheidung, jeder Abruf, jede Handlung, lückenlos verkettet und unabhängig nachprüfbar: Laufnummer und Hash-Kette, **Merkle-Kontrollpunkte**, bezeugt bei einem **qualifizierten Zeitstempeldienst nach eIDAS**. Personenbezogene Teile werden über Schlüssel gelöscht, sodass der Eintrag prüfbar bleibt. Festgehalten wird, *welcher* Gedächtniseintrag verwendet wurde, nicht sein Inhalt. | 1 | [R1], [R2], [E] ADR-0006, [A] |
| K14 | **Notausschalter** | Stoppt Agent, Werkzeug, Handlungstyp, Aufgabe, einzelnes Token oder die ganze Installation. Läuft unabhängig von Entscheidung und Nachweis. Für den Halt der ganzen Installation sind zwei Personen nötig oder eine dokumentierte Prüfung. Die Aufhebung beginnt mit einer Beobachtungsphase. Bleibt die Rückfrage der Übergänge unbeantwortet, halten sie an. | 1 | [R1], [A] |
| K21 | **Meldesystem** | Neuentwicklung, im Vorbild gibt es nur Einzelteile. *Eingänge:* Befunde des Beobachters (H5: Handlung im Ziel ohne passendes Token oder umgekehrt), abgelehnte Inhalte aus K11 und K20, fehlgeschlagene Guardian-Proben, Pflichten mit abgelaufener Frist, Auffälligkeiten aus K15 (z. B. ungewöhnliche Häufung von Ablehnungen eines Agenten). *Verarbeitung:* Bündeln zu Vorfällen, Schweregrad, Zuständigkeit (Eigentümer und verantwortlicher Mensch des Agenten, Eigentümer des Werkzeugs). *Ausgänge:* Nachvalidierung des Agenten im Agent Builder (K08, Tests gegen die gemeldeten Fälle) mit Sperre bis zum Abschluss; Auslösen des Notausschalters (K14) nach Regel; Meldung an den Verantwortlichen. *Grenze:* Gemeldet wird über Agenten und Werkzeuge, nie über die Leistung von Personen (I-12). | 2 | [E] ADR-0005, ADR-0014, [A] |
| K15 | **Beobachtung und Qualität** | Ablaufverfolgung je Anfrage, Messung der Antwortqualität (Zielwerte in 7.1). Nutzung wird nur zusammengefasst ausgewertet. | 1 | [R1], [E] ADR-0009 |
| K16 | **Kosten** | Zuordnung je Agent, Gruppe, Benutzer und Bereich. Budgets mit hartem Stopp, gestaffelt je Gruppe (z. B. Auszubildende, Fachabteilungen, Forschung); Grundlage für das Routing in K10. | 1 | [R1], [E] ADR-0007 |
| K17 | **Mitbestimmung und Datenschutz** | Prüfrolle für Beschäftigtenvertretungen, KI-Steckbrief, Pilotmodus, Auskunft und Löschung mit Nachweis. | 1 | [R1] |
| K18 | **Schlüssel, Paket und Betrieb** | Ein installierbares Paket je Kunde (Container, Kubernetes mit Helm; k3s für Installationen auf einer oder wenigen VMs) für drei Betriebsorte (siehe 7.2). Schlüssel je Installation, auf Wunsch beim Kunden. *Schlüsseldienst* als austauschbare Schnittstelle: signieren, Schlüssel einwickeln (Wrap), vernichten mit signiertem Nachweis; private Schlüssel verlassen ihn nie. Kandidaten sind Sigillarch, Azure Key Vault, ein HSM und OpenBao. Für Tokens nach außen ein klassisches Signaturverfahren (z. B. ES256), weil Fremddienste Post-Quanten-Signaturen oft noch nicht annehmen. Eigener Schlüssel je Benutzer für den persönlichen Speicher, gebündelt in Schlüsselringen, die gemeinsam vernichtet werden können. Automatische, häufige Updates mit Rücknahme. | 1 | [R1], [R2], [E] ADR-0002, ADR-0017, [A] |

---

## 3. Wege durch die Plattform

### 3.1 F: Frage ([R1])

1. **F1 Zugang:** Ein Mensch (Web, Teams) oder ein Agent (MCP) stellt eine Frage.
2. **F2 Anmeldung und Zugriff:** Die Identität wird geprüft. Ein Agent trägt die Delegation seines Benutzers.
3. **F3 Assistent:** nimmt die Frage an.
4. **F4 Abruf:** Die Wissensschicht liefert nur Belege, für die Rechte und Zweck je Treffer geprüft sind. Bei Live-Abruf prüft zusätzlich die Quelle im Namen des Benutzers.
5. **F5 Modell:** Das Modell-Gateway wählt nach Datenklasse, Regel, Budget und Aufgabe ein Modell, und das Modell formuliert.
6. **F6 Antwort:** Die Antwort nennt Quelle und Status. Fehlen Belege oder widersprechen sie sich, enthält sich der Assistent.

Jeder Schritt schreibt einen Eintrag in die Nachweiskette.

### 3.2 W: Wissen ([R1])

W1 bis W3 laufen ständig im Hintergrund:
- **W1:** Konnektoren je Standard übernehmen Inhalte und Zugriffsrechte.
- **W2:** Der Quellenspeicher hält das Original.
- **W3:** Ableitungen werden versioniert erzeugt.

Löschungen pflanzen sich fort.

### 3.3 H: Handlung ([R1], [E] ADR-0004, ADR-0005, ADR-0014)

1. **H1 erklären:** Der Agent meldet eine typisierte Handlung mit Parametern, Ziel und Zweck an, im Namen seines Benutzers. Er weist sich mit dem Schlüssel seiner Laufzeit aus.
2. **Berechtigung (K03):** Hat der Benutzer das Recht? Gibt es eine aktive Delegation genau dieses Benutzers an diesen Agenten, die Aktion und Ressource deckt? Ist der Agent im Register dafür zugelassen? Ist der verantwortliche Mensch aktiv? Verbot schlägt Erlaubnis. Fehlt etwas, wird abgelehnt.
3. **H2 Regelwerk (K11):** Verhaltenskodex und Verbote. Ergebnis: erlauben, ablehnen oder vorlegen, jeweils mit Regelkennung und Katalogversion.
4. **Vorlage:** Ein Mensch, der nicht der Auftraggeber ist, bestätigt mit Begründung. Danach meldet der Agent neu an und durchläuft die Schritte 2 und 3 noch einmal.
5. **H3 Token (K19):** Nur bei „erlauben“ wird das Aktions-Token ausgestellt und im Nachweis versiegelt. Bei Schreibzugriffen ist es an die exakten Parameter gebunden und nur einmal verwendbar.
6. **H4 ausführen (K11):** Das Gateway prüft Signatur, Parameter-Hash und Inhalt, dann Halt und Uhr. Es verbraucht das Token und prüft den Halt erneut. Dann führt es im Benutzerkontext oder mit eigenen Zugangsdaten aus und stellt den Ausführungsbeleg aus.
7. **Guardian (K20):** Unmittelbar vor dem Zielsystem prüft er Token-Signatur, Ausführungsbeleg und Verbote. Er kann nur blockieren.
8. **H5 nachprüfen:** Ein Beobachter gleicht die Protokolle des Zielsystems mit Tokens und Belegen ab.

H5 liefert zugleich das Ergebnis-Signal für die Lernschleife ([R2]). Ablehnungen, Blockaden und Abweichungen gehen an das Meldesystem (K21).

```mermaid
sequenceDiagram
  participant Ag as Agent
  participant G as K11 Handlungs-Gateway
  participant Z as K03 Zugriff
  participant T as K19 Token-Dienst
  participant Gu as K20 Guardian
  participant Ziel as Zielsystem
  Ag->>G: H1 Anmeldung (Typ, Parameter, Ziel, Zweck)
  G->>Z: Benutzerrecht, Delegation, Zulassung?
  Z-->>G: ja / nein
  G->>G: H2 Regelwerk: erlauben / ablehnen / vorlegen
  G->>T: Token anfordern (nur bei erlauben)
  T-->>G: Aktions-Token (signiert, versiegelt)
  G->>G: H4 prüfen, Token verbrauchen, Beleg ausstellen
  G->>Gu: Aufruf mit Token und Ausführungsbeleg
  Gu->>Gu: Signatur, Beleg, Verbote prüfen
  Gu->>Ziel: Ausführung (oder Block)
  Ziel-->>G: Quittung, später Protokolle für H5
```

### 3.4 L: Lernen ([R2])

| Schritt | Inhalt | Beteiligte Komponenten |
|---|---|---|
| L1 Aufzeichnen | Je Lauf: Auftrag, verwendete Belege, Werkzeuge, Zugang (API, MCP), Fehlercodes, Schritte, Iterationen, Entwurfsfassungen, Korrekturen, Ergebnis, Rückmeldung. Jeder Teil trägt seine Herkunft: Handlung des Agenten, Antwort eines Werkzeugs, Rückmeldung des Benutzers oder gelesener Inhalt. Die Plattform zeichnet an den Übergängen auf. | K09–K11, K12, K15 |
| L2 Bewerten | Ein getrennter Lauf nach Abschluss. Es zählen nur Signale von außen: Werkzeugantwort, Umfang der Korrekturen, Entscheidung des Benutzers, Abgleich im Zielsystem (H5). | K12, K11 |
| L3 Verdichten | Zuordnung zu einer Ebene; Bestätigung oder Widerspruch zu vorhandenen Einträgen; sonst ein Vorschlag mit Verweis auf den Lauf. | K12 |
| L4 Prüfen | Aufstieg nur unter den Bedingungen in 4.3; je nach Risiko Freigabe durch einen Verantwortlichen. | K12, K03 |
| L5 Veröffentlichen | Fakten als Aussagen mit Status in K09, Verfahren als versionierte Skills in K04, jeweils mit Geltungsbereich, Verantwortlichem und Ablaufdatum. Ein Schreibzugriff auf geteiltes Wissen ist eine Handlung. | K09, K04, K03 |
| L6 Messen und zurückrufen | Wirkung je Eintrag; was nicht hilft, läuft ab; was falsch ist, wird überall zurückgezogen. Wiederkehrende Fehlschläge gehen an den Verantwortlichen des Werkzeugs. | K12, K15 |

---

## 4. Wissens- und Gedächtnismodell

### 4.1 Vier Status je Eintrag ([R2])

| Status | Bedeutung |
|---|---|
| Maßgeblich | Original aus einem Quellsystem |
| Geprüft | Von einem Verantwortlichen bestätigt |
| Bewährt | Vom System gelernt und durch wiederholten, unabhängigen Erfolg bestätigt |
| Vorschlag | Vom System aus Läufen abgeleitet, noch unbestätigt |

Der Assistent zeigt den Status bei jeder Antwort. Aus einem Vorschlag wird nie stillschweigend „geprüft“.

### 4.2 Drei Ebenen ([R2])

| Ebene | Beispiel | Wer liest | Ab wann es gilt |
|---|---|---|---|
| Unternehmen: Werkzeuge und Verfahren | „Kundendaten kommen über den MCP-Zugang; die API brach bei dieser Abfrage ab“ | Alle Agenten, die das Werkzeug nutzen dürfen | Als Vorschlag sofort, als bewährt nach unabhängigen Erfolgen |
| Team: Wissen über den Kunden | „Kunde G erwartet die Auftragsnummer im Betreff“ | Wer den Kunden sehen darf | Nach Bestätigung durch den Kundenverantwortlichen |
| Benutzer, je Kunde | „Mails an Kunde G förmlich, Liefertermin im ersten Satz“ | Nur der Benutzer und Agenten in seinem Auftrag | Ab der nächsten Mail |
| Benutzer, allgemein | „Kundenmails kurz und mit Stichpunkten“ | Wie oben | Nach demselben Muster bei mehreren Kunden oder nach einer Rückfrage |

Zuordnungsregeln:
- Korrigiert derselbe Benutzer bei mehreren Kunden gleich, ist es sein Stil.
- Korrigieren mehrere Benutzer beim selben Kunden gleich, liegt es am Kunden. Das wird nur an freigegebenen Einträgen erkannt, private Speicher werden nie verglichen.
- Inhalt wandert nur mit Zustimmung des Benutzers nach oben.
- Ablaufmuster ohne Inhalt gehen automatisch nach oben.

Bei Widersprüchen gilt: Verbindliche Vorgaben schlagen persönliche Vorlieben, diese schlagen Empfehlungen, und das Speziellere schlägt das Allgemeinere.

### 4.3 Aufstieg vom Vorschlag ([R2], [E] ADR-0010)

- Es zählen nur Läufe mit einem Signal von außen, von verschiedenen Auftraggebern und an verschiedenen Tagen.
- Maßgeblich ist die Erfolgsquote, wo möglich im Vergleich mit Läufen ohne den Eintrag.
- Jeder Eintrag ist an die Werkzeugversion gebunden und verfällt ohne erneute Bestätigung.
- Ein Fehlschlag stuft zurück. Fehlschlag-Einträge tragen Ursache und Fehlercode und werden nach ihrem Ablauf erneut versucht.
- Geteilte Einträge, die schreibende Handlungen oder Außenwirkung steuern, brauchen den Status „geprüft“.
- Zähler für „hilfreich“ und „schädlich“ je Eintrag; Einträge werden schrittweise ergänzt.
- **Startwerte (je Installation einstellbar):**
  - „bewährt“ nach 5 Erfolgen von 3 Auftraggebern an 3 Tagen
  - zurück auf „Vorschlag“ nach 2 Fehlschlägen oder bei neuer Werkzeugversion
  - Verfall nach 90 Tagen ohne Bestätigung

Auf der persönlichen Ebene gilt eine ausdrückliche Vorgabe des Benutzers sofort. Der Benutzer kann jeden Eintrag einsehen, ändern und löschen.

### 4.4 Zentrale Datenobjekte [Annahme]

| Objekt | Inhalt (grob) | Zuständig |
|---|---|---|
| Identität | Mensch (aus IDM), Dienst oder Agent; Bereich; Agent dreistufig (Definition, Bereitstellung, Laufzeit) mit Pflichtfeldern Eigentümer, verantwortlicher Mensch, Autonomie-Obergrenze, Höchstdauer | K02 |
| Delegation | Delegierender, Agent, Umfang (Aktion und Ressource), Grund, Ablauf, Aufgabe, Prüftermin, Widerruf mit Stichzeitpunkt; bei autonomen Agenten befristet und vorab erteilt | K02 |
| Zugangstoken | Benutzer (`sub`), Handelnder (`act`), Zielgruppe (genau ein Dienst), Umfang, Verweis auf die Delegation, Bindung an den Laufzeitschlüssel, Gültigkeit (Agent ≤ 2 Min., Vermittler ≤ 5 Min.); mehrfach nutzbar bis zum Ablauf; berechtigt nie allein zu einer Handlung | K02 |
| Aktions-Token | Auftraggeber, Agent, Laufzeitschlüssel, Zweck, Handlungstyp, Werkzeug, Ziel, Parameter-Hash (Schreiben) oder Rahmen mit Budget (Lesen), Gültigkeit, Zustand (reserviert, verbraucht, ungültig), Signatur | K19 |
| Ausführungsbeleg | Token-Kennung, Ziel, Inhalts-Hash, Zeitpunkt, Signatur des Gateways | K11, K20 |
| Zugriffsregel | Regeln nach Rolle, Attribut, Beziehung, Zweck | K03 |
| Verhaltensregel | Regeldokument: Stufe (Grundregel, Standard, Ausnahme), Grundcode, Eigentümer, Quelle, betroffene Handlungstypen, Datenklasse; signiert und versioniert | K11, K20 |
| Meldung und Vorfall | Quelle (Gateway, Guardian, Beobachter, Probe, Pflicht, Beobachtung), Agent, Werkzeug, Regel, Schwere, Zuständigkeit, Status der Nachvalidierung | K21 |
| Registereintrag | Typ (Agent, Werkzeug, Skill, Wissensraum, Modell, App), Eigentümer, Zweck, Risikoklasse, Kosten, Version, Freigabestand | K04 |
| Modelleintrag und Routingregel | Provider, Modell, Fähigkeiten, Preis, Datenstandort, Qualitätswerte; Regeln nach Aufgabe, Gruppe, Benutzer, Datenklasse | K10 |
| Budget | Bereich, Gruppe, Benutzer, Agent; Grenze und Verbrauch | K16 |
| Quelle und Original | Inhalt, Zugriffsrechte der Quelle, Herkunft, Standard des Konnektors | K09 (W1, W2) |
| Ableitung | Indexeintrag, Aussage, Glossar- oder Graphknoten, mit Version und Verweis auf das Original | K09 (W3) |
| Aussage | Text, Status, Quelle, Verantwortliche, Gültigkeit, Zweitprüfung, Beziehungen, Geltungsbereich | K09 |
| Gedächtniseintrag | Ebene, Status, Geltungsbereich, Werkzeugversion, Zähler, Ablaufdatum, Verweise auf Läufe | K09, K12 |
| Lauf (Episode) | Aufzeichnung nach L1, pseudonymisiert, mit Herkunft je Teil | K12 |
| Handlung | Anmeldung (Typ, Parameter, Zweck, Ziel), Entscheidung mit Regel- und Katalogversion, Freigabe, Token, Ausführungsbeleg, Ergebnis (inkl. „ungeklärt“), Abgleich | K11 |
| Nachweis-Eintrag und Kontrollpunkt | Verketteter Eintrag; signierter Kontrollpunkt mit eIDAS-Zeitstempel | K13 |

---

## 5. Abhängigkeiten

### 5.1 Was ohne was nicht läuft ([R1], [E])

- Ohne geprüfte Identität kein Zugang, für Menschen wie für Agenten.
- Ohne Delegation durch einen Benutzer handelt kein Agent.
- Ohne Registereintrag läuft kein Agent, kein Werkzeug und kein Modell.
- Ohne Rechteprüfung kein Beleg, ohne Beleg keine Antwort.
- Ohne Aktions-Token und regelkonformen Inhalt keine Handlung; Zugangsdaten hat nur das Gateway.
- Ohne Nachweis kein Übergang: Fällt die Kette aus, wird angehalten.

### 5.2 Komponentenabhängigkeiten [Annahme, abgeleitet]

| Komponente | braucht |
|---|---|
| K01 Zugang | K02, K03, K13 |
| K02 Identität | externes IDM, K18, K13 |
| K03 Zugriffsentscheidung | K02, K13 |
| K19 Token-Dienst | K02 (Zugangstoken), K03, K16, K11 (Entscheidung), K18 (Signaturprozess), K13 |
| K04 Register | K02, K03, K13 |
| K05 Assistent | K01, K03, K09, K10, K13 |
| K06 Agenten-Laufzeit | K02, K03, K04, K09, K10, K11, K13, K14, K16, K19 |
| K07 Abläufe | K04, K06, K11, K13 |
| K08 Agent Builder | K04, K15 |
| K09 Wissensschicht | K02, K03, K13, K18 |
| K10 Modell-Gateway | K03, K04, K13, K16 |
| K11 Handlungs-Gateway | K03, K04, K13, K14, K18, K19, K21 |
| K20 Guardians | Prüfschlüssel von K19 und K11, Verbote aus dem Regelwerk, K13, K21 |
| K12 Lernschleife | K09, K04, K11 (H5), K15, K03, K17 |
| K13 Nachweiskette | K18, eIDAS-Zeitstempeldienst |
| K14 Notausschalter | K13 |
| K21 Meldesystem | K08 (Nachvalidierung), K11, K13, K14, K15, K20 |
| K15 Beobachtung | K13 |
| K16 Kosten | K04, K15 |
| K17 Mitbestimmung, Datenschutz | K09, K12, K13 |
| K18 Schlüssel, Paket, Betrieb | (Basis) |

---

## 6. Übergreifende Regeln (Invarianten)

Diese Regeln gelten für jede Komponente und werden in jedem Low-Level-Design geprüft.

| Nr. | Regel | Quelle |
|---|---|---|
| I-01 | Jeder Aufruf trägt Identität, Auftraggeber und Zweck. | [R1] |
| I-02 | Lesen nur über Übergang 1, Schreiben nur über Übergang 3, Modelle nur über Übergang 2. | [R1] |
| I-03 | Nichts wirkt nach außen ohne Nachweis-Eintrag; fällt die Kette aus, halten die Übergänge an. | [R1] |
| I-04 | Rechte und Zweck werden je Treffer unmittelbar vor der Herausgabe geprüft. | [R1] |
| I-05 | Verbot schlägt Erlaubnis. | [R1] |
| I-06 | Nur Menschen delegieren. Wer einen Auftrag gab, gibt ihn nicht selbst frei. | [R1] |
| I-07 | Eine Agentensitzung hat höchstens zwei von drei: ungeprüfte Eingaben, sensible Daten, Außenwirkung. | [R1] |
| I-08 | Das Original ist maßgeblich; alles andere ist eine versionierte, neu erzeugbare Ableitung. | [R1] |
| I-09 | Löschen pflanzt sich auf alle Ableitungen fort, auch auf gelernte Einträge. | [R1], [R2] |
| I-10 | Gelernt wird nur aus Handlungen, Werkzeugantworten und Rückmeldungen des Benutzers, nie aus gelesenem Inhalt. | [R2] |
| I-11 | Geteiltes Wissen entsteht nie aus einem einzelnen Lauf. | [R2] |
| I-12 | Kein Lernen über Personen. Kennzahlen je Person bleiben im persönlichen Speicher und gehen nur zusammengefasst je Aufgabentyp nach oben. | [R2] |
| I-13 | Der persönliche Speicher ist technisch nur für den Benutzer und Agenten in seinem Auftrag lesbar, auch nicht für Administratoren. | [R2] |
| I-14 | Modellgewichte werden aus der Nutzung nicht verändert. | [R2] |
| I-15 | Bereiche sind hart getrennt; je Installation gibt es genau einen Kunden. | [R1], [E] ADR-0002 |
| I-16 | Ein Agent handelt nie mit eigenen Rechten. Seine wirksamen Rechte sind die Schnittmenge aus drei Grenzen: den Rechten seines Benutzers, dem delegierten Umfang und der Zulassung des Agenten im Register (K04). Die Zulassung begrenzt nur und verleiht nie Rechte. | [E] ADR-0004, ADR-0014 |
| I-17 | Jede Handlung braucht ein gültiges Aktions-Token. Das Gateway verbraucht es vor der Ausführung und stellt einen Ausführungsbeleg aus; der Guardian prüft unabhängig Token-Signatur und Beleg. Ein Token entsteht erst nach Berechtigung, Regelwerk und gegebenenfalls Freigabe. | [E] ADR-0004, ADR-0005, ADR-0014 |
| I-18 | Berechtigung (darf die Aktion?) und Verhalten (darf dieser Inhalt hinaus?) werden getrennt und hintereinander geprüft. | [E] ADR-0005 |
| I-19 | Die Datenklasse entscheidet vor dem Routing, zu welchen Modellen ein Aufruf darf. | [E] ADR-0007 |
| I-20 | Keine Pflicht-Abhängigkeit von Diensten eines bestimmten Cloud-Anbieters; jede Komponente läuft als Container an allen drei Betriebsorten. | [E] ADR-0002 |
| I-21 | Jede Verbindung zwischen Komponenten ist vor dem Code sprachneutral als Vertrag beschrieben (z. B. OpenAPI, Protobuf, AsyncAPI). | [E] ADR-0001 |

---

## 7. Querschnitt

### 7.1 Zielwerte für den Pilot ([E] ADR-0009)

| Kennzahl | Zielwert |
|---|---|
| Antworten mit Beleg und Status | 100 % (Regel) |
| Richtige Enthaltung bei fehlenden oder widersprüchlichen Belegen | ≥ 90 % |
| Korrekte, belegte Antworten auf dem Testsatz | ≥ 80 % zum Start, ≥ 90 % nach drei Monaten |
| Rechteverletzungen im Abruf | 0 |
| Lücken in der Nachweiskette | 0 |
| Antwortzeit des Assistenten, 95. Perzentil | ≤ 8 Sekunden |
| Nutzung | nur je Aufgabentyp, nie je Person |

Gemessen wird auf einem Demo-Datenbestand mit Testsatz.

### 7.2 Betrieb ([E] ADR-0002)

| Betriebsort | Wer betreibt | Passt für |
|---|---|---|
| A. Im Azure-Tenant des Kunden (Managed Application oder Helm auf AKS bzw. VMs) | Wir mit begrenztem Zugriff oder der Kunde | Kunden mit Microsoft 365 und Azure |
| B. Im Rechenzentrum des Kunden oder in einer anderen Cloud | Der Kunde oder ein Partner | Regulierte Kunden, Behörden |
| C. Von uns betrieben in einer europäischen Cloud, eine Installation je Kunde | Wir | Kunden ohne eigenen Betrieb; Pilot und Demo |

### 7.3 Weitere Festlegungen

| Thema | Festlegung | Quelle |
|---|---|---|
| Recht | Träger ist die INIDIN OÜ (Estland). Rechtsrahmen sind estnisches Recht und EU-Recht (DSGVO, KI-Verordnung, NIS2, Cyber Resilience Act, Data Act). Nationales Recht der Kunden, etwa zur Mitbestimmung, unterstützt die Plattform über K17. | Steckbrief |
| Lizenz | AGPL-3.0, dauerhaft, ohne Zweitlizenz und ohne CLA. Der Quellcode auch der eigenen Instanzen wird Kunden bereitgestellt. Abhängigkeiten nur nach Positivliste (MIT, BSD, Apache-2.0, MPL-2.0, LGPL, GPL-3.0, AGPL-3.0), automatisch geprüft. Beiträge mit DCO (vorgeschlagen). Code aus Custos, Actarius und Mnemosarch (ebenfalls AGPL-3.0, gleicher Eigentümer) darf übernommen werden; übernommene Teile nennen Herkunft und Commit. Ob ein Produkt eingebunden oder sein Muster portiert wird, ist eine Architekturentscheidung je Komponente. | [E] ADR-0011, ADR-0016 |
| Sprachen | Je Komponente die Sprache, die für den Anwendungsfall am besten passt; Wahl und Begründung im LLD der Komponente. | [E] ADR-0001 |
| Datenhaltung | Getrennte Spezialsysteme je Zweck ab Tag 1 (u. a. Originale, Volltext, Vektoren, Graph, Metadaten, Nachweiskette, Erfahrungsspeicher). Die konkreten Systeme wählen die LLDs von K09, K12 und K13. Die Eigenentwicklung Mnemosarch wird für Spezialfälle geprüft. | [E] ADR-0001 |
| Sicherheit | Abgeschottete Sitzungen, kurzlebige Aktions-Tokens, Regelwerk im Gateway, Guardians, Notausschalter, Meldesystem, Schutz des Gedächtnisses | [R1], [R2], [E] |
| Datenschutz | Maskierung am Modell-Gateway, Datenklasse vor Routing, pseudonymisierter Erfahrungsspeicher, Auskunft und Löschung mit Nachweis | [R1], [R2], [E] |
| Protokolle | MCP, A2A, REST am Zugang; Teams-Bot; MCP oder API für Werkzeuge; OIDC, SAML, SCIM für das IDM; MCP, OpenAPI, OData, Microsoft Graph, WebDAV, IMAP, Git, S3 für Quellen | [R1], [E] ADR-0015 |

---

## 8. Entscheidungen, Prüfungen und offene Fragen

Die Entscheidungen sind als [ADRs](entscheidungen/) festgehalten (ADR-0001 bis ADR-0017).

**Erledigte Prüfungen** (Analyse [A] vom 14.12.2026, Keyportis und Sigillarch als Nachträge):

| Nr. | Prüfung | Ergebnis |
|---|---|---|
| P-01 | Custos | Muster für K02 (dreistufiger Agent, Delegation, Aufsicht) und Felder für K19 (`capability.v1`, dort nur als Vertrag) |
| P-02 | Actarius | Muster für K11, K13, K14 und den Lebenszyklus von K19 (Grant). K20 und K21 sind neu zu entwerfen. |
| P-03 | Mnemosarch | Muster für K09 und K12; Kandidat für Originale und Volltext, nicht für Graph oder Vektoren; nur ein Knoten |
| P-04 | Keyportis | Ersetzt K19 nicht, sondern deckt die Stufe davor ab (Zugangstoken). Muster für K02 (Token-Tausch, Zielgruppen, strenge Delegationsprüfung), für K01 und K09 (Vermittler-Muster am MCP-Server), für K18 und K19 (getrennter Signaturprozess) und für K13 (ohne Protokoll keine Ausgabe). Nicht eingebunden: keine Anbindung externer IDMs, Delegation ohne echte Quelle. Das LLD von K02 vergleicht Keyportis mit Keycloak. |
| P-05 | Sigillarch | Schlüsselverwaltung (KMS), kein Aussteller für Aktions-Tokens. Kandidat für den Schlüsseldienst in K18 und Signierer für K02, K11, K13 und K19; Vorbild für O-04 und für den Verbrauch des Einmalwerts zuletzt. Grenze: nur für eigene VMs gebaut, kein Kubernetes-Paket, kein HSM. |

**Geklärte Punkte** (14.12.2026, [ADR-0017](entscheidungen/ADR-0017.md)):

| Nr. | Frage | Ergebnis |
|---|---|---|
| O-01 | Regelwerk mit vorhandener Regelsprache auswerten? | Ja. Regeldokumente bleiben das Format, OPA/Rego ist die Auswertung (K11, K20). |
| O-02 | Wohin mit Berechtigungsnahem aus dem Actarius-Regelwerk? | Rollen wie `payment.approve` → K03; Tageslimits und Lesebudgets → K16; Inhaltsregeln bleiben in K11. Prüfreihenfolge K03 → K16 → K11 → Token (K19). |
| O-05 | Lizenzdateien in Custos, Actarius und Mnemosarch | Alle vier Repos (mit Keyportis) haben eine `LICENSE` mit AGPL-3.0 (geprüft in [A]). Noch zu berichtigen: `Cargo.toml` in Mnemosarch (nennt Apache-2.0) und `package.json` in Keyportis (nennt UNLICENSED). |

**Offene Punkte vor den Low-Level-Designs:**

| Nr. | Frage | Betrifft |
|---|---|---|
| O-03 | Ausführung im Benutzerkontext (OAuth On-Behalf-Of über Entra ID) ist ohne Vorbild, auch Keyportis tauscht nur eigene Tokens; im LLD von K11 neu zu entwerfen. Dazu gehört, wie ein an einen Schlüssel gebundenes Benutzertoken getauscht wird, ohne die Bindung zu verlieren. | K11, K02 |
| O-04 | Nachweisliches Löschen über Schlüsselvernichtung: **Vorbild vorhanden** (Sigillarch vernichtet mit signiertem Zertifikat und nennt das Datum, ab dem keine Sicherung den Schlüssel mehr enthält). Im LLD von K18 zu prüfen: ob Key Vault oder HSM beim Kunden einen gleichwertigen Nachweis liefern; Anbindung in Mnemosarch (`mn-sigillarch`) anpassen. | K13, K18, I-09 |

---

## 9. Nächste Schritte: Dokumentstruktur je Komponente

Für jede Komponente K01 bis K21 entstehen zwei Dokumente:

```
docs/
  00-projektsteckbrief.md
  01-high-level-design.md
  02-schnittstellenkatalog.md        alle Verbindungen als Verträge (I-21)
  entscheidungen/                    ADRs
  komponenten/
    K01-zugang/
      hld.md   Zweck, Verantwortung, Grenzen, Schnittstellen, Abhängigkeiten, Invarianten
      lld.md   Datenmodell, APIs mit Schemas, Abläufe, Fehlerfälle, Sicherheit, Tests, Betrieb
    …
```

Vorgeschlagene Reihenfolge, nach Baustufe 1 und den Abhängigkeiten:

1. K18 Schlüssel, Paket und Betrieb
2. K13 Nachweiskette
3. K02 Identität
4. K03 Zugriffsentscheidung
5. K09 Wissensschicht (mit Vergleich Mnemosarch gegen Standardsysteme)
6. K10 Modell-Gateway und K16 Kosten
7. K05 Assistent
8. K01 Zugang (Web, Teams, MCP, REST)
9. K12 Lernschleife (L1 und persönliches Gedächtnis)
10. K14 Notausschalter, K15 Beobachtung, K17 Mitbestimmung und Datenschutz
11. Stufe 2: K19 und K11 gemeinsam (nach O-03), K20, K21, K04, K06, K07, K08

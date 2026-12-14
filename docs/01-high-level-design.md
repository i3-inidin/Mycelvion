# High-Level-Design Mycelvion

| | |
|---|---|
| **Stand** | 14.12.2026, Entwurf 0.2 |
| **Grundlagen** | [R1] Architekturbild A4 (14.12.2026)<br>[R2] Bericht „Wissensgewinnung und lernendes System“ (14.12.2026)<br>[E] Entscheidungen [ADR-0001 bis ADR-0013](entscheidungen/) (14.12.2026) |
| **Zweck** | Gesamtbild der Plattform: Komponenten, Grenzen, Datenflüsse, Abhängigkeiten und Regeln. Grundlage für ein eigenes High-Level- und Low-Level-Design je Komponente. |

Kennzeichnung: Was direkt aus [R1], [R2] oder einer Entscheidung [E] stammt, ist mit der Quelle markiert. **[Annahme]** markiert Ergänzungen, die in den Grundlagen nicht stehen und im Low-Level-Design zu bestätigen sind.

**Änderungen gegenüber 0.1:**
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
| K02 | **Identität (F2)** | *Menschen:* Benutzer und Gruppen kommen aus einem externen IDM über OIDC, SAML und SCIM, unabhängig vom Produkt (z. B. Entra ID, Google Workspace, Keycloak); eine eigene Anmeldung mit Passkeys bleibt möglich. *Verzeichnis:* Menschen, Dienste und Agenten sind Identitäten; Bereiche sind hart getrennt. *Agentenidentität* (Muster Custos, portiert): Jeder Agent hat einen Eigentümer, einen verantwortlichen Menschen und eine Autonomie-Obergrenze; fällt der Mensch weg, stoppt der Agent. *Delegation:* Nur Menschen delegieren. Ein Agent handelt **immer im Kontext eines Benutzers und nur mit von ihm delegierten Rechten, nie mit eigenen**. Seine wirksamen Rechte sind die Schnittmenge aus den Rechten des Benutzers und dem delegierten Umfang. | 1 | [R1], [E] ADR-0004 |
| K03 | **Zugriffsentscheidung (F2)** | Eine Stelle entscheidet, wer was sehen und welche Aktion anstoßen darf, nach Rolle, Attribut, Beziehung und Zweck. Verbot schlägt Erlaubnis. Entschieden wird hier, durchgesetzt an den Übergängen. Sie regelt die **Berechtigung**, nicht den Inhalt einer Handlung (der gehört zum Regelwerk in K11). | 1 | [R1], [E] ADR-0005 |
| K19 | **Token-Dienst** | Stellt für jede angemeldete Aktion eines Agenten ein Aktions-Token aus, sofern K03 zustimmt. Das Token gilt Sekunden bis wenige Minuten und legt Auftraggeber, Agent, Zweck, erlaubte Werkzeuge, Ziel und Parameterrahmen fest. Gateways und Guardians lassen nur zu, was das Token deckt. Vorbild sind die Delegation aus Custos und die kurzlebigen Geheimnisse eines Dienstes wie OpenBao. | 2 | [E] ADR-0004 |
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
| K09 | **Wissensschicht (Übergang 1)** | *W1 Konnektoren* je offenem Standard statt je Produkt: MCP, REST mit OpenAPI, OData, WebDAV, IMAP, Git und S3 in Stufe 1; Sonderwege wie Browser-Automatisierung für Altsysteme ab Stufe 2. Zugriffsrechte werden übernommen, entweder durch Live-Abruf im Namen des Benutzers (OAuth On-Behalf-Of, die Quelle prüft selbst) oder durch Indexierung nur mit Rechteangabe. *W2 Quellenspeicher:* Das Original ist maßgeblich. *W3 Ableitungen:* Volltext- und Vektorindex, Aussagen, Glossar und Graph, versioniert und neu erzeugbar, in getrennten Spezialsystemen je Zweck. *F4 Abruf:* Rechte und Zweck werden je Treffer unmittelbar vor der Herausgabe geprüft; Verweigertes bleibt unsichtbar. *Aussagen mit Status:* Quelle, Verantwortliche, Gültigkeit, Zweitprüfung; Beziehungen stützt, widerspricht, ersetzt. *Gedächtnis* als Ableitung mit Quellenbezug. Löschen pflanzt sich auf alle Ableitungen fort. | 1 | [R1], [E] ADR-0001, ADR-0003 |
| K10 | **Modell-Gateway (Übergang 2, F5)** | Ein Weg zu allen Modellen, **anbieteroffen**: beliebig viele kommerzielle Provider und lokal betriebene Modelle. *Modellregister* mit Fähigkeiten (z. B. Text, Reasoning, Code, Bild, Recherche), Preisen, Datenstandort und Qualitätswerten aus eigenen Tests. *Routing* nach Aufgabe, Komplexität, Kosten und Verfügbarkeit, fest vorgegeben oder automatisch (bestes geeignetes bzw. günstigstes erreichbares Modell), mit Ausweichweg bei Ausfall. *Regeln und Budgets* je Mandant, Gruppe und Benutzer. *Datenklasse vor Routing:* Die Richtlinie prüft je Aufruf, ob diese Datenklasse zu diesem Provider darf. *Maskierung* personenbezogener Daten. Kein Aufruf geht am Gateway vorbei. | 1 | [R1], [E] ADR-0007, ADR-0013 |
| K11 | **Handlungs-Gateway (Übergang 3)** | *H1 erklären:* Der Agent meldet eine typisierte Handlung an. *H2 entscheiden:* Erst die Berechtigung, also ein gültiges Aktions-Token von K19. Dann das Verhalten nach dem Regelwerk (Muster Actarius): Verhaltenskodex und Verbote, signiert je Mandant, etwa „keine IBAN und keine Kundendaten per Mail nach außen“. Ergebnis: erlauben, blockieren oder einem Menschen vorlegen. *H3 freigeben:* an das Token gebunden, einmalig, kurz gültig. *H4 ausführen:* Nur das Gateway hält die Zugangsdaten der Zielsysteme; der Inhalt wird gegen das Regelwerk geprüft. *H5 nachprüfen:* Abgleich mit den Protokollen des Zielsystems. *Vorlage:* Ein Mensch entscheidet mit Begründung; wer den Auftrag gab, gibt ihn nicht selbst frei. Werkzeuge hängen als MCP-Server oder API dahinter. Das Gateway begrenzt, welche persönlichen Gedächtniseinträge in welchen Werkzeugaufruf gelangen. Auffälliges geht an K21. | 2 | [R1], [R2], [E] ADR-0005 |
| K20 | **Guardians** | Letzte Sperre vor den Zielsystemen, außerhalb des Gateways: als vorgeschalteter Dienst oder auf (Reverse-)Proxies. Sie fangen Aktionen ab, die gegen das Regelwerk verstoßen oder kein gültiges Token tragen, aber das Gateway überwunden haben, und melden sie an K21. | 2 | [E] ADR-0005 |

### 2.4 Lernen

| ID | Komponente | Aufgabe | Stufe | Quelle |
|---|---|---|---|---|
| K12 | **Lernschleife** | Vierter Weg neben F, W und H, mit sechs Schritten von L1 Aufzeichnen bis L6 Messen und Zurückrufen (siehe 3.4). Der Erfahrungsspeicher ist ein **eigener Dienst** mit eigenem, pseudonymisiertem Speicher, getrennt von Nachweiskette und Wissensschicht. Ergebnisse gehen als Aussagen mit Status in die Wissensschicht (K09) und als versionierte Skills ins Register (K04). | 1 (L1, persönliches Gedächtnis), 2–4 | [R2], [E] ADR-0008 |

### 2.5 Nachweis und Steuerung

Jede Schicht schreibt hierher. Nichts wirkt nach außen ohne Eintrag ([R1]).

| ID | Komponente | Aufgabe | Stufe | Quelle |
|---|---|---|---|---|
| K13 | **Nachweiskette** | Jede Entscheidung, jeder Abruf, jede Handlung, lückenlos verkettet und unabhängig nachprüfbar. Signierte Kontrollpunkte der Hash-Kette werden bei einem **qualifizierten Zeitstempeldienst nach eIDAS** bezeugt. Festgehalten wird, *welcher* Gedächtniseintrag verwendet wurde, nicht sein Inhalt. | 1 | [R1], [R2], [E] ADR-0006 |
| K14 | **Notausschalter** | Stoppt Agent, Werkzeug, Handlungstyp oder Bereich. Bleibt die Rückfrage der Übergänge unbeantwortet, halten sie an. | 1 | [R1] |
| K21 | **Meldesystem** | Nimmt Meldungen von K11, K20 und K15 über auffällige oder fehlerhafte Agentenaktivität an, bewertet sie, stößt die Nachvalidierung des Agenten an und kann K14 auslösen. | 2 | [E] ADR-0005 |
| K15 | **Beobachtung und Qualität** | Ablaufverfolgung je Anfrage, Messung der Antwortqualität (Zielwerte in 7.1). Nutzung wird nur zusammengefasst ausgewertet. | 1 | [R1], [E] ADR-0009 |
| K16 | **Kosten** | Zuordnung je Agent, Gruppe, Benutzer und Mandant. Budgets mit hartem Stopp, gestaffelt je Gruppe (z. B. Auszubildende, Fachabteilungen, Forschung); Grundlage für das Routing in K10. | 1 | [R1], [E] ADR-0007 |
| K17 | **Mitbestimmung und Datenschutz** | Prüfrolle für Beschäftigtenvertretungen, KI-Steckbrief, Pilotmodus, Auskunft und Löschung mit Nachweis. | 1 | [R1] |
| K18 | **Schlüssel, Paket und Betrieb** | Ein installierbares Paket je Kunde (Container, Kubernetes mit Helm; k3s für Installationen auf einer oder wenigen VMs) für drei Betriebsorte (siehe 7.2). Schlüssel je Installation, auf Wunsch beim Kunden (z. B. Key Vault oder HSM). Eigener Schlüssel je Benutzer für den persönlichen Speicher. Automatische, häufige Updates mit Rücknahme. | 1 | [R1], [R2], [E] ADR-0002 |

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

### 3.3 H: Handlung ([R1], [E] ADR-0004, ADR-0005)

1. **H1 erklären:** Der Agent meldet eine typisierte Handlung an, im Namen seines Benutzers.
2. **Token:** Der Token-Dienst (K19) fragt K03: Darf dieser Benutzer diese Aktion ausführen, und hat er sie an diesen Agenten delegiert? Wenn ja, stellt er ein Aktions-Token aus, das Sekunden bis Minuten gilt und Werkzeug, Ziel und Parameterrahmen festlegt.
3. **H2 entscheiden:** Das Gateway prüft das Token und dann den Inhalt gegen das Regelwerk. Ergebnis: erlauben, blockieren oder vorlegen. Bei „vorlegen“ entscheidet ein Mensch, der nicht der Auftraggeber ist.
4. **H3 freigeben:** einmalig und an das Token gebunden.
5. **H4 ausführen:** Das Gateway führt mit seinen eigenen Zugangsdaten aus, im Benutzerkontext.
6. **Guardian (K20):** prüft unmittelbar vor dem Zielsystem erneut Token und Regelwerk.
7. **H5 nachprüfen:** Abgleich mit den Protokollen des Zielsystems.

H5 liefert zugleich das Ergebnis-Signal für die Lernschleife ([R2]). Auffälligkeiten gehen an das Meldesystem (K21).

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
- **Startwerte (je Mandant einstellbar):**
  - „bewährt“ nach 5 Erfolgen von 3 Auftraggebern an 3 Tagen
  - zurück auf „Vorschlag“ nach 2 Fehlschlägen oder bei neuer Werkzeugversion
  - Verfall nach 90 Tagen ohne Bestätigung

Auf der persönlichen Ebene gilt eine ausdrückliche Vorgabe des Benutzers sofort. Der Benutzer kann jeden Eintrag einsehen, ändern und löschen.

### 4.4 Zentrale Datenobjekte [Annahme]

| Objekt | Inhalt (grob) | Zuständig |
|---|---|---|
| Identität | Mensch (aus IDM), Dienst oder Agent; Bereich; bei Agenten Eigentümer, verantwortlicher Mensch, Autonomie-Obergrenze | K02 |
| Delegation | Benutzer, Agent, delegierter Umfang, Zweck, Gültigkeit; bei autonomen Agenten befristet und vorab erteilt | K02 |
| Aktions-Token | Auftraggeber, Agent, Zweck, Werkzeug, Ziel, Parameterrahmen, Gültigkeit (Sekunden bis Minuten), Signatur | K19 |
| Zugriffsregel | Regeln nach Rolle, Attribut, Beziehung, Zweck | K03 |
| Verhaltensregel | Kodex oder Verbot, Geltungsbereich (Werkzeug, Handlungstyp, Datenklasse), signiert je Mandant | K11, K20 |
| Meldung | Quelle (Gateway, Guardian, Beobachtung), Agent, Regel, Schwere, Status der Nachvalidierung | K21 |
| Registereintrag | Typ (Agent, Werkzeug, Skill, Wissensraum, Modell, App), Eigentümer, Zweck, Risikoklasse, Kosten, Version, Freigabestand | K04 |
| Modelleintrag und Routingregel | Provider, Modell, Fähigkeiten, Preis, Datenstandort, Qualitätswerte; Regeln nach Aufgabe, Gruppe, Benutzer, Datenklasse | K10 |
| Budget | Mandant, Gruppe, Benutzer, Agent; Grenze und Verbrauch | K16 |
| Quelle und Original | Inhalt, Zugriffsrechte der Quelle, Herkunft, Standard des Konnektors | K09 (W1, W2) |
| Ableitung | Indexeintrag, Aussage, Glossar- oder Graphknoten, mit Version und Verweis auf das Original | K09 (W3) |
| Aussage | Text, Status, Quelle, Verantwortliche, Gültigkeit, Zweitprüfung, Beziehungen, Geltungsbereich | K09 |
| Gedächtniseintrag | Ebene, Status, Geltungsbereich, Werkzeugversion, Zähler, Ablaufdatum, Verweise auf Läufe | K09, K12 |
| Lauf (Episode) | Aufzeichnung nach L1, pseudonymisiert, mit Herkunft je Teil | K12 |
| Handlung | Typ, Parameter, Ziel, Token, Entscheidung, Freigabe, Ergebnis, Abgleich | K11 |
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
| K19 Token-Dienst | K02, K03, K18, K13 |
| K04 Register | K02, K03, K13 |
| K05 Assistent | K01, K03, K09, K10, K13 |
| K06 Agenten-Laufzeit | K02, K03, K04, K09, K10, K11, K13, K14, K16, K19 |
| K07 Abläufe | K04, K06, K11, K13 |
| K08 Agent Builder | K04, K15 |
| K09 Wissensschicht | K02, K03, K13, K18 |
| K10 Modell-Gateway | K03, K04, K13, K16 |
| K11 Handlungs-Gateway | K03, K04, K13, K14, K18, K19, K21 |
| K20 Guardians | K19 (Token-Prüfung), Regelwerk aus K11, K13, K21 |
| K12 Lernschleife | K09, K04, K11 (H5), K15, K03, K17 |
| K13 Nachweiskette | K18, eIDAS-Zeitstempeldienst |
| K14 Notausschalter | K13 |
| K21 Meldesystem | K13, K14 |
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
| I-16 | Ein Agent handelt nie mit eigenen Rechten, sondern nur mit der Schnittmenge aus den Rechten seines Benutzers und dem delegierten Umfang. | [E] ADR-0004 |
| I-17 | Jede Handlung braucht ein gültiges Aktions-Token; Gateway und Guardian prüfen es unabhängig voneinander. | [E] ADR-0004, ADR-0005 |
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
| Lizenz | AGPL-3.0, dauerhaft, ohne Zweitlizenz und ohne CLA. Der Quellcode auch der eigenen Instanzen wird Kunden bereitgestellt. Abhängigkeiten nur nach Positivliste (MIT, BSD, Apache-2.0, MPL-2.0, LGPL, GPL-3.0, AGPL-3.0), automatisch geprüft. Beiträge mit DCO (vorgeschlagen). | [E] ADR-0011 |
| Sprachen | Je Komponente die Sprache, die für den Anwendungsfall am besten passt; Wahl und Begründung im LLD der Komponente. | [E] ADR-0001 |
| Datenhaltung | Getrennte Spezialsysteme je Zweck ab Tag 1 (u. a. Originale, Volltext, Vektoren, Graph, Metadaten, Nachweiskette, Erfahrungsspeicher). Die konkreten Systeme wählen die LLDs von K09, K12 und K13. Die Eigenentwicklung Mnemosarch wird für Spezialfälle geprüft. | [E] ADR-0001 |
| Sicherheit | Abgeschottete Sitzungen, kurzlebige Aktions-Tokens, Regelwerk im Gateway, Guardians, Notausschalter, Meldesystem, Schutz des Gedächtnisses | [R1], [R2], [E] |
| Datenschutz | Maskierung am Modell-Gateway, Datenklasse vor Routing, pseudonymisierter Erfahrungsspeicher, Auskunft und Löschung mit Nachweis | [R1], [R2], [E] |
| Protokolle | MCP, A2A, REST am Zugang; Teams-Bot; MCP oder API für Werkzeuge; OIDC, SAML, SCIM für das IDM; MCP, OpenAPI, OData, WebDAV, IMAP, Git, S3 für Quellen | [R1], [E] |

---

## 8. Getroffene Entscheidungen und offene Prüfungen

Die Entscheidungen E-01 bis E-13 sind getroffen und als [ADRs](entscheidungen/) festgehalten. Vor den jeweiligen Low-Level-Designs stehen noch drei Prüfungen aus:

| Nr. | Prüfung | Betrifft |
|---|---|---|
| P-01 | Code von **Custos** lesen: Agentenidentität, Delegation, Ausgabe kurzlebiger Tokens | K02, K19 |
| P-02 | Code von **Actarius** lesen: Regelwerk, Gateway-Prüfung, Meldesystem, Guardians | K11, K20, K21 |
| P-03 | Code von **Mnemosarch** lesen: Eignung für Spezialfälle der Datenhaltung | K09, K12 |

Dafür ist Lesezugriff auf die jeweiligen Repositories nötig. Übernommen werden Arbeitsweisen, nicht die Produkte selbst.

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
3. K02 Identität (nach P-01)
4. K03 Zugriffsentscheidung
5. K09 Wissensschicht (nach P-03)
6. K10 Modell-Gateway und K16 Kosten
7. K05 Assistent
8. K01 Zugang (Web, Teams, MCP, REST)
9. K12 Lernschleife (L1 und persönliches Gedächtnis)
10. K14 Notausschalter, K15 Beobachtung, K17 Mitbestimmung und Datenschutz
11. Stufe 2: K19 und K11 (nach P-01, P-02), K20, K21, K04, K06, K07, K08

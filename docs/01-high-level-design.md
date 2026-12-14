# High-Level-Design Mycelvion

| | |
|---|---|
| **Stand** | 14.12.2026, Entwurf 0.1 |
| **Grundlagen** | [R1] Architekturbild A4 (14.12.2026), [R2] Bericht „Wissensgewinnung und lernendes System“ (14.12.2026) |
| **Zweck** | Gesamtbild der Plattform: Komponenten, Grenzen, Datenflüsse, Abhängigkeiten und Regeln. Grundlage für ein eigenes High-Level- und Low-Level-Design je Komponente. |

Kennzeichnung: Was direkt aus [R1] oder [R2] stammt, ist mit der Quelle markiert. **[Annahme]** markiert Ergänzungen, die in den Grundlagen nicht stehen und vor dem Low-Level-Design bestätigt werden müssen.

---

## 1. Systemkontext

Die Plattform berührt die Außenwelt an genau drei Übergängen: Wissen, Modelle und Handlungen. Menschen und Agenten kommen durch dieselbe Tür ([R1]).

```mermaid
flowchart TB
  subgraph Nutzer["Eingang 1"]
    M[Menschen<br/>Web, Chat, Teams/Slack, eingebettet]
    A[KI-Agenten<br/>eigene und fremde, MCP, A2A, API]
    T[Auslöser<br/>Zeitpläne, Webhooks, Ereignisse]
  end
  AV[Aufsicht und Verwaltung<br/>Admins, Revision, Betriebsrat, Datenschutz]

  subgraph P["Plattform"]
    Z[F1 Zugang] --> IR[F2 Identität und Richtlinie]
    IR --> RM[Register und Marktplatz]
    RM --> AR[Arbeit: Assistent, Agenten-Laufzeit,<br/>Abläufe und Standard-Apps, Agent Builder]
    AR --> U1[Übergang 1<br/>Wissensschicht]
    AR --> U2[Übergang 2<br/>Modell-Gateway]
    AR --> U3[Übergang 3<br/>Handlungs-Gateway]
    AR -.-> LS[Lernschleife]
    NS[Nachweis und Steuerung]
  end

  M & A & T --> Z
  AV --> NS
  Q[Quellsysteme] -- "Eingang 2: Inhalte und Rechte" --> U1
  U2 <--> MO[Modelle<br/>EU oder selbst betrieben]
  U3 -- "Ausgang 2: Handlungen" --> ZS[Zielsysteme]
  ZS -. "Protokolle für den Abgleich" .-> U3
  Z -- "Ausgang 1: Antworten, Ergebnisse" --> M & A
  NS -- "Ausgang 3: Nachweise, Export" --> EX[Nachweise und Export]
```

| Grenze | Richtung | Inhalt | Quelle |
|---|---|---|---|
| Eingang 1 | herein | Fragen, Aufträge, Agentenaufrufe, Ereignisse | [R1] |
| Eingang 2 | herein | Inhalte und Zugriffsrechte der Quellsysteme, laufend | [R1] |
| Ausgang 1 | hinaus | Antworten mit Quelle und Status (F6), Ergebnisse | [R1] |
| Ausgang 2 | hinaus | Handlungen in Zielsystemen | [R1] |
| Ausgang 3 | hinaus | Nachweise, Prüfpaket, vollständiger Datenexport | [R1] |
| Modelle | beide | Modellaufrufe, nur über das Modell-Gateway | [R1] |
| Aufsicht | herein | Regeln, Freigaben, Halt | [R1] |

---

## 2. Bausteine

Die Kennungen K01 bis K18 sind die Einheiten, für die später je ein eigenes High-Level- und Low-Level-Design entsteht.

### 2.1 Zugang und Vertrauen

| ID | Komponente | Aufgabe | Quelle |
|---|---|---|---|
| K01 | **Zugang (F1)** | Eine Tür für alle: Oberflächen für Menschen (Web, Chat, eingebettet) und Schnittstellen für Agenten (MCP-Server, A2A, REST). Für beide gelten dieselben Regeln. | [R1] |
| K02 | **Identität (F2)** | *Anmeldung:* eigene Anmeldung mit Passkeys oder SSO; ein vorgelagertes IDM wird über OIDC, SAML oder SCIM eingebunden. *Verzeichnis:* Menschen, Dienste und Agenten sind gleichrangige Identitäten; Mandanten und Bereiche sind hart getrennt. *Agentenidentität:* Eigentümer, verantwortlicher Mensch und Autonomie-Obergrenze je Agent; fällt der Mensch weg, stoppt der Agent. *Delegation:* Nur Menschen delegieren; Tokens sind kurzlebig, zweckgebunden und nennen Auftraggeber und Agent. | [R1] |
| K03 | **Richtlinienentscheidung (F2)** | Eine Stelle entscheidet nach Rolle, Attribut, Beziehung und Zweck. Verbot schlägt Erlaubnis. Entschieden wird hier, durchgesetzt an den Übergängen. | [R1] |
| K04 | **Register und Marktplatz** | Ein Katalog für Menschen und Agenten: Agenten, Werkzeuge, Skills, Wissensräume, Modelle und Apps, je mit Eigentümer, Zweck, Risikoklasse und Kosten. Nur Eingetragenes und Freigegebenes läuft. Zuerst ein interner Katalog, später ein Marktplatz über Kundengrenzen mit Angeboten Dritter. Gelernte Verfahren werden hier als versionierte Skills geführt. | [R1], [R2] |

### 2.2 Arbeit

| ID | Komponente | Aufgabe | Quelle |
|---|---|---|---|
| K05 | **Assistent (F3)** | Beantwortet Fragen nur aus freigegebenen Belegen, nennt Quelle und Status und enthält sich, wenn Belege fehlen oder sich widersprechen. | [R1], [R2] |
| K06 | **Agenten-Laufzeit** | Jede Sitzung läuft abgeschottet, delegiert oder autonom. Höchstens zwei von drei zugleich: ungeprüfte Eingaben, sensible Daten, Außenwirkung. | [R1] |
| K07 | **Abläufe und Standard-Apps** | Auslöser, Schritte und Freigaben durch Menschen. Standard-Apps werden angebunden, nicht nachgebaut. | [R1] |
| K08 | **Agent Builder** | Vorlagen, Tests und Qualitätsmessung. Veröffentlicht wird in das Register, nie direkt in den Betrieb. | [R1] |

Zwischen der Arbeit und den Übergängen gilt: **Jeder Aufruf trägt Identität, Auftraggeber und Zweck** ([R1]).

### 2.3 Übergänge

| ID | Komponente | Aufgabe | Quelle |
|---|---|---|---|
| K09 | **Wissensschicht (Übergang 1)** | *W1 Konnektoren* übernehmen Inhalt und Zugriffsrechte der Quelle. *W2 Quellenspeicher:* Das Original ist maßgeblich. *W3 Ableitungen:* Volltext- und Vektorindex, Aussagen, Glossar und Graph, versioniert und neu erzeugbar. *F4 Abruf:* Rechte und Zweck werden je Treffer unmittelbar vor der Herausgabe geprüft; Verweigertes bleibt unsichtbar. *Aussagen mit Status:* Quelle, Verantwortliche, Gültigkeit, Zweitprüfung; Beziehungen stützt, widerspricht, ersetzt. *Gedächtnis* liegt hier als Ableitung mit Quellenbezug. Löschen pflanzt sich auf alle Ableitungen fort. | [R1] |
| K10 | **Modell-Gateway (Übergang 2, F5)** | Ein Weg zu allen Modellen: Katalog, Routing, Maskierung personenbezogener Daten, Budget je Aufruf. Modelle bleiben austauschbar; kein Aufruf geht am Gateway vorbei. | [R1] |
| K11 | **Handlungs-Gateway (Übergang 3)** | *H1 erklären:* Der Agent meldet eine typisierte Handlung an. *H2 entscheiden:* nach signiertem Regelwerk je Mandant erlauben, ablehnen oder einem Menschen vorlegen. *H3 freigeben:* einmalig, an Parameter und Ziel gebunden, kurz gültig. *H4 ausführen:* Nur das Gateway hält die Zugangsdaten der Zielsysteme; vorher wird der Inhalt geprüft. *H5 nachprüfen:* Abgleich mit den Protokollen des Zielsystems. *Vorlage:* Ein Mensch entscheidet mit Begründung; wer den Auftrag gab, gibt ihn nicht selbst frei. Werkzeuge hängen als MCP-Server oder API dahinter, je Werkzeug mit Schema und Regelwerk. Das Gateway begrenzt außerdem, welche persönlichen Gedächtniseinträge in welchen Werkzeugaufruf gelangen. | [R1], [R2] |

### 2.4 Lernen

| ID | Komponente | Aufgabe | Quelle |
|---|---|---|---|
| K12 | **Lernschleife** | Vierter Weg neben F, W und H. Sechs Schritte von L1 Aufzeichnen bis L6 Messen und Zurückrufen (siehe 3.4). Ergebnisse gehen als Aussagen mit Status in die Wissensschicht (K09) und als versionierte Skills ins Register (K04). Erfahrungsspeicher getrennt vom Nachweis und pseudonymisiert. | [R2] |

Die Lernschleife ist im Architekturbild [R1] noch nicht eingezeichnet. Ihre Einbindung folgt hier aus [R2].

### 2.5 Nachweis und Steuerung

Jede Schicht schreibt hierher. Nichts wirkt nach außen ohne Eintrag ([R1]).

| ID | Komponente | Aufgabe | Quelle |
|---|---|---|---|
| K13 | **Nachweiskette** | Jede Entscheidung, jeder Abruf, jede Handlung, lückenlos verkettet, von außen bezeugt und unabhängig nachprüfbar. Hält fest, *welcher* Gedächtniseintrag verwendet wurde, nicht seinen Inhalt. | [R1], [R2] |
| K14 | **Notausschalter** | Stoppt Agent, Werkzeug, Handlungstyp oder Mandant. Bleibt die Rückfrage der Übergänge unbeantwortet, halten sie an. | [R1] |
| K15 | **Beobachtung und Qualität** | Ablaufverfolgung je Anfrage, Messung der Antwortqualität. Nutzung wird nur zusammengefasst ausgewertet. | [R1] |
| K16 | **Kosten** | Zuordnung je Agent, Team und Mandant. Budgets mit hartem Stopp. | [R1] |
| K17 | **Mitbestimmung und Datenschutz** | Prüfrolle für den Betriebsrat, KI-Steckbrief, Pilotmodus, Auskunft und Löschung mit Nachweis. | [R1] |
| K18 | **Schlüssel und Betrieb** | Schlüssel je Mandant, auf Wunsch beim Kunden; Betrieb in der EU. Für den persönlichen Speicher ein eigener Schlüssel je Benutzer. | [R1], [R2] |

---

## 3. Wege durch die Plattform

### 3.1 F: Frage ([R1])

1. **F1 Zugang:** Ein Mensch oder Agent stellt eine Frage.
2. **F2 Anmeldung und Richtlinie:** Die Identität wird geprüft; der Aufruf erhält Identität, Auftraggeber und Zweck.
3. **F3 Assistent:** nimmt die Frage an.
4. **F4 Abruf:** Die Wissensschicht liefert nur Belege, für die Rechte und Zweck je Treffer geprüft sind.
5. **F5 Modell:** Das Modell formuliert über das Modell-Gateway.
6. **F6 Antwort:** mit Quelle und Status. Fehlen Belege oder widersprechen sie sich, enthält sich der Assistent.

Jeder Schritt schreibt einen Eintrag in die Nachweiskette.

### 3.2 W: Wissen ([R1])

W1 bis W3 laufen ständig im Hintergrund:

1. **W1:** Konnektoren übernehmen Inhalte und Zugriffsrechte aus den Quellsystemen.
2. **W2:** Der Quellenspeicher hält das maßgebliche Original.
3. **W3:** Ableitungen (Indizes, Aussagen, Glossar, Graph) werden versioniert erzeugt und lassen sich jederzeit neu erzeugen.

Löschungen in der Quelle pflanzen sich auf alle Ableitungen fort.

### 3.3 H: Handlung ([R1])

1. **H1 erklären:** Der Agent meldet eine typisierte Handlung an.
2. **H2 entscheiden:** Das Gateway entscheidet nach dem signierten Regelwerk des Mandanten: erlauben, ablehnen oder vorlegen.
3. **Vorlegen:** Ein Mensch entscheidet mit Begründung. Wer den Auftrag gab, gibt ihn nicht selbst frei.
4. **H3 freigeben:** Die Freigabe ist einmalig, an Parameter und Ziel gebunden und kurz gültig.
5. **H4 ausführen:** Der Inhalt wird geprüft, dann führt das Gateway mit seinen eigenen Zugangsdaten aus.
6. **H5 nachprüfen:** Das Ergebnis wird mit den Protokollen des Zielsystems abgeglichen.

H5 liefert zugleich das Ergebnis-Signal von außen für die Lernschleife ([R2]).

### 3.4 L: Lernen ([R2])

| Schritt | Inhalt | Beteiligte Komponenten |
|---|---|---|
| L1 Aufzeichnen | Je Lauf: Auftrag, verwendete Belege, Werkzeuge, Zugang (API, MCP), Fehlercodes, Schritte, Iterationen, jede Entwurfsfassung, Korrekturen, Ergebnis, Rückmeldung. Jeder Teil trägt seine Herkunft: Handlung des Agenten, Antwort eines Werkzeugs, Rückmeldung des Benutzers oder gelesener Inhalt. Die Plattform zeichnet an den Übergängen auf; der Agent ergänzt nur, was er vorhatte. | K09–K11, K12, K15 |
| L2 Bewerten | Ein getrennter Lauf nach Abschluss. Es zählen nur Signale von außen: Werkzeugantwort, Umfang der Korrekturen, Entscheidung des Benutzers, Abgleich im Zielsystem (H5). Später eintreffende Signale werden nachgetragen. | K12, K11 |
| L3 Verdichten | Jede Beobachtung wird einer Ebene zugeordnet. Gibt es schon einen Eintrag zu Werkzeug, Aufgabentyp und Geltungsbereich, zählt der Lauf als Bestätigung oder Widerspruch. Sonst entsteht ein Vorschlag mit Verweis auf den Lauf. Kandidaten sind Fakten, Verfahren, Warnungen und Wissenslücken. | K12 |
| L4 Prüfen | Ein Vorschlag steigt nur unter den Bedingungen in 4.3 auf. Je nach Risiko gibt ein Verantwortlicher frei. | K12, K03 |
| L5 Veröffentlichen | Fakten gehen als Aussagen mit Status in die Wissensschicht, Verfahren als versionierte Skills ins Register, jeweils mit Geltungsbereich, Verantwortlichem und Ablaufdatum. Ein Schreibzugriff auf geteiltes Wissen ist eine Handlung und durchläuft dieselbe Richtlinienprüfung. | K09, K04, K03 |
| L6 Messen und zurückrufen | Wirkung je Eintrag im Vorher-nachher-Vergleich. Was nicht hilft, läuft ab. Was falsch ist, wird überall zurückgezogen. Ein wiederkehrender Fehlschlag geht als Meldung an den Verantwortlichen des Werkzeugs. | K12, K15 |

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
- Korrigieren mehrere Benutzer beim selben Kunden gleich, liegt es am Kunden. Erkannt wird das nur an Einträgen, die Benutzer freigegeben haben. Private Speicher werden nie miteinander verglichen.
- Inhalt wandert nur mit Zustimmung des Benutzers nach oben.
- Ablaufmuster ohne Inhalt (Werkzeug, Reihenfolge, Fehlercode) gehen automatisch nach oben.

Bei Widersprüchen gilt diese Rangfolge: Verbindliche Vorgaben des Unternehmens schlagen persönliche Vorlieben, persönliche Vorlieben schlagen Empfehlungen. Das Speziellere schlägt das Allgemeinere.

### 4.3 Aufstieg vom Vorschlag ([R2])

- Es zählen nur Läufe mit einem Signal von außen, von verschiedenen Auftraggebern und an verschiedenen Tagen.
- Maßgeblich ist die Erfolgsquote, wo möglich im Vergleich mit Läufen ohne den Eintrag.
- Jeder Eintrag ist an die Werkzeugversion gebunden und verfällt ohne erneute Bestätigung.
- Ein Fehlschlag stuft zurück. Fehlschlag-Einträge tragen Ursache und Fehlercode und werden nach ihrem Ablauf erneut versucht.
- Geteilte Einträge, die schreibende Handlungen oder Außenwirkung steuern, brauchen den Status „geprüft“.
- Technik: Zähler für „hilfreich“ und „schädlich“ je Eintrag; Einträge werden schrittweise ergänzt, nicht neu geschrieben.
- Startwerte (Annahme aus [R2], nicht belegt): „bewährt“ nach 5 Erfolgen von 3 verschiedenen Auftraggebern an 3 verschiedenen Tagen; zurück auf „Vorschlag“ nach 2 Fehlschlägen oder bei einer neuen Werkzeugversion; Verfall nach 90 Tagen ohne Bestätigung (Vorbild GitHub).

Auf der persönlichen Ebene gelten diese Hürden nicht. Eine ausdrückliche Vorgabe des Benutzers gilt sofort. Der Benutzer kann jeden Eintrag einsehen, ändern und löschen.

### 4.4 Zentrale Datenobjekte [Annahme]

Abgeleitet aus [R1] und [R2]. Die genauen Felder folgen im Low-Level-Design.

| Objekt | Inhalt (grob) | Zuständig |
|---|---|---|
| Identität | Mensch, Dienst oder Agent; Mandant, Bereich; bei Agenten Eigentümer, verantwortlicher Mensch, Autonomie-Obergrenze | K02 |
| Delegations-Token | Auftraggeber, Agent, Zweck, Gültigkeit | K02 |
| Richtlinie | Regeln nach Rolle, Attribut, Beziehung, Zweck; signiert je Mandant | K03 |
| Registereintrag | Typ (Agent, Werkzeug, Skill, Wissensraum, Modell, App), Eigentümer, Zweck, Risikoklasse, Kosten, Version, Freigabestand | K04 |
| Quelle und Original | Inhalt, Zugriffsrechte der Quelle, Herkunft | K09 (W1, W2) |
| Ableitung | Indexeintrag, Aussage, Glossar- oder Graphknoten, mit Version und Verweis auf das Original | K09 (W3) |
| Aussage | Text, Status, Quelle, Verantwortliche, Gültigkeit, Zweitprüfung, Beziehungen (stützt, widerspricht, ersetzt), Geltungsbereich | K09 |
| Gedächtniseintrag | Ebene, Status, Geltungsbereich, Werkzeugversion, Zähler, Ablaufdatum, Verweise auf Läufe | K09, K12 |
| Lauf (Episode) | Aufzeichnung nach L1, pseudonymisiert, mit Herkunft je Teil | K12 |
| Handlung | Typ, Parameter, Ziel, Entscheidung, Freigabe, Ergebnis, Abgleich | K11 |
| Nachweis-Eintrag | Verketteter, bezeugter Eintrag zu Entscheidung, Abruf oder Handlung | K13 |

---

## 5. Abhängigkeiten

### 5.1 Was ohne was nicht läuft ([R1])

- Ohne geprüfte Identität kein Zugang, für Menschen wie für Agenten.
- Ohne Registereintrag läuft kein Agent, kein Werkzeug und kein Modell.
- Ohne Rechteprüfung kein Beleg, ohne Beleg keine Antwort.
- Ohne Freigabe keine Handlung; Zugangsdaten hat nur das Gateway.
- Ohne Nachweis kein Übergang: Fällt die Kette aus, wird angehalten.

### 5.2 Komponentenabhängigkeiten [Annahme, abgeleitet]

| Komponente | braucht |
|---|---|
| K01 Zugang | K02, K03, K13 |
| K02 Identität | K18, K13 |
| K03 Richtlinie | K02, K13 |
| K04 Register | K02, K03, K13 |
| K05 Assistent | K01, K03, K09, K10, K13 |
| K06 Agenten-Laufzeit | K02 (Delegation), K03, K04, K09, K10, K11, K13, K14, K16 |
| K07 Abläufe | K04, K06, K11, K13 |
| K08 Agent Builder | K04, K15 |
| K09 Wissensschicht | K02, K03, K13, K18 |
| K10 Modell-Gateway | K03, K04, K13, K16 |
| K11 Handlungs-Gateway | K03, K04, K13, K14, K18 |
| K12 Lernschleife | K09, K04, K11 (H5), K15, K03, K17 |
| K13 Nachweiskette | K18; externer Zeuge |
| K14 Notausschalter | K13 |
| K15 Beobachtung | K13 |
| K16 Kosten | K04, K15 |
| K17 Mitbestimmung, Datenschutz | K09, K12, K13 |
| K18 Schlüssel, Betrieb | (Basis) |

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
| I-15 | Mandanten und Bereiche sind hart getrennt. | [R1] |

---

## 7. Querschnitt

| Thema | Festlegung | Quelle |
|---|---|---|
| Mandantenfähigkeit | Harte Trennung; Schlüssel je Mandant, auf Wunsch beim Kunden | [R1] |
| Betrieb | EU; Modelle von EU-Anbietern oder selbst betrieben | [R1] |
| Sicherheit | Abgeschottete Sitzungen, Freigabe vor Handlung, Inhaltsprüfung vor Ausführung, Notausschalter, Schutz des Gedächtnisses beim Schreiben und Lesen | [R1], [R2] |
| Datenschutz | Maskierung personenbezogener Daten am Modell-Gateway, pseudonymisierter Erfahrungsspeicher, Auskunft und Löschung mit Nachweis | [R1], [R2] |
| Mitbestimmung | Prüfrolle für den Betriebsrat, KI-Steckbrief, Pilotmodus; Nutzung nur zusammengefasst auswerten | [R1], [R2] |
| Beobachtbarkeit | Ablaufverfolgung je Anfrage; Qualitätsmessung der Antworten; Wirkung je Lektion | [R1], [R2] |
| Kosten | Budgets je Agent, Team, Mandant und je Modellaufruf, mit hartem Stopp | [R1] |
| Protokolle | MCP, A2A, REST am Zugang; MCP oder API für Werkzeuge; OIDC, SAML, SCIM für das IDM | [R1] |

---

## 8. Offene Entscheidungen vor dem Low-Level-Design

Diese Punkte beantworten [R1] und [R2] nicht. Sie sollten entschieden sein, bevor die Komponenten im Detail beschrieben werden.

| Nr. | Frage | Betrifft |
|---|---|---|
| E-01 | Technologiestack: Sprachen, Laufzeit, Datenbanken für Quellenspeicher, Index, Graph und Nachweiskette | alle |
| E-02 | Betriebsmodell: SaaS, beim Kunden oder beides; Kubernetes oder einfacher | K18 |
| E-03 | Mit welcher Fachfunktion und welchen 2 bis 3 Quellsystemen startet Stufe 1? | K09, K05 |
| E-04 | Welches vorgelagerte IDM wird zuerst eingebunden? | K02 |
| E-05 | Sprache der Richtlinien und des signierten Regelwerks, etwa eine eigene DSL oder ein vorhandener Standard | K03, K11 |
| E-06 | Wer ist der externe Zeuge der Nachweiskette? | K13 |
| E-07 | Welche Modelle und Anbieter für Stufe 1? | K10 |
| E-08 | Ist der Erfahrungsspeicher der Lernschleife ein eigener Dienst oder Teil der Wissensschicht? | K12, K09 |
| E-09 | Zielwerte für die Erfolgskriterien, etwa Belegquote, Enthaltungsquote und Latenz | K05, K15 |
| E-10 | Bestätigung oder Anpassung der Startwerte für den Aufstieg (5/3/3, 2 Fehlschläge, 90 Tage) | K12 |
| E-11 | Abhängigkeiten und Lizenz: Welche offenen Bausteine sind mit AGPL-3.0 und einem späteren SaaS-Betrieb vereinbar? | alle |
| E-12 | Oberflächen in Stufe 1: nur Web und Chat oder schon Teams und Slack? | K01 |
| E-13 | [R1] legt beide Gateways in Stufe 2, der Assistent braucht in Stufe 1 aber schon Modellaufrufe (F5). Kommt ein Modell-Gateway in Minimalform schon in Stufe 1? Die Reihenfolge in Abschnitt 9 nimmt das an. | K10, K05 |

---

## 9. Nächste Schritte: Dokumentstruktur je Komponente

Für jede Komponente K01 bis K18 entstehen zwei Dokumente [Annahme zur Ablage]:

```
docs/
  00-projektsteckbrief.md
  01-high-level-design.md
  02-schnittstellenkatalog.md        alle Verbindungen zwischen Komponenten
  komponenten/
    K01-zugang/
      hld.md   Zweck, Verantwortung, Grenzen, Schnittstellen, Abhängigkeiten, Invarianten
      lld.md   Datenmodell, APIs mit Schemas, Abläufe, Fehlerfälle, Sicherheit, Tests, Betrieb
    K02-identitaet/
    …
  entscheidungen/                    ADRs zu E-01 bis E-12
```

Vorgeschlagene Reihenfolge, nach Baustufe 1 und den Abhängigkeiten:

1. K18 Schlüssel und Betrieb
2. K13 Nachweiskette
3. K02 Identität
4. K03 Richtlinie
5. K09 Wissensschicht
6. K10 Modell-Gateway
7. K05 Assistent
8. K01 Zugang
9. K12 Lernschleife (Teil von Stufe 1: L1 und persönliches Gedächtnis)
10. K15 Beobachtung
11. K17 Mitbestimmung und Datenschutz
12. Danach Stufe 2: K04, K11, K06, K07, K08, K14, K16

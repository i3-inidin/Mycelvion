# Projektsteckbrief Mycelvion

| | |
|---|---|
| **Projekt** | Mycelvion: Enterprise-Wissens- und Agentenplattform |
| **Stand** | 14.12.2026, Entwurf 0.3 (Entscheidungen E-01 bis E-13 und ADR-0014 bis ADR-0016 eingearbeitet) |
| **Phase** | Planung. Es gibt noch keinen Code. |
| **Träger** | INIDIN OÜ (Estland) |
| **Verantwortlich** | Yves (i3-inidin) |
| **Lizenz** | AGPL-3.0 |
| **Maßgebliche Grundlagen** | [R1] Architekturbild „Eine Tür für Anfragen, drei bewachte Übergänge zur Außenwelt, ein Nachweis für alles“ (A4, Stand 14.12.2026)<br>[R2] Bericht „Wissensgewinnung und lernendes System“ (Stand 14.12.2026, mit Nachtrag zur Kundenmail) |

Dazu kommen die Architekturentscheidungen in [entscheidungen/](entscheidungen/). Alle anderen Vorarbeiten (frühere Pläne, Blueprints, Funktionskataloge) sind historisch. Wo sie [R1] oder [R2] widersprechen, gelten [R1] und [R2].

## 1. Worum es geht

Mycelvion ist eine Plattform, über die Menschen und KI-Agenten in einem Unternehmen auf dasselbe freigegebene Wissen, dieselben Werkzeuge und dieselben Regeln zugreifen. Sie verbindet die vorhandenen Systeme des Unternehmens wie ein Myzel, statt sie zu ersetzen. Antworten stützt sie auf Belege, Handlungen gibt sie kontrolliert frei, und sie lernt aus ihrer eigenen Nutzung.

Leitsatz aus [R1]: **Eine Tür für Anfragen, drei bewachte Übergänge zur Außenwelt, ein Nachweis für alles.**

## 2. Das Problem

- Wissen liegt verteilt in Dateiablagen, Wikis, Mails, Tickets, CRM und ERP, jeweils mit eigenen Zugriffsrechten.
- KI-Assistenten und Agenten entstehen in Insellösungen. Niemand weiß, welcher Agent was darf, in wessen Auftrag er handelt und auf welche Belege er sich stützt.
- Widersprüchliche, veraltete und ungeprüfte Inhalte sind für Menschen und Agenten nicht unterscheidbar.
- Erfahrungen aus der täglichen Arbeit, etwa welcher Weg funktioniert oder was ein Kunde erwartet, gehen verloren.
- Aufzeichnung und Lernen berühren Datenschutz, die KI-Verordnung und beim Kunden die Mitbestimmung der Beschäftigten.

## 3. Ziel und Leitprinzipien

**Ziel:** Ein regiertes Fundament, auf dem Unternehmen Wissen, Assistenten, Agenten und später einen Marktplatz sicher betreiben, mit sichtbarem Stand jeder Aussage und lückenlosem Nachweis jeder Handlung.

**Leitprinzipien** (aus [R1] und [R2]):

1. **Regierte Pluralität statt Einheitsinhalt.** „Konsens“ ist der sichtbare Stand je Aussage: Quelle, Verantwortliche, Gültigkeit, Zweitprüfung sowie die Beziehungen „stützt“, „widerspricht“ und „ersetzt“.
2. **Eine Tür, eine Identität, eine Richtlinie.** Menschen und Agenten kommen über denselben Zugang und tragen eine geprüfte Identität. Entschieden wird an einer Stelle, durchgesetzt an den Übergängen.
3. **Drei bewachte Übergänge zur Außenwelt:** Wissen, Modelle und Handlungen. Lesen geschieht nur über die Wissensschicht, Schreiben nur über das Handlungs-Gateway.
4. **Ohne Nachweis kein Übergang.** Fällt die Nachweiskette aus, hält die Plattform an.
5. **Anbinden statt nachbauen.** Standard-Apps und Quellsysteme bleiben, wo sie sind. Die Zugriffsrechte der Quelle gelten weiter.
6. **Modelle sind austauschbar.** Gelernt wird im Gedächtnis der Plattform, nicht in Modellgewichten.
7. **Je weiter ein Eintrag reicht, desto mehr Belege braucht er.** Das gilt für alles Gelernte.
8. **Nie über Personen lernen.** Gegenstand des Lernens sind Aufgaben, Quellen und Verfahren.

## 4. Zielgruppen

| Gruppe | Was sie von der Plattform hat |
|---|---|
| Mitarbeitende | Ein Assistent, der nur aus freigegebenen Belegen antwortet, Quelle und Status nennt und sich an die eigene Arbeitsweise anpasst |
| Fachbereiche und Wissensverantwortliche | Sichtbare Widersprüche und Lücken, Prüfung und Freigabe, Entwürfe aus erledigter Arbeit |
| Agenten-Entwickler | Agent Builder, Register, Werkzeuge über MCP und API, eine Laufzeit mit klaren Grenzen |
| IT, Sicherheit, Revision | Eine Identität und Richtlinie für alles, Notausschalter, Nachweiskette, Prüfpaket |
| Betriebsrat und Datenschutz | Eigene Prüfrolle, KI-Steckbrief, Pilotmodus, Auskunft und Löschung mit Nachweis |
| Fremde Agenten und Anbieter (später) | Zugang über MCP, A2A und REST; Angebote im Marktplatz |

## 5. Umfang

**Im Umfang** (Gesamtvision nach [R1] und [R2]):

- Zugang für Menschen (Web, Teams, später Slack) und für Agenten (MCP-Server, A2A, REST)
- Identität: Menschen aus einem externen IDM über offene Standards; eigene Agentenidentität; Agenten handeln nur mit delegierten Benutzerrechten; kurzlebige Aktions-Tokens über einen Token-Dienst
- Register und Marktplatz für Agenten, Werkzeuge, Skills, Wissensräume, Modelle und Apps
- Assistent, Agenten-Laufzeit, Abläufe mit Anbindung der Standard-Apps, Agent Builder
- Wissensschicht mit Konnektoren, Quellenspeicher, Ableitungen, Abruf mit Rechteprüfung und Aussagen mit Status
- Anbieteroffenes Modell-Gateway mit Routing nach Aufgabe, Kosten und Datenklasse sowie Budgets je Gruppe; Handlungs-Gateway mit Regelwerk für Agentenverhalten, Guardians vor den Zielsystemen und Meldesystem
- Lernschleife mit drei Gedächtnisebenen (Unternehmen, Team, Benutzer) und vier Status (Vorschlag, bewährt, geprüft, maßgeblich)
- Nachweis und Steuerung: Nachweiskette, Notausschalter, Beobachtung, Kosten, Mitbestimmung und Datenschutz, Schlüssel und Betrieb

**Nicht im Umfang:**

- Nachbau von Standard-Apps wie ERP, CRM, Mail oder Tickets
- Trainieren oder Nachtrainieren von Modellgewichten aus der Nutzung (mindestens in der ersten Version)
- Ein Einheitsdatenmodell, in das alles Wissen überführt wird
- Bewertung von Personen oder ihrer Leistung

## 6. Baustufen

Jede Stufe setzt die vorige voraus ([R1]). Die Lernschleife ist nach [R2] auf diese Stufen verteilt. Abweichend von [R1] kommt das Modell-Gateway schon in Stufe 1 (ADR-0013).

| Stufe | Plattform ([R1]) | Lernen ([R2]) |
|---|---|---|
| 1 | Identität (IDM, Agenten-Delegation), Wissensschicht mit Konnektoren je offenem Standard einschließlich Microsoft Graph (ADR-0015), Assistent, Modell-Gateway mit Routing, Web, Teams und MCP | Jeden Lauf strukturiert aufzeichnen, Rückmeldungen erfassen, unbeantwortete Fragen und die Nutzung je Quelle auswerten; persönliches, einsehbares Gedächtnis |
| 2 | Register, Handlungs-Gateway mit Token-Dienst, Guardians und Meldesystem, erste Agenten, Slack, Sonderkonnektoren für Altsysteme | Entwürfe für Verantwortliche: Das System schlägt vor, ein Mensch veröffentlicht |
| 3 | Interner Katalog | Selbstständiges Lernen im engen Rahmen: risikoarme Lektionen je Agent oder Team, mit Test und Ablaufdatum |
| 4 | Marktplatz über Kundengrenzen | Unternehmensweites Teilen mit Wirkungsmessung und Rückruf |

## 7. Rahmenbedingungen

Rechtlicher Bezugsrahmen ist der des Herstellers, also **estnisches Recht und EU-Recht** (DSGVO, KI-Verordnung, NIS2, Cyber Resilience Act, Data Act). Nationales Recht der Kunden, etwa das deutsche Betriebsverfassungsgesetz, betrifft den Einsatz beim jeweiligen Kunden. Die Plattform muss es unterstützen (Prüfrolle, Pilotmodus, Zusammenfassung von Kennzahlen), es ist aber nicht der Rechtsrahmen des Projekts.

- Ein installierbares Paket je Kunde, drei Betriebsorte: im Azure-Tenant des Kunden, im Rechenzentrum des Kunden, von uns betrieben in einer EU-Cloud (ADR-0002)
- Modelle anbieteroffen; die Datenklasse entscheidet, welche Provider ein Aufruf erreichen darf (ADR-0007)
- Schlüssel je Installation, auf Wunsch beim Kunden ([R1])
- Lizenz AGPL-3.0 dauerhaft, ohne Zweitlizenz; Quellcode auch eigener Instanzen wird Kunden bereitgestellt (ADR-0011)
- Code aus den eigenen AGPL-Projekten Custos, Actarius und Mnemosarch darf mit Herkunftsangabe übernommen werden (ADR-0016)
- Mitbestimmung beim Kunden: In Deutschland etwa nach § 87 Abs. 1 Nr. 6 BetrVG, sobald Nutzung aufgezeichnet wird ([R2]); vergleichbare Beteiligungsrechte in anderen EU-Staaten sind je Zielmarkt zu prüfen
- KI-Verordnung, Anhang III Nr. 4: Systeme, die Beschäftigte überwachen und bewerten, sind hochriskant; die Pflichten gelten ab 02.12.2027 ([R2]). Die Plattform ist so zu bauen, dass sie nicht in diese Klasse fällt.
- DSGVO: Zweckbindung, Auskunft, Berichtigung und Löschung bis in abgeleitete Lektionen ([R2])

## 8. Größte Risiken

| Risiko | Gegenmaßnahme im Entwurf |
|---|---|
| Falsches Wissen wird durch Lernen haltbar | Vier Status, unabhängige Bestätigung, Verfall, Rückstufung bei Fehlschlag ([R2]) |
| Vergiftung des Gedächtnisses, Abfluss über Werkzeuge | Lernen nie aus gelesenem Inhalt; das Handlungs-Gateway begrenzt, was in Werkzeugaufrufe gelangt ([R2]) |
| Handelnde Agenten richten Schaden an | Höchstens zwei von drei: ungeprüfte Eingaben, sensible Daten, Außenwirkung; Freigabe vor Handlung; Notausschalter ([R1]) |
| Prüfaufwand überlastet die Fachleute | Prüfung nach Risiko gestuft; „bewährt“ genügt bei geringem Risiko ([R2]) |
| Einführung scheitert an Mitbestimmung und Datenschutz | Prüfrolle für den Betriebsrat, Pilotmodus, Kennzahlen nur zusammengefasst ([R1], [R2]) |
| Umfang zu groß | Strikte Baustufen; Stufe 1 ist ein regiertes Fundament, kein kleiner Alleskönner |

## 9. Erfolgskriterien

Startwerte für den Pilot sind in ADR-0009 festgelegt, unter anderem:

- Anteil der Antworten mit Beleg und Status
- Enthaltungsquote bei fehlenden oder widersprüchlichen Belegen
- Keine Handlung ohne Nachweis und Freigabe
- Wirkung je Lektion im Vorher-nachher-Vergleich
- Zahl der Korrekturen je Aufgabentyp, nie je Person

## 10. Vorgehen

1. **Erledigt:** Projektsteckbrief, High-Level-Design, README und Entscheidungen E-01 bis E-13
2. **Jetzt:** Prüfung der Vorbilder P-01 bis P-03, dann Für jede Komponente ein eigenes High-Level- und Low-Level-Design, dazu alle Schnittstellen im Detail
3. **Erst dann:** Code, beginnend mit Stufe 1

Alles wird vollständig durchgeplant, bevor Code entsteht, damit es unterwegs keine Überraschungen gibt.

## 11. Dokumente

- [High-Level-Design](01-high-level-design.md)
- [Architekturentscheidungen](entscheidungen/)
- [README](../README.md)

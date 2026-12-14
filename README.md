# Mycelvion

**Eine Wissens- und Agentenplattform für Unternehmen: eine Tür für Anfragen, drei bewachte Übergänge zur Außenwelt, ein Nachweis für alles.**

> Status: **Planungsphase.** Es gibt noch keinen Code. Zuerst wird die Plattform vollständig beschrieben, bis hin zum Detaildesign jeder Komponente und jeder Verbindung. Erst danach entsteht Code.

## Worum es geht

In Unternehmen liegt Wissen verteilt in Dateiablagen, Wikis, Mails, Tickets, CRM und ERP. KI-Assistenten und Agenten entstehen nebeneinander, ohne gemeinsame Regeln dafür, was sie dürfen, in wessen Auftrag sie handeln und worauf sie sich stützen.

Mycelvion verbindet diese Systeme wie ein Myzel, statt sie zu ersetzen. Menschen und KI-Agenten greifen über dieselbe Tür auf dasselbe freigegebene Wissen, dieselben Werkzeuge und dieselben Regeln zu:

- **Antworten mit Beleg:** Der Assistent antwortet nur aus freigegebenen Quellen, nennt Quelle und Status und enthält sich, wenn Belege fehlen oder sich widersprechen.
- **Sichtbarer Stand statt Einheitswahrheit:** Jede Aussage trägt Quelle, Verantwortliche, Gültigkeit und Prüfstand. Widersprüche werden gezeigt, nicht weggemittelt.
- **Kontrollierte Handlungen:** Agenten handeln nur über ein Gateway, das erklärt, entscheidet, freigibt, ausführt und nachprüft. Bei Bedarf entscheidet ein Mensch.
- **Ein Nachweis für alles:** Jede Entscheidung, jeder Abruf und jede Handlung wird lückenlos und unabhängig nachprüfbar festgehalten.
- **Lernen aus der Nutzung:** Die Plattform lernt aus ihren Läufen, welche Wege funktionieren und wie einzelne Benutzer arbeiten. Gelerntes trägt einen sichtbaren Status und wird erst nach Bestätigung geteilt.

## Architektur auf einen Blick

```
   Menschen        KI-Agenten        Auslöser            Aufsicht und Verwaltung
       \               |               /                          |
        v              v              v                           v
  +-----------------------------------------------------+   +-------------------+
  | Zugang: eine Tür für Menschen und Agenten           |   | Nachweis und      |
  | Identität und Richtlinie: eine Identität, eine Regel|-->| Steuerung         |
  | Register und Marktplatz: nur Freigegebenes läuft    |   |  Nachweiskette    |
  | Arbeit: Assistent, Agenten, Abläufe, Agent Builder  |   |  Notausschalter   |
  |        | jeder Aufruf trägt Identität,              |   |  Beobachtung      |
  |        | Auftraggeber und Zweck                     |   |  Kosten           |
  |   +----------+-----------+------------+             |   |  Mitbestimmung,   |
  |   | Übergang1| Übergang 2| Übergang 3 |  Lern-      |   |  Datenschutz      |
  |   | Wissen   | Modelle   | Handlungen |  schleife   |   |  Schlüssel,       |
  +---+----------+-----------+------------+-------------+   |  Betrieb          |
          ^            ^             |                       +-------------------+
     Quellsysteme   Modelle     Zielsysteme                  Nachweise und Export
```

- **Lesen** nur über die Wissensschicht, **Schreiben** nur über das Handlungs-Gateway, **Modelle** nur über das Modell-Gateway.
- **Ohne Nachweis kein Übergang:** Fällt die Nachweiskette aus, hält die Plattform an.
- **Anbinden statt nachbauen:** ERP, CRM, Mail und Tickets bleiben, wo sie sind, mit ihren eigenen Zugriffsrechten.
- **Ein Paket je Kunde:** im eigenen Azure-Tenant, im eigenen Rechenzentrum oder von uns in einer europäischen Cloud betrieben.
- **Agenten handeln nur im Auftrag eines Menschen:** mit delegierten Rechten und einem kurzlebigen Token je Aktion.
- **Modelle frei wählbar:** beliebige Provider und lokale Modelle, Routing nach Aufgabe, Kosten und Datenklasse.

Details stehen im [High-Level-Design](docs/01-high-level-design.md).

## Baustufen

| Stufe | Plattform | Lernen |
|---|---|---|
| 1 | Identität, Wissensschicht, Assistent, Modell-Gateway; Web, Teams, MCP | Jeden Lauf aufzeichnen, persönliches Gedächtnis |
| 2 | Register, Handlungs-Gateway, erste Agenten | Entwürfe, die ein Mensch veröffentlicht |
| 3 | Interner Katalog | Lernen im engen Rahmen, mit Test und Ablaufdatum |
| 4 | Marktplatz über Kundengrenzen | Unternehmensweites Teilen mit Wirkungsmessung und Rückruf |

## Dokumentation

| Dokument | Inhalt |
|---|---|
| [Projektsteckbrief](docs/00-projektsteckbrief.md) | Ziel, Umfang, Zielgruppen, Rahmenbedingungen, Risiken, Vorgehen |
| [High-Level-Design](docs/01-high-level-design.md) | Systemkontext, Komponenten K01 bis K21, Wege durch die Plattform, Wissens- und Gedächtnismodell, Abhängigkeiten, Invarianten, Zielwerte, Betrieb |
| [Architekturentscheidungen](docs/entscheidungen/) | ADR-0001 bis ADR-0017 |
| [Schnittstellenkatalog](docs/02-schnittstellenkatalog.md) | Regeln für Verträge, gemeinsame Typen, Verzeichnis aller Verträge ([`vertraege/`](vertraege/)) |
| [Komponenten](docs/komponenten/) | High- und Low-Level-Design je Komponente; bisher K18 |

Die Designs der Komponenten entstehen in der Reihenfolge aus Abschnitt 9 des High-Level-Designs.

## Lizenz

[GNU Affero General Public License v3.0](LICENSE), dauerhaft und ohne kommerzielle Zweitlizenz. Wer Mycelvion verändert und als Dienst anbietet, stellt seinen Nutzern den Quellcode bereit, so wie wir es selbst tun.

Getragen von der INIDIN OÜ (Estland).

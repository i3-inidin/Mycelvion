# K18 Schlüssel, Paket und Betrieb: High-Level-Design

| | |
|---|---|
| **Stand** | 14.12.2026, Entwurf 0.1 |
| **Baustufe** | 1 (Basis aller Komponenten) |
| **Grundlagen** | [HLD 0.3](../../01-high-level-design.md) K18, 7.2, I-03, I-09, I-13, I-15, I-20; [ADR-0002](../../entscheidungen/ADR-0002.md), [ADR-0011](../../entscheidungen/ADR-0011.md), [ADR-0016](../../entscheidungen/ADR-0016.md), [ADR-0017](../../entscheidungen/ADR-0017.md); Analyse Abschnitt 9 (Sigillarch) |
| **LLD** | [lld.md](lld.md) |

## 1. Zweck

K18 ist das Fundament, auf dem jede andere Komponente läuft. Die Komponente hat drei Teile:

| Teil | Frage, die er beantwortet |
|---|---|
| **K18.S Schlüsseldienst** | Wer darf mit welchem Schlüssel was signieren, ver- oder entschlüsseln, und wie wird ein Schlüssel nachweislich vernichtet? |
| **K18.P Paket** | Wie kommt Mycelvion geprüft und vollständig zu einem Kunden, an jeden der drei Betriebsorte? |
| **K18.B Betrieb** | Wie bleibt eine Installation aktuell, sicher, gesichert und rücknehmbar? |

## 2. Verantwortung

**K18.S Schlüsseldienst**

- Bietet allen Komponenten **eine** Schnittstelle zum Signieren, zum Einwickeln und Auspacken von Datenschlüsseln (Wrap/Unwrap) und zum Vernichten mit Nachweis (ADR-0017).
- Gibt **nie** einen privaten Schlüssel oder einen Schlüssel zum Einwickeln heraus. Komponenten erhalten nur Signaturen oder ausgepackte Datenschlüssel für kurze Zeit.
- Setzt die Schlüsselregeln durch: welche Komponente welchen Schlüssel für welche Operation nutzen darf.
- Bindet austauschbare Schlüsselspeicher an: **Sigillarch**, **OpenBao**, **Azure Key Vault bzw. Managed HSM** und **HSM über PKCS#11**.
- Veröffentlicht die Prüfschlüssel (JWKS) und bewahrt alte Prüfschlüssel auf, solange damit signierte Nachweise prüfbar sein müssen.
- Hält die Schlüsselringe je Benutzer für den persönlichen Speicher (I-13) und die Schlüssel für personenbezogene Teile der Nachweiskette (K13).
- Führt die Liste vernichteter Schlüssel und wendet sie nach jeder Wiederherstellung erneut an (I-09).
- Stellt die Workload-Zertifikate für mTLS zwischen den Komponenten aus.

**K18.P Paket**

- Ein Helm-Chart `mycelvion` mit Teil-Charts je Komponente und Profilen je Größe und Betriebsort.
- Signierte Container-Images mit SBOM und Herkunftsnachweis; Prüfung der Lizenzen nach der Positivliste (ADR-0011).
- Ein Offline-Paket für Installationen ohne Internet.
- Eine Azure-Variante für Betriebsort A.

**K18.B Betrieb**

- Automatische, häufige und rücknehmbare Updates mit Gesundheitsprüfung und automatischer Rücknahme.
- Sicherung und Wiederherstellung mit regelmäßiger Übung.
- Netzwerkgrenzen: Standard ist „alles verboten“; jede Komponente darf nur ihre benannten Ziele erreichen.
- Grundausstattung für Beobachtung (OpenTelemetry), auf die K15 aufbaut.
- Zugriff durch uns nur zeitlich begrenzt, vom Kunden freigegeben und im Nachweis festgehalten.

## 3. Grenzen

- K18 entscheidet **nicht**, ob eine Handlung erlaubt ist (K03, K11, K19). Er prüft nur, ob die aufrufende Komponente den Schlüssel für diese Operation nutzen darf.
- K18 stellt **keine** Tokens aus. K19 und K02 bauen ihre Tokens selbst und lassen nur die Signatur über K18 erzeugen.
- K18 wählt **nicht** die Datenhaltung von K09, K12 und K13. Er gibt ihnen den Rahmen vor: Betrieb als Container, Verschlüsselung mit Schlüsseln aus K18.S, Sicherung über K18.B.
- K18 betreibt keine Schlüssel beim Kunden, die der Kunde selbst verwaltet. Er bindet sie nur an.

## 4. Schnittstellen

| Richtung | Schnittstelle | Vertrag |
|---|---|---|
| Angeboten | Schlüsseldienst: signieren, einwickeln, auspacken, Schlüssel anlegen, wechseln, vernichten, Zustand | `k18.schluesseldienst.v1` |
| Angeboten | Prüfschlüssel (JWKS), öffentlich innerhalb der Installation, für Zielsysteme und Guardians auch außerhalb | `k18.pruefschluessel.v1` |
| Angeboten | Ereignisse: Schlüssel angelegt, gewechselt, vernichtet; Wiederherstellung; Update | `k18.ereignisse.v1` |
| Angeboten | Betrieb: Version, Zustand, Wartungsfenster | `k18.betrieb.v1` (geplant) |
| Genutzt | Schlüsselspeicher: Sigillarch (REST), OpenBao (Transit), Azure Key Vault (REST), HSM (PKCS#11) | Adapter im LLD |
| Genutzt | K13 Nachweiskette: jede Schlüsselnutzung und -änderung | `k13.nachweis.v1` |
| Genutzt | K14 Notausschalter: Halt einzelner Schlüssel oder der Installation | `k14.halt.v1` |

## 5. Abhängigkeiten

K18 ist die Basis und braucht keine andere Komponente, um zu starten. Mit K13 gibt es eine gegenseitige Abhängigkeit: K13 lässt seine Kontrollpunkte über K18 signieren, und K18 schreibt seine Nutzungen in K13. Das LLD löst das über ein eigenes, verkettetes Journal in K18.S auf, das K13 nachträglich übernimmt (LLD 4.6).

## 6. Invarianten, die K18 trägt

| Invariante | Beitrag von K18 |
|---|---|
| I-03 Nichts wirkt nach außen ohne Nachweis | Keine Signatur verlässt K18.S, bevor die Nutzung im Journal dauerhaft geschrieben ist. Ohne Schlüsseldienst signiert niemand; die Übergänge halten an. |
| I-09 Löschen pflanzt sich fort | Vernichtung von Schlüsseln mit Nachweis; Liste vernichteter Schlüssel überdauert jede Wiederherstellung. |
| I-13 Persönlicher Speicher nur für den Benutzer | Der Datenschlüssel eines Benutzers wird nur ausgepackt, wenn das Zugangstoken diesen Benutzer als `sub` nennt. Rollen von Administratoren reichen nicht. |
| I-15 Bereiche getrennt | Schlüssel je Installation und je Bereich; ein Schlüssel gehört genau einem Bereich. |
| I-20 Keine Pflicht-Abhängigkeit von einem Cloud-Anbieter | Jeder Schlüsselspeicher ist austauschbar; für jeden Betriebsort gibt es einen Speicher ohne Bindung an einen Anbieter. |
| I-21 Verträge vor Code | Alle Schnittstellen in `vertraege/`. |

## 7. Wichtigste Entwurfsentscheidungen

| Nr. | Entscheidung | Begründung |
|---|---|---|
| K18-E1 | Eine eigene **Fassade** vor austauschbaren Schlüsselspeichern statt direkter Anbindung je Komponente | Einheitliche Regeln, ein Journal, ein Verhalten beim Ausfall; ADR-0017 verlangt Austauschbarkeit |
| K18-E2 | Fassade in **Rust** | Kryptografie und Speichersicherheit; gleicher Stack wie Sigillarch und Mnemosarch, deren Anbindungen übernommen werden können (ADR-0016) |
| K18-E3 | Standardspeicher je Betriebsort: A Key Vault/Managed HSM, B HSM oder Sigillarch, C Sigillarch; klein (k3s) OpenBao | Sigillarch läuft nur auf eigenen VMs (Analyse 9.6); OpenBao gibt es als Container |
| K18-E4 | Tokens nach außen klassisch signiert (ES256), lang lebende Nachweise wenn möglich doppelt (Ed25519 und ML-DSA-65) | Fremddienste nehmen Post-Quanten-Signaturen oft noch nicht an; Nachweise müssen Jahre prüfbar bleiben |
| K18-E5 | Updates über **Flux** mit Prüfung der Signaturen; Datenbankänderungen nur in zwei Schritten (erweitern, später zurückbauen) | Rücknahme muss immer möglich sein (ADR-0002) |
| K18-E6 | Ein Helm-Chart für alle Betriebsorte, Unterschiede nur über Profile | Ein Paket je Kunde (ADR-0002) |

## 8. Risiken

| Risiko | Gegenmaßnahme |
|---|---|
| Ausfall des Schlüsseldienstes legt alle Übergänge still | Mehrere Instanzen der Fassade; Speicher hochverfügbar im Profil „standard“; Anhalten ist gewolltes Verhalten (I-03) |
| Key Vault vernichtet nicht sofort (Aufbewahrung bei weichem Löschen 7 bis 90 Tage) | Nachweis nennt das Datum, ab dem der Schlüssel endgültig weg ist; Prüfung im LLD (L18-2) |
| Administrator des Schlüsselspeichers könnte Benutzerschlüssel nutzen | Benutzerschlüssel nur über die Fassade nutzbar; Speicherzugang getrennt vom Plattformbetrieb; bei Bedarf HSM; Restrisiko dokumentiert |
| Sigillarch ohne Container-Paket | Für kleine Installationen OpenBao; Container-Paket für Sigillarch als offener Punkt (L18-1) |
| Vertragsbruch bei Updates | n-1-Regel aus dem Schnittstellenkatalog; Vertragstests in der CI |

# Mycelvion: Schnittstellenkatalog

| | |
|---|---|
| **Stand** | 14.12.2026, Entwurf 0.1 (Grundgerüst und Verträge von K18) |
| **Grundlagen** | [High-Level-Design 0.3](01-high-level-design.md), I-01, I-03, I-21; [ADR-0001](entscheidungen/ADR-0001.md), [ADR-0017](entscheidungen/ADR-0017.md) |
| **Verträge** | Verzeichnis [`vertraege/`](../vertraege/) |

Jede Verbindung zwischen Komponenten wird hier als Vertrag beschrieben, bevor Code entsteht (I-21). Der Katalog legt fest, *wie* Verträge geschrieben werden (Abschnitte 1 bis 6), und führt *welche* es gibt (Abschnitt 7). Die Inhalte eines Vertrags stehen im LLD der anbietenden Komponente und als maschinenlesbare Datei in `vertraege/`.

---

## 1. Formate

| Art der Verbindung | Format | Wann |
|---|---|---|
| Synchrone Aufrufe | **OpenAPI 3.1** (HTTP/JSON) | Standard für alle Aufrufe zwischen Komponenten und nach außen |
| Synchrone Aufrufe mit hoher Last | **Protobuf/gRPC** | Nur wenn das LLD eine Latenz- oder Durchsatzanforderung begründet. Dann gibt es dieselbe Operation zusätzlich in OpenAPI, damit Prüfwerkzeuge sie lesen können. |
| Ereignisse | **AsyncAPI 3.1**, Umschlag **CloudEvents 1.0** | Alles, was eine Komponente meldet, ohne auf eine Antwort zu warten |
| Datentypen | **JSON Schema 2020-12** | Gemeinsame Typen in [`vertraege/gemeinsam.yaml`](../vertraege/gemeinsam.yaml); OpenAPI und AsyncAPI verweisen darauf |
| Agenten und Werkzeuge | **MCP**, A2A | Nur an K01 (Zugang) und hinter K11 (Werkzeuge) |

Ein Vertrag ist eine Datei je Komponente und Schnittstelle: `vertraege/<kNN>-<name>.<openapi|asyncapi|proto>.yaml`.

## 2. Kennung und Versionierung

- Jeder Vertrag hat eine Kennung der Form `<komponente>.<schnittstelle>.v<major>`, etwa `k18.schluesseldienst.v1`. Sie steht in `info.x-mycelvion-vertrag`.
- Die Dokumentversion folgt SemVer. Eine **brechende Änderung** erhöht die Hauptversion und erhält einen neuen Pfad (`/v2/…`). Die alte Hauptversion bleibt mindestens ein Release lang neben der neuen bestehen (n-1), damit Updates rücknehmbar bleiben (ADR-0002).
- Nicht brechend sind: neue optionale Felder, neue Operationen, neue Fehlercodes in bestehenden Klassen. Empfänger ignorieren unbekannte Felder.
- Jede Komponente prüft in der CI, dass ihr Code die Vertragsversion erfüllt, die sie angibt (Muster Keyportis). Ein Vertrag ohne Test gilt als nicht erfüllt.

## 3. Pflichtkontext jedes Aufrufs (I-01)

| Element | Übertragung | Inhalt |
|---|---|---|
| Aufrufende Komponente | mTLS mit Workload-Zertifikat aus K18 | SPIFFE-ähnliche Kennung `spiffe://<installation>/<komponente>` |
| Identität und Auftraggeber | `Authorization: Bearer <Zugangstoken>` (K02), an den Schlüssel des Aufrufers gebunden (DPoP) | `sub` = Mensch, `act` = Agent oder Dienst, Zielgruppe genau diese Komponente |
| Zweck | Kopfzeile `Mycelvion-Zweck` | Wert aus dem Zweckkatalog von K03 |
| Lauf | Kopfzeile `Mycelvion-Lauf` | UUIDv7 des Laufs (Frage, Handlung oder Hintergrundauftrag) |
| Ablaufverfolgung | `traceparent` (W3C Trace Context) | Für K15; enthält keine Inhalte |

Hintergrundaufträge ohne Menschen (etwa Indexierung) tragen statt `sub` die Identität des Dienstes und einen Zweck aus der Klasse `system.*`. Eine Komponente lehnt Aufrufe ohne diesen Kontext ab.

## 4. Gemeinsame Typen

Festgelegt in [`vertraege/gemeinsam.yaml`](../vertraege/gemeinsam.yaml):

| Typ | Festlegung |
|---|---|
| `Kennung` | UUIDv7 (RFC 9562), zeitlich sortierbar |
| `Zeitpunkt` | RFC 3339 in UTC, Millisekunden |
| `Hash` | Mit Verfahren vorangestellt: `sha256:<hex>`; Standard SHA-256 |
| `Signatur` | JWS (RFC 7515); Tokens kompakt, Belege und Kontrollpunkte als abgetrennte JWS |
| `Schluesselverweis` | `<zweck>/<schlüssel>@<version>`, nie der Schlüssel selbst |
| `Bereich` | Kennung des Bereichs innerhalb der Installation (I-15) |
| `Nachweisverweis` | Laufnummer und Hash des Eintrags in K13 |
| `Problem` | Fehler nach RFC 9457 (siehe 5) |

## 5. Fehler und Ablehnungen

- Fehler werden als `application/problem+json` nach RFC 9457 gemeldet, mit den Zusatzfeldern `code` (stabil, maschinenlesbar, Form `<komponente>.<klasse>.<grund>`), `nachweis` (Verweis auf den Eintrag in K13) und `wiederholbar` (ja oder nein).
- **Einheitliche Ablehnung nach außen:** Wer abgelehnt wird, erfährt nur die Klasse (`verboten`, `angehalten`, `ungültig`, `nicht_verfügbar`). Der genaue Grund steht im Nachweis (Muster Keyportis). So verrät eine Ablehnung nichts über Rechte oder Regeln.
- **Anhalten ist kein Ablehnen** (ADR-0014): Fällt eine Abhängigkeit aus, antwortet die Komponente mit `angehalten` (HTTP 503) und `wiederholbar: ja`. Sie entscheidet nie ersatzweise „erlauben“.

## 6. Prüfung in der CI

- Alle Verträge werden gelintet (Spectral für OpenAPI und AsyncAPI, `buf lint` für Protobuf).
- Brechende Änderungen ohne neue Hauptversion schlagen fehl (`oasdiff`, `buf breaking`).
- Jeder Vertrag hat eine Liste der Verbraucher. Ein Vertragstest je Verbraucher läuft gegen die anbietende Komponente.

---

## 7. Verzeichnis der Verträge

Status: **Entwurf** (im LLD beschrieben, Datei vorhanden), **geplant** (aus dem HLD abgeleitet, noch ohne LLD), **angenommen** (umgesetzt und getestet).

| Kennung | Anbieter | Verbraucher | Format | Status |
|---|---|---|---|---|
| `k18.schluesseldienst.v1` | K18 | K02, K09, K11, K12, K13, K17, K19, K20 | OpenAPI | Entwurf, [Datei](../vertraege/k18-schluesseldienst.openapi.yaml) |
| `k18.pruefschluessel.v1` (JWKS) | K18 | alle Prüfer, K20, Zielsysteme | OpenAPI | Entwurf, in derselben Datei |
| `k18.ereignisse.v1` | K18 | K13, K14, K15, K17 | AsyncAPI | Entwurf, [Datei](../vertraege/k18-ereignisse.asyncapi.yaml) |
| `k18.betrieb.v1` (Zustand, Version, Wartung) | K18 | K14, K15 | OpenAPI | geplant |
| `k13.nachweis.v1` | K13 | alle | OpenAPI und gRPC | geplant |
| `k02.identitaet.v1`, `k02.zugangstoken.v1` | K02 | alle | OpenAPI, OIDC | geplant |
| `k03.entscheidung.v1` | K03 | K01, K05, K09, K10, K11, K19 | OpenAPI und gRPC | geplant |
| `k09.abruf.v1`, `k09.konnektor.v1` | K09 | K05, K06, K12 | OpenAPI | geplant |
| `k10.modell.v1` | K10 | K05, K06, K12 | OpenAPI | geplant |
| `k16.budget.v1` | K16 | K10, K19 | OpenAPI | geplant |
| `k14.halt.v1` | K14 | alle Übergänge | OpenAPI und Ereignisse | geplant |
| `k19.aktionstoken.v1` (aus `capability.v1`) | K19 | K11, K20 | OpenAPI | geplant (Stufe 2) |
| `k11.handlung.v1`, `k11.beleg.v1` | K11 | K06, K07, K20 | OpenAPI | geplant (Stufe 2) |
| `k21.meldung.v1` | K21 | K11, K15, K20 | AsyncAPI | geplant (Stufe 2) |

Der Katalog wächst mit jedem LLD.

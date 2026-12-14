# K18 Schlüssel, Paket und Betrieb: Low-Level-Design

| | |
|---|---|
| **Stand** | 14.12.2026, Entwurf 0.1 |
| **HLD** | [hld.md](hld.md) |
| **Verträge** | [`k18-schluesseldienst.openapi.yaml`](../../../vertraege/k18-schluesseldienst.openapi.yaml), [`k18-ereignisse.asyncapi.yaml`](../../../vertraege/k18-ereignisse.asyncapi.yaml), [`gemeinsam.yaml`](../../../vertraege/gemeinsam.yaml) |

---

## 1. Bausteine

```mermaid
flowchart LR
  subgraph Installation
    K[Komponenten K01 … K21] -- mTLS + Zugangstoken --> F[K18.S Fassade<br/>Rust, ≥ 2 Instanzen]
    F --> J[(Journal<br/>verkettet, dauerhaft)]
    J -. übernimmt .-> K13[K13 Nachweiskette]
    F --> A{Adapter}
    A --> S1[Sigillarch]
    A --> S2[OpenBao Transit]
    A --> S3[Azure Key Vault / Managed HSM]
    A --> S4[HSM über PKCS#11]
    F --> JW[JWKS-Endpunkt]
    CM[cert-manager + Aussteller K18.S] --> K
    FL[Flux] -->|prüft Signaturen, helm upgrade| K
    V[Velero + native Sicherungen] --> K
  end
  R[(Registry INIDIN OÜ, EU)] --> FL
```

| Baustein | Aufgabe | Technik |
|---|---|---|
| Fassade `k18-schluessel` | Einzige Schnittstelle zu Schlüsseln; Schlüsselregeln; Journal; JWKS | Rust, `axum`, `rustls`; Kryptografie zur Prüfung über `aws-lc-rs` |
| Journal | Jede Nutzung und Änderung, verkettet, vor der Antwort dauerhaft geschrieben | PostgreSQL-Tabelle nur zum Anfügen (CloudNativePG), Hash-Kette je Instanz |
| Adapter | Übersetzung auf den jeweiligen Schlüsselspeicher | Ein Rust-Modul je Speicher hinter einer gemeinsamen Schnittstelle (`trait Speicher`) |
| Workload-Zertifikate | mTLS zwischen Komponenten | cert-manager mit einem Aussteller, dessen Schlüssel in K18.S liegt; Laufzeit 24 Stunden |
| Paket | Helm-Chart, Images, Offline-Paket | Helm 3, OCI-Registry, cosign, CycloneDX |
| Updates | Automatisch und rücknehmbar | Flux (`OCIRepository` mit cosign-Prüfung, `HelmRelease` mit Rücknahme) |
| Sicherung | Kubernetes-Objekte und Datenhaltung | Velero, dazu native Sicherungen je Datenhaltung |

**Sprache (ADR-0001):** Rust für die Fassade wegen Speichersicherheit und Kryptografie, und weil Sigillarch und Mnemosarch in Rust geschrieben sind. Ihre Anbindungen (`mn-sigillarch`, Keyportis-Signierer) können übernommen werden (ADR-0016). Paket und Betrieb bestehen aus Helm, Kustomize und Flux; eigener Code nur für die Gesundheitsprüfungen bei Updates (Go, wegen der Kubernetes-Bibliotheken).

---

## 2. Datenmodell

| Objekt | Felder | Bemerkung |
|---|---|---|
| **Schlüssel** | `verweis` (`<zweck>/<name>@<version>`), `zweck`, `bereich`, `verfahren`, `speicher` (Adapter und Kennung im Speicher), `zustand` (aktiv, nur_pruefen, gesperrt, vernichtet), `angelegt`, `wechsel_faellig`, `ring` (optional) | Kein Schlüsselmaterial. Material liegt nur im Speicher. |
| **Schlüsselregel** | `zweck`, `operationen` (signieren, einwickeln, auspacken, vernichten), `erlaubte_aufrufer` (Komponentenkennungen), `benutzergebunden` (ja/nein), `max_rate`, `version`, `signatur` | Teil des Pakets; Änderung nur per Update oder signiertem Regeldokument. |
| **Ring** | `kennung`, `art` (benutzer, nachweis_person), `inhaber` (Pseudonym), `bereich`, `zustand` | Bündelt Schlüssel, die gemeinsam vernichtet werden (Analyse 9.5). |
| **Journaleintrag** | `laufnummer`, `vorgaenger_hash`, `zeit`, `aufrufer`, `sub` (Pseudonym), `lauf`, `operation`, `schluessel`, `eingabe_hash`, `ergebnis` (ok, abgelehnt, angehalten), `hash` | Nie Klartext oder Schlüsselmaterial. |
| **Vernichtungsnachweis** | `kennung`, `schluessel` bzw. `ring`, `versionen`, `beantragt`, `ausgefuehrt`, `sicherungsfrei_ab`, `guete` (N1 vom Speicher signiert, N2 von der Fassade bestätigt), `speicher_nachweis` (falls vorhanden), `signatur` | Geht als Ereignis an K13 und K17. |
| **Vernichtungsliste** | Verweise aller vernichteten Schlüssel und Ringe mit Nachweis | Liegt zusätzlich in K13; wird nach jeder Wiederherstellung erneut angewendet (6.2). |

---

## 3. Schlüsselkatalog

Jeder Schlüssel hat einen festen Zweck. Ein Zweck gehört genau einer Komponente.

| Zweck | Inhaber | Operation | Verfahren | Wechsel | Prüfschlüssel aufbewahren |
|---|---|---|---|---|---|
| `k02.zugangstoken` | K02 | signieren | ES256 (Alternative EdDSA) | 30 Tage | Höchste Token-Laufzeit + 1 Tag |
| `k19.aktionstoken` | K19 | signieren | ES256 | 30 Tage | Dauerhaft (Belege bleiben prüfbar) |
| `k11.beleg` | K11 | signieren | ES256 | 30 Tage | Dauerhaft |
| `k11.regeldokument` | K11 (Regelverwaltung) | signieren | Ed25519 | 365 Tage | Dauerhaft |
| `k13.kontrollpunkt` | K13 | signieren | Ed25519 **und** ML-DSA-65, falls der Speicher es kann | 90 Tage | Dauerhaft |
| `k18.journal` | K18 | signieren | Ed25519 | 90 Tage | Dauerhaft |
| `k18.workload-ca` | K18 | signieren | ES256 | 365 Tage, Zertifikate 24 Stunden | Bis Ablauf aller Zertifikate |
| `<komponente>.daten` | je Datenhaltung | einwickeln, auspacken | AES-256-GCM (KEK), Datenschlüssel je Objektgruppe | 365 Tage, altes Material nur zum Auspacken | Bis alle Daten neu eingewickelt sind |
| `k12.benutzer` | Ring je Benutzer | einwickeln, auspacken, **benutzergebunden** | AES-256-GCM | 365 Tage | Bis Vernichtung |
| `k13.person` | Ring je Person in der Nachweiskette | einwickeln, auspacken | AES-256-GCM | nie (nur Vernichtung) | Bis Vernichtung |
| `k18.sicherung` | K18.B | einwickeln, auspacken | AES-256-GCM | 365 Tage | Bis die letzte damit verschlüsselte Sicherung abgelaufen ist |

Das Signieren der Images und Charts geschieht **nicht** in einer Installation, sondern bei der INIDIN OÜ in der Build-Kette (5.2).

---

## 4. Schlüsseldienst

### 4.1 Operationen

Vertrag `k18.schluesseldienst.v1`. Alle Operationen außer JWKS verlangen den Pflichtkontext aus dem Schnittstellenkatalog (mTLS, Zugangstoken, Zweck, Lauf).

| Operation | Pfad | Ergebnis |
|---|---|---|
| Signieren | `POST /v1/signieren` | Signatur über einen übergebenen Hash; die Fassade sieht nie den Inhalt |
| Einwickeln | `POST /v1/einwickeln` | Neuer Datenschlüssel, im Klartext für den Aufrufer und eingewickelt zur Ablage; oder Einwickeln eines vorhandenen |
| Auspacken | `POST /v1/auspacken` | Klartext des Datenschlüssels; der Aufrufer hält ihn höchstens 5 Minuten im Speicher |
| Schlüssel anlegen | `POST /v1/schluessel` | Neuer Schlüssel oder Ring für einen Zweck aus dem Katalog |
| Schlüssel wechseln | `POST /v1/schluessel/{verweis}/wechsel` | Neue Version; alte Version geht in `nur_pruefen` |
| Vernichten | `POST /v1/vernichtungen` | Auftrag; Ergebnis ist ein Vernichtungsnachweis |
| Nachweis abrufen | `GET /v1/vernichtungen/{kennung}` | Vernichtungsnachweis |
| Prüfschlüssel | `GET /v1/jwks/{zweck}` und `/.well-known/jwks.json` | Öffentliche Schlüssel aller Versionen in `aktiv` und `nur_pruefen` |
| Zustand | `GET /v1/zustand` | Bereit, angehalten oder gestört; je Adapter |

### 4.2 Ablauf einer Signatur

```mermaid
sequenceDiagram
  participant C as Komponente (z. B. K19)
  participant F as K18.S Fassade
  participant J as Journal
  participant S as Schlüsselspeicher
  C->>F: signieren(zweck, hash, verfahren) mit mTLS, Zugangstoken, Zweck, Lauf
  F->>F: 1. Kontext vollständig? 2. Aufrufer laut Schlüsselregel erlaubt? 3. Halt aus K14? 4. Rate?
  F->>J: Eintrag „beantragt“ dauerhaft schreiben
  F->>S: Signatur über Hash
  S-->>F: Signatur
  F->>J: Eintrag „ausgeführt“ mit Hash der Signatur dauerhaft schreiben
  F-->>C: Signatur, Schlüsselverweis mit Version
```

- Die Fassade signiert **nur Hashes** (SHA-256 bzw. SHA-384). Das Bilden des Inhalts und des Hashes bleibt beim Aufrufer.
- Ohne dauerhaft geschriebenen Eintrag gibt es keine Signatur (I-03; Muster Sigillarch 9.3, Punkt 4).
- Schlägt der Speicher fehl, wird „angehalten“ geantwortet, nie ersatzweise lokal signiert.

### 4.3 Schlüsselregeln und Aufruferprüfung

Die Fassade prüft in fester Reihenfolge und bricht beim ersten Fehler ab:

1. mTLS-Zertifikat gültig und von `k18.workload-ca`; Komponentenkennung aus dem Zertifikat.
2. Zugangstoken gültig (Signatur über JWKS von K02, Zielgruppe `k18`, Bindung an den Schlüssel der aufrufenden Komponente).
3. Zweck des Schlüssels gehört zur Komponente laut Schlüsselregel; Operation ist erlaubt.
4. Bei `benutzergebunden`: `sub` des Zugangstokens ist der Inhaber des Rings (4.5).
5. Kein Halt aus K14 für Schlüssel, Komponente oder Installation.
6. Rate innerhalb `max_rate`.

Die Schlüsselregeln sind Teil des Pakets (Datei `schluesselregeln.yaml` im Chart) und werden beim Start gegen ihre Signatur geprüft. Ablehnungen folgen dem Fehlermodell des Katalogs: nach außen nur die Klasse, der Grund im Journal.

### 4.4 Adapter und Fähigkeiten

Jeder Adapter meldet beim Start seine Fähigkeiten. Die Fassade misst sie mit einer Probe (Muster Keyportis: was nicht nachgewiesen ist, gilt als nicht vorhanden).

| Fähigkeit | Sigillarch | OpenBao Transit | Azure Key Vault / Managed HSM | HSM (PKCS#11) |
|---|---|---|---|---|
| ES256, Ed25519 signieren | ja | ja | ES256 ja; Ed25519 zu prüfen | je Gerät |
| ML-DSA-65 signieren | ja | zu prüfen (L18-3) | zu prüfen (L18-3) | je Gerät |
| Einwickeln/Auspacken (AES-256-GCM) | ja | ja | ja (Managed HSM; im Standard-Tresor RSA-Wrap) | ja |
| Vernichten sofort | ja, mit Bestätigung aller Knoten | ja (`deletion_allowed`) | nein: weiches Löschen mit Aufbewahrung 7 bis 90 Tage, danach endgültig | ja (`C_DestroyObject`) |
| Signierter Vernichtungsnachweis vom Speicher | **ja** (Zertifikat mit „sicherungsfrei ab“) | nein | nein | nein |
| Ringe gemeinsam vernichten | ja | nein (Fassade vernichtet einzeln) | nein (Fassade vernichtet einzeln) | je Gerät |
| Betrieb als Container | nein (eigene VMs) | ja | Dienst von Azure | Gerät oder Dienst |
| Ohne Bindung an einen Cloud-Anbieter | ja | ja | nein | ja |

Standard je Betriebsort und Profil:

| Profil | Betriebsort | Standardspeicher | Alternative |
|---|---|---|---|
| `klein` (k3s, eine VM) | B, C | OpenBao im Cluster | Sigillarch auf eigenen VMs |
| `standard` (Kubernetes, hochverfügbar) | A | Azure Key Vault Managed HSM | OpenBao im Cluster, wenn der Kunde Azure nicht binden will (I-20) |
| `standard` | B | HSM des Kunden | Sigillarch oder OpenBao |
| `standard` | C | Sigillarch auf eigenen VMs (von uns betrieben) | OpenBao |

Für Entwicklung und Tests gibt es einen Adapter `speicher-test` mit Schlüsseln im Arbeitsspeicher. Die Fassade startet mit ihm nur, wenn das Profil `entwicklung` gesetzt ist; in jedem anderen Profil verweigert sie den Start.

### 4.5 Schlüssel je Benutzer (I-13)

- Jeder Benutzer mit persönlichem Speicher erhält einen Ring `k12.benutzer/<pseudonym>`. Das Pseudonym bildet K02; die Fassade kennt keine Namen.
- Auspacken eines Datenschlüssels aus diesem Ring ist nur erlaubt, wenn **(a)** die aufrufende Komponente K12 (oder ein Agent über K06 im Auftrag des Benutzers) ist **und (b)** das Zugangstoken genau diesen Benutzer als `sub` nennt. Eine Administratorrolle ersetzt das nie.
- Ein Agent im Auftrag des Benutzers trägt dessen `sub` und sich selbst als `act`; das reicht nach (b), wenn die Delegation den persönlichen Speicher umfasst (geprüft durch K03 vor dem Aufruf; die Fassade prüft nur `sub`).
- **Restrisiko:** Wer den Schlüsselspeicher selbst verwaltet, könnte ihn ohne Fassade nutzen. Gegenmaßnahmen: Speicherzugang getrennt vom Plattformbetrieb; Zugriffe des Speichers werden, wo der Speicher es kann, in das Journal übernommen; HSM auf Wunsch. Das Restrisiko steht in der Dokumentation für Kunden.

### 4.6 Journal und Nachweiskette

- Jede Instanz der Fassade führt eine eigene Hash-Kette im Journal (Laufnummer, Hash des Vorgängers). Je 1.000 Einträge oder je Minute signiert die Fassade einen Abschnitt mit `k18.journal`.
- K13 übernimmt die Abschnitte über das Ereignis `k18.journal.abschnitt` und bestätigt sie. Erst dann darf die Fassade Einträge im Journal älter als 30 Tage entfernen.
- **Gegenseitige Abhängigkeit mit K13:** K13 signiert seine Kontrollpunkte über die Fassade. Diese Signaturen stehen im Journal wie jede andere Nutzung. K13 nimmt sie in den *nächsten* Kontrollpunkt auf. So entsteht keine Schleife.
- Ist K13 länger als 15 Minuten nicht erreichbar, hält die Fassade an (außer für `k13.kontrollpunkt`, damit K13 wieder anlaufen kann). Das ist I-03.

### 4.7 Wechsel und Prüfschlüssel

- Wechsel läuft automatisch nach dem Katalog in 3. Die neue Version wird zuerst im JWKS veröffentlicht und erst nach einer Vorlaufzeit (Standard: 1 Stunde) zum Signieren verwendet, damit Prüfer sie kennen.
- Alte Versionen gehen in `nur_pruefen`. Prüfschlüssel für dauerhaft prüfbare Zwecke werden außerdem in K13 abgelegt, damit Nachweise auch nach einem Austausch des Speichers prüfbar bleiben.
- Bei Verdacht auf Kompromittierung: Notwechsel über K14 („Schlüssel sperren“), Zustand `gesperrt`, Ereignis an K19 und K02 (offene Tokens werden ungültig).

### 4.8 Vernichtung mit Nachweis (O-04)

```mermaid
sequenceDiagram
  participant A as Auftraggeber (K17 oder K12)
  participant F as K18.S Fassade
  participant S as Schlüsselspeicher
  participant K13 as K13
  A->>F: vernichten(ring oder schluessel, grund, auftrag)
  F->>F: Regel prüfen (nur K17, K12 für eigene Ringe, K13 für k13.person)
  F->>F: Eintrag in Vernichtungsliste (Zustand „beantragt“)
  F->>S: vernichten (je Version, bei Ringen alle Schlüssel)
  S-->>F: Bestätigung, ggf. signiertes Zertifikat (Sigillarch)
  F->>F: sicherungsfrei_ab = max(Speicherangabe, ältester Ablauf einer Sicherung mit diesem Schlüssel)
  F->>F: Vernichtungsnachweis bilden und signieren (k18.journal)
  F->>K13: Ereignis k18.schluessel.vernichtet mit Nachweis
  F-->>A: Vernichtungsnachweis
```

- **Güte N1:** Der Speicher liefert einen eigenen signierten Nachweis (Sigillarch). Er wird unverändert in den Nachweis aufgenommen.
- **Güte N2:** Der Speicher bestätigt nur (OpenBao, PKCS#11). Die Fassade bezeugt die Vernichtung mit ihrer eigenen Signatur.
- **Key Vault:** Der Schlüssel wird gelöscht und, wenn der Schutz vor dem endgültigen Löschen es zulässt, sofort endgültig gelöscht. Sonst nennt `sicherungsfrei_ab` das Ende der Aufbewahrungszeit. Bis dahin ist der Schlüssel in der Fassade gesperrt. Ob das für den Kunden gleichwertig ist, wird mit dem ersten Kunden für Betriebsort A geklärt (L18-2).
- Ein Nachweis wird nie als „vollständig“ gemeldet, solange `sicherungsfrei_ab` in der Zukunft liegt. K17 zeigt beide Zeitpunkte an.

### 4.9 Workload-Zertifikate

- cert-manager stellt jeder Komponente ein Zertifikat mit der Kennung `spiffe://<installation>/<komponente>` aus. Laufzeit 24 Stunden, Erneuerung nach 16 Stunden.
- Der Schlüssel des Ausstellers liegt in K18.S (`k18.workload-ca`); cert-manager ruft die Fassade über einen eigenen Aussteller-Adapter auf.
- Fällt die Fassade aus, laufen vorhandene Zertifikate bis zu 8 Stunden weiter. Das ist die einzige Funktion, die einen Ausfall des Schlüsseldienstes kurz überbrückt.

### 4.10 Fehlerfälle

| Fall | Verhalten |
|---|---|
| Speicher nicht erreichbar | `k18.angehalten.speicher` (503, wiederholbar). Kein Ersatzschlüssel. Ereignis an K14 und K15. |
| Journal nicht schreibbar | `k18.angehalten.journal` (503). Keine Operation wird ausgeführt. |
| K13 länger als 15 Minuten nicht erreichbar | Halt außer `k13.kontrollpunkt` (4.6). |
| Aufrufer nicht berechtigt | `k18.verboten.regel` (403). Grund nur im Journal. |
| Benutzergebunden, `sub` passt nicht | `k18.verboten.regel` (403), gleiche Antwort wie oben. |
| Schlüssel gesperrt oder vernichtet | `k18.verboten.zustand` (403). |
| Rate überschritten | `k18.angehalten.rate` (429, wiederholbar). |
| Adapter meldet Fähigkeit, Probe schlägt fehl | Fähigkeit gilt als nicht vorhanden; Start nur, wenn kein Pflichtzweck sie braucht. |

---

## 5. Paket

### 5.1 Aufbau

```
charts/mycelvion/
  Chart.yaml                  Version = Plattformversion
  values.yaml                 Vorgaben
  profile/
    klein.yaml                k3s, eine VM, je Dienst eine Instanz, OpenBao
    standard.yaml             Kubernetes, hochverfügbar, ≥ 2 Instanzen
    entwicklung.yaml          speicher-test erlaubt, nur für CI
  betriebsort/
    a-azure.yaml              Key Vault, Workload Identity, Azure Disk/Files
    b-rechenzentrum.yaml      HSM oder Sigillarch, Speicherklassen des Kunden
    c-inidin.yaml             Sigillarch, Fernzugang für Betrieb durch uns
  charts/                     Teil-Charts je Komponente (k01 … k21) und je Datenhaltung
  schluesselregeln.yaml       Schlüsselregeln (4.3), signiert
  netzwerk.yaml               erlaubte Verbindungen (6.3)
```

- Eine Installation entsteht aus `values.yaml` + einem Profil + einem Betriebsort + den Werten des Kunden.
- Datenhaltungen laufen über Operatoren (z. B. CloudNativePG für PostgreSQL). Welche Datenhaltung welche Komponente nutzt, legen die LLDs von K09, K12 und K13 fest. K18 gibt vor: Container, Verschlüsselung mit `<komponente>.daten`, Sicherung nach 6.2.

### 5.2 Build-Kette (bei der INIDIN OÜ)

1. Bau reproduzierbar je Komponente; Basis-Images ohne Shell (distroless) wo möglich.
2. **SBOM** je Image (CycloneDX) und Herkunftsnachweis (SLSA-Provenance).
3. **Lizenzprüfung** gegen die Positivliste aus ADR-0011; ein Verstoß bricht den Bau ab. Übernommener Code aus eigenen Projekten wird mit Herkunft und Commit in `NOTICE` geführt (ADR-0016).
4. Signatur von Images, Chart, SBOM und Provenance mit cosign. Der Signaturschlüssel liegt in einem HSM oder Sigillarch der INIDIN OÜ, nicht in der CI.
5. Ablage in der OCI-Registry der INIDIN OÜ in der EU. Kunden können in eine eigene Registry spiegeln.

### 5.3 Offline-Paket

Ein signiertes Archiv mit Chart, allen Images, SBOMs, Signaturen, Prüfschlüssel für cosign und einer Prüfanleitung. Für Installationen ohne Internet; Updates kommen auf demselben Weg. Der Zeitstempel für K13 wird dann nachgereicht (ADR-0006).

### 5.4 Betriebsort A: Azure

- **Variante A1:** Angebot als Kubernetes-Anwendung im Azure Marketplace auf AKS des Kunden. Die Bereitstellung installiert Flux und das Chart mit Profil `standard` und Betriebsort `a-azure`.
- **Variante A2:** Für kleine Kunden eine Vorlage (Bicep), die eine VM mit k3s anlegt und das Chart mit Profil `klein` installiert.
- Zugriff auf Key Vault über Workload Identity, ohne gespeicherte Geheimnisse.
- Ob der Betrieb durch uns als Managed Application läuft oder der Kunde selbst betreibt, ist eine Vertragsfrage; das Paket unterstützt beides.

---

## 6. Betrieb

### 6.1 Updates

| Schritt | Festlegung |
|---|---|
| Kanäle | `stabil` (Standard, alle 2 Wochen) und `schnell` (wöchentlich); Sicherheitskorrekturen sofort in beiden |
| Bezug | Flux `OCIRepository` mit Prüfung der cosign-Signatur gegen den Prüfschlüssel der INIDIN OÜ; unsignierte Charts werden nie angewendet |
| Vorher | Sicherung (6.2) und Prüfung, dass alle Verträge der neuen Version die n-1-Regel erfüllen |
| Datenbanken | Nur „erweitern, dann zurückbauen“: Version n fügt hinzu, frühestens Version n+1 entfernt. Damit läuft n-1 weiter auf dem neuen Schema. |
| Ausrollen | Je Komponente schrittweise; Gesundheitsprüfungen: Bereitschaft, Fehlerquote, Vertragsproben, Kette in K13 ohne Lücke |
| Rücknahme | Automatisch durch Flux, wenn eine Gesundheitsprüfung 10 Minuten lang fehlschlägt |
| Nachweis | Jedes Update und jede Rücknahme als Ereignis `k18.update.*` in K13 |
| Kunde steuert | Wartungsfenster, Kanal, Aufschub bis zu 30 Tage (Sicherheitskorrekturen bis 7 Tage) |

### 6.2 Sicherung und Wiederherstellung

- Velero sichert die Kubernetes-Objekte; jede Datenhaltung sichert zusätzlich mit ihrem eigenen Verfahren (z. B. CloudNativePG mit kontinuierlicher Sicherung). Alle Sicherungen sind mit `k18.sicherung` verschlüsselt.
- Standard: täglich vollständig, kontinuierlich für Datenbanken, Aufbewahrung 30 Tage. Ziel Wiederherstellung: Datenverlust höchstens 15 Minuten, Dauer höchstens 4 Stunden.
- Die Fassade führt je Schlüssel, welche Sicherungen ihn noch enthalten. Daraus folgt `sicherungsfrei_ab` (4.8).
- **Nach jeder Wiederherstellung**, bevor ein Übergang wieder öffnet:
  1. Die Fassade wendet die Vernichtungsliste aus K13 erneut an. Schlüssel, die nach der Sicherung vernichtet wurden, werden sofort gesperrt und erneut vernichtet (I-09).
  2. K19 widerruft alle offenen Aktions-Tokens, K02 alle Zugangstokens (HLD K19).
  3. K13 prüft die Kette auf Lücken und vermerkt die Wiederherstellung.
  4. K14 hebt den Halt erst nach diesen drei Schritten auf, mit Beobachtungsphase.
- Wiederherstellung wird je Installation vierteljährlich geübt, für Betriebsort C von uns, für A und B mit einem Werkzeug, das der Kunde ausführen kann.

### 6.3 Netzwerk

- Standard in jedem Namensraum: jeder Verkehr verboten (NetworkPolicy). Erlaubt wird nur, was in `netzwerk.yaml` steht.
- Eingang von außen nur zu K01 (und zum JWKS-Endpunkt für Zielsysteme und Guardians).
- Ausgang nach außen nur für: K09 (Quellen), K10 (Modellanbieter), K11 (Ziele, Stufe 2), K13 (Zeitstempeldienst), K02 (IDM), Flux (Registry). Je Ziel als Liste von Rechnernamen über einen Ausgangs-Proxy.
- Intern: nur mTLS mit Workload-Zertifikaten (4.9).

### 6.4 Beobachtung

- OpenTelemetry Collector als Teil des Pakets; Ablaufverfolgung, Kennzahlen und Protokolle aller Komponenten.
- Protokolle enthalten keine Inhalte und keine Klarnamen; Personen nur als Pseudonym. Auswertung je Person ist ausgeschlossen (I-12); K15 fasst zusammen.
- Kennzahlen von K18: Signaturen je Zweck, Latenz der Fassade (Ziel: 95. Perzentil ≤ 20 ms ohne Speicherlatenz), Fehlerquote je Adapter, Alter der ältesten offenen Journalübernahme, Tage bis zum nächsten Wechsel je Schlüssel.

### 6.5 Zugriff durch uns

- Für Betriebsort A (wenn wir betreiben) und C: Zugriff nur auf Anfrage, zeitlich begrenzt (Standard 4 Stunden), vom Kunden freigegeben und als Ereignis in K13. Kein dauerhafter Zugang.
- Auf Inhalte und persönlichen Speicher gibt es auch dann keinen Zugriff (I-13, 4.5).

---

## 7. Sicherheit

| Bedrohung | Gegenmaßnahme |
|---|---|
| Komponente missbraucht fremden Schlüssel | Schlüsselregeln je Zweck und Komponente; mTLS-Kennung; Journal |
| Diebstahl eines privaten Schlüssels | Schlüssel verlassen den Speicher nie; Fassade sieht nur Hashes; Notwechsel über K14 |
| Gefälschtes Update | cosign-Prüfung durch Flux; Prüfschlüssel der INIDIN OÜ im Paket und außerhalb veröffentlicht |
| Administrator liest persönlichen Speicher | Benutzergebundene Ringe (4.5); Restrisiko dokumentiert |
| Wiederherstellung bringt gelöschte Daten zurück | Vernichtungsliste wird nach jeder Wiederherstellung angewendet (6.2) |
| Lieferkette (Abhängigkeiten) | SBOM, Lizenz- und Schwachstellenprüfung in der CI, Provenance |
| Seitliche Bewegung im Cluster | Netzwerk standardmäßig verboten, nur mTLS, Ausgang nur über Proxy |
| Post-Quanten-Risiko für lang lebende Nachweise | Doppelte Signatur der Kontrollpunkte, sobald der Speicher ML-DSA kann; Verfahren steht in jeder Signatur |

---

## 8. Tests

| Art | Inhalt |
|---|---|
| Vertragstests | `k18.schluesseldienst.v1` gegen jede Adapter-Kombination, mit denselben Fällen |
| Adapter-Tests | Sigillarch und OpenBao als Container in der CI; Key Vault gegen eine Testumgebung in Azure (nächtlich); PKCS#11 gegen SoftHSM |
| Eigenschaften | Keine Signatur ohne Journaleintrag; benutzergebundene Ringe nie ohne passendes `sub`; Hash-Kette lückenlos |
| Ausfall | Speicher, Journal und K13 einzeln abschalten; erwartet: Anhalten, kein Ersatzschlüssel |
| Updates | Jede Version: Installation n-1 → n → Rücknahme → n auf k3s und AKS in der CI |
| Wiederherstellung | Sicherung, Vernichtung eines Rings, Wiederherstellung; erwartet: Ring bleibt vernichtet |
| Paket | Signaturen, SBOM und Lizenzen werden in der CI wie bei einem Kunden geprüft |
| Leistung | 2.000 Signaturen je Sekunde je Instanz der Fassade mit OpenBao (Ziel; zu messen) |

---

## 9. Offene Punkte

| Nr. | Frage | Vorschlag |
|---|---|---|
| L18-1 | Sigillarch als Container für k3s? | Vorerst OpenBao für `klein`; Container-Paket für Sigillarch mit dem Sigillarch-Projekt klären |
| L18-2 | Ist der Löschnachweis bei Key Vault (Aufbewahrung 7 bis 90 Tage) für Kunden gleichwertig? | Kürzeste Aufbewahrung (7 Tage) als Vorgabe; mit erstem Kunden für Betriebsort A klären |
| L18-3 | Können OpenBao und Key Vault ML-DSA-65 signieren? | Beim Bau prüfen; bis dahin Kontrollpunkte nur mit Ed25519 |
| L18-4 | Registry der INIDIN OÜ: selbst betrieben oder Dienst eines EU-Anbieters? | Im Projekt entscheiden, bevor das erste Paket ausgeliefert wird |
| L18-5 | Gesundheitsprüfungen: eigener Code oder Flagger? | Erst Flux mit Bereitschaftsprüfungen; Flagger, wenn schrittweise Verteilung nach Last nötig wird |

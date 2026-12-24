# Namespace-Übersicht VBXW

VBXW verarbeitet HTML-Seiten und führt darin eingebettete `<vbx>`-Blöcke aus.
Diese Übersicht zeigt, welche VBX-Namespaces in VBXW-Seiten verfügbar sind und
wie sie aktiviert werden.

## In VBXW verfügbar

| Namespace | Aktivierung | Verwendung |
|---|---|---|
| `web` | immer verfügbar | Anfrage, Antwort, Formulare, Validierung, Sessions, Anmeldung, CSRF, Uploads, Templates und HTML-Ausgabe. Kein `#use` nötig. |
| Global-Funktionen | immer verfügbar | Sprachfunktionen wie `Len`, `Trim`, `UCase` und Kontrollstrukturen. |
| `app` | Standardmodul, kein `#use` nötig | Anwendungs- und Prozessumgebung; Werte schützen. |
| `math`, `array`, `date`, `file`, `folder` | Standardmodule, kein `#use` nötig | Rechnen, Datenstrukturen, Datum/Uhrzeit und Dateizugriff. |
| `net` | `#use net` | Ausgehende Netzwerk- und HTTP-Funktionen mit SSRF-Schutz und Größenlimits. |
| `json` | `#use json` | JSON lesen, schreiben und abfragen. Zustandslose Funktionen für Anfragen; die Engine ist prozessweiter Speicher. |
| `map` | `#use map` | Maps erzeugen und bearbeiten, etwa für JSON-Antworten. |
| `password` | `#use password` | Passwort-Hashing mit Argon2id, Prüfung und Parameterkontrolle. |
| `convert`, `crypt`, `db`, `debug`, `smtp`, `string`, `template` | jeweiliges `#use` | Einheiten/Konvertierung, Kryptografie-Hilfen, Datenbanken, Diagnose, E-Mail, Textverarbeitung und Vorlagen. |

Optional freigegeben sind damit genau `convert`, `crypt`, `db`, `debug`,
`json`, `map`, `net`, `password`, `smtp`, `string` und `template`. Die
Standardmodule `math`, `array`, `date`, `file`, `folder` sowie `global` und
`app` sind ohne `#use` registriert. Das Modul `web` wird von VBXW bei jeder
Seite automatisch ergänzt. Andere optionale Namespaces werden beim Übersetzen
abgelehnt.

Beispiele:

```vbx
#use json,map
```

```vbx
#use net
```

## Hinweise zur Verwendung

- **`web`** deckt alle Daten der laufenden Anfrage ab: Query-Parameter,
  Formularwerte, Header, Cookies, Sessions, CSRF-Token, Uploads und Antworten.
  Die vollständige Referenz steht in [`md/web.md`](md/web.md).
- **`net`** ist für ausgehende HTTP- und Netzwerkzugriffe gedacht. Alle
  Aufrufe laufen synchron und belegen bis zu ihrem Ende einen Platz im Limit
  `request.max_concurrent`. Private und lokale Ziele sind durch den
  standardmäßig aktiven SSRF-Schutz blockiert, sofern sie nicht ausdrücklich
  in `security.ssrf.allow` freigegeben wurden. Antwortgrößen sind begrenzt.
  Einzelheiten und Nutzungsregeln stehen in
  [`docs/VBXW-Namespaces.md`](docs/VBXW-Namespaces.md).
- **`json`**: `json.Parse`, `json.FromJSON`, `json.ToJSON` und die
  Suchfunktionen sind zustandslos und für Anfragedaten geeignet. Funktionen
  wie `json.Load`, `json.ParseToEngine`, `json.Set` und `json.Delete` arbeiten
  auf einem prozessweit gemeinsamen Speicher und sind nicht für
  anfragebezogene Daten geeignet.
- **`file` und `folder`** greifen mit den Rechten des Serverprozesses auf das
  Dateisystem zu. Seiten sind vertrauenswürdiger Anwendungscode; Benutzereingaben
  dürfen keine Pfade bestimmen.
- **`db`, `smtp`, `crypt` und `debug`** nur einsetzen, wenn sie fachlich
  benötigt werden. Zugangsdaten und andere Geheimnisse gehören nicht in
  Seiten, Protokolle oder Antworten. `Secure Dim` schützt vertrauliche Werte
  zur Laufzeit (siehe [`docs/VBXW-Namespaces.md`](docs/VBXW-Namespaces.md)).
- Die zeitliche Begrenzung des Anfrage-Bodys (`request.max_body`) und des
  Antwortpuffers schützt vor übergroßen Anfragen, nicht vor beliebig langen
  Datei- oder Datenbankzugriffen. Seiten sollten ihre Eingaben selbst
  begrenzen.

## Abgelehnte Namespaces

Optionale Namespaces, die nicht in der Freigabeliste stehen, werden beim
Übersetzen abgelehnt. `Secure Dim` ist ein Sprachmittel von VBXW und kein
Namespace; es wird direkt in `<vbx>`-Blöcken verwendet.

## Referenzen

- [VBXW: freigegebene Namespaces und Secure Dim](docs/VBXW-Namespaces.md)
- [VBXW-Hauptleitfaden](docs/VBXW.md)
- [`web.*`-Funktionsreferenz](md/web.md)
- [FastCGI-Betrieb](docs/VBXW-FastCGI.md)

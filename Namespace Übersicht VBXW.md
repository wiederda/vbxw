# Namespace-Übersicht VBXW

VBXW verarbeitet HTML-Seiten und führt darin eingebettete `<vbx>`-Blöcke aus.
Diese Übersicht beschreibt, welche VBX-Namespaces technisch verfügbar sind
und welche Nutzung für VBXW vorgesehen ist.

## In VBXW verfügbar

| Namespace | Aktivierung | Status und Hinweise |
|---|---|---|
| `web` | Immer verfügbar | VBXW-eigener Namespace für Anfrage, Antwort, Formulare, Sessions, CSRF, Uploads und HTML-Ausgabe. Kein `#use` nötig. |
| `net` | `#use net` | Ausgehende Netzwerk- und HTTP-Funktionen. Freigegeben mit den Einschränkungen aus [docs/VBXW-Namespaces.md](docs/VBXW-Namespaces.md#3-namespace-net). |
| `json` | `#use json` | JSON-Verarbeitung. Freigegeben; zustandslose Funktionen eignen sich für Anfragen, der dateibasierte Engine-Speicher ist prozessweit. Details in [docs/VBXW-Namespaces.md](docs/VBXW-Namespaces.md#4-namespace-json). |
| `map` | `#use map` | Map-Hilfsfunktionen, zum Beispiel zum Zusammenstellen von JSON-Antworten. |
| `password` | `#use password` | Passwort-Hashing und -Prüfung; Details und Beispiel stehen in [docs/VBXW-Namespaces.md](docs/VBXW-Namespaces.md#5-passwort-hashing). |
| freigegebene `stdlib`-Namespaces | jeweiliges `#use` | VBXW akzeptiert die in der Eignungstabelle aufgeführten Module. Andere optionale Namespaces werden beim Übersetzen abgelehnt. |

## VBXC-Namespaces und Eignung für VBXW

VBXC enthält folgende allgemeinen Namespaces. Die mit **ja** markierten sind
die sinnvolle Grundauswahl für Seiten; **bedingt** bedeutet, dass sie nur bei
konkretem Bedarf und mit den genannten Schutzmaßnahmen eingesetzt werden
sollten. **Nein** bezeichnet Funktionen, die typischerweise nicht in einer
Webanfrage ausgeführt werden sollten.

| Namespace | In VBXC | Für VBXW | Einschätzung |
|---|---:|---|---|
| `array` | Standard | Ja | Daten in Seiten und Antworten verarbeiten. |
| `date` | Standard | Ja | Datum und Uhrzeit formatieren und berechnen. |
| `math` | Standard | Ja | Rechenfunktionen ohne externe Nebenwirkungen. |
| `app` | Standard | Nein | Prozess- und Skriptumgebung; selten sinnvoll für Seiten und kann interne Pfade offenlegen. |
| `file`, `folder` | Standard | Bedingt | Nur mit festen, serverseitig kontrollierten Pfaden. Benutzereingaben dürfen keine Dateipfade bestimmen. |
| `convert`, `string` | Optional (`#use`) | Ja | Konvertierung und Textverarbeitung. |
| `json`, `map` | Optional (`#use`) | Ja | JSON-Ein-/Ausgabe und Aufbau von Datenstrukturen. |
| `template` | Optional (`#use`) | Ja | Serverseitige Vorlagen; dynamische HTML-Ausgabe mit `html/template` ist vorzuziehen. |
| `password` | Optional (`#use`) | Ja | Passwort-Hashing und Prüfung, etwa für Anmeldung. |
| `crypt` | Optional (`#use`) | Bedingt | Kryptografische Hilfsfunktionen; Schlüssel und Klartext sorgfältig behandeln. |
| `net` | Optional (`#use`) | Bedingt | Ausgehende Netzwerkzugriffe; blockierend und ohne allgemeine SSRF-Sperre. Nur feste, vertrauenswürdige Ziele. |
| `db` | Optional (`#use`) | Bedingt | Für datenbankgestützte Seiten geeignet, sofern Abfragen parametrisiert sind. DB-Aufrufe sind synchron; keine SQL-Zusammensetzung aus Eingaben. |
| `geo` | Optional (`#use`) | Bedingt | Geodatenabfrage über externe Dienste; blockierend und gibt Suchdaten nach außen. |
| `smtp` | Optional (`#use`) | Bedingt | E-Mail-Versand; Zugangsdaten schützen und Versandfrequenz begrenzen. |
| `websocket` | Optional (`#use`) | Bedingt | Externe dauerhafte Verbindungen; Laufzeit, Handles und blockierende Aufrufe beachten. |
| `export` | Optional (`#use`) | Bedingt | Datenexporte können große Dateien und lange Laufzeiten verursachen. Nur kontrollierte Eingaben und Ziele. |
| `cert`, `acme`, `keystore` | Optional (`#use`) | Nein | Zertifikate, Schlüssel und ACME-Verwaltung gehören in Administration oder Bereitstellung. |
| `7z`, `picture` | Optional (`#use`) | Nein | Datei- und Bildverarbeitung kann CPU, Speicher und Dateisystem stark beanspruchen. |
| `proc`, `computer`, `service`, `reg`, `win` | Optional (`#use`) | Nein | Prozess-, System-, Dienst- oder Registry-Zugriff aus Webanfragen vermeiden. `reg` und `win` sind zudem plattformabhängig. |
| `ad`, `ssh`, `sftp`, `git`, `kuma`, `makemkv` | Optional (`#use`) | Nein | Administrations-, Infrastruktur- oder Gerätefunktionen; nicht für allgemeine Webanfragen freigeben. |
| `debug` | Optional (`#use`) | Bedingt | Für Diagnose und Assertions verfügbar; in produktiven Seiten keine sensiblen Werte protokollieren. |
| `env` | Optional (`#use`) | Nein | Prozessumgebung kann Geheimnisse enthalten. |
| `api`, `timer` | Optional (`#use`) | Nein | VBXD-spezifische Module; `api` wird in VBXW explizit abgelehnt, `timer` ist für den Dienstbetrieb bestimmt. |
| `web` | VBXW-eigen | Ja | Automatisch registriert; für HTTP-Anfragen, Antworten, Formulare und Sessions. |

`global`-Funktionen wie `Len`, `Trim` und `UCase` sind unabhängig von
`#use` verfügbar. Die Standardmodule `math`, `array`, `date`, `file`, `folder`
und `app` sind ebenfalls ohne `#use` registriert. Die VBXC-Standards sagen
nichts darüber aus, ob eine Funktion für einen öffentlichen Webserver sicher
ist. VBXW-Code läuft synchron; langsame Datei-, Datenbank- und Netzwerkzugriffe
können deshalb die Bearbeitung weiterer Anfragen verzögern.

Optional freigegeben sind `convert`, `crypt`, `db`, `debug`, `json`, `map`,
`net`, `password`, `smtp`, `string` und `template`; `web` wird automatisch
ergänzt. Andere optionale VBXC-Namespaces werden beim Übersetzen abgelehnt.

VBXW ergänzt `web` bei jeder Seite automatisch. Optionale Namespaces werden
üblicherweise mit `#use` im `<vbx>`-Block angegeben, zum Beispiel:

```vbx
#use json,map
```

## Nicht verfügbar

| Namespace / Sprachmittel | Grund |
|---|---|
| `api` | Gehört zur VBXD-Dienstruntime und wird in VBXW-Seiten abgelehnt. |
| `__secure` | Interner Namespace für die Umsetzung von `Secure Dim`; keine öffentliche API. |
| `net.Html` | Nicht über `#use net` erreichbar, da die Funktion intern dem Modul `encode` zugeordnet ist. HTML-Ausgabe bitte mit `web.Html` escapen. |

`Secure Dim` ist ein VBXW-spezifisches Sprachmittel und kein öffentlicher
Namespace. Es kann in `<vbx>`-Blöcken verwendet werden, ohne `__secure`
anzugeben.

## Hinweise zur Auswahl

- Für eingehende HTTP-Daten und Antworten `web` verwenden.
- Für ausgehende HTTP-Aufrufe `net` nur mit festen, vertrauenswürdigen Zielen
  einsetzen. `net`-Aufrufe können die Verarbeitung anderer Anfragen verzögern;
  weitere Grenzen und Risiken beschreibt die Namespace-Referenz.
- `json`-Funktionen wie `Parse`, `FromJSON` und `ToJSON` sind zustandslos.
  `json.Load` und `json.Save` verwenden dagegen einen prozessweiten Zustand und
  sollten nicht als anfragebezogener Speicher behandelt werden.
- Die technische Verfügbarkeit eines `stdlib`-Namespaces ist keine
  Sicherheitsempfehlung. Insbesondere Datei-, Prozess-, Netzwerk-, Dienst-
  und Systemfunktionen sollten vor Einsatz in Webanfragen einzeln bewertet
  werden.

## Referenzen

- [VBXW: freigegebene Namespaces und Secure Dim](docs/VBXW-Namespaces.md)
- [VBXW-Architektur und Seitenmodell](docs/VBXW.md)
- [`web.*`-Funktionsreferenz](md/web.md)

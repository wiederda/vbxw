# VBXW – Freigegebene Namespaces und Secure Dim

- **Stand:** 2026-12-14
- **Grundlage:** Untersuchung „Empfehlung VBX-Komponenten“ (Namespace-Überblick
  sowie `net`/`json`)
- **Umfang:** Freigabe und Nutzungsregeln für `net` und `json` in serverseitigen
  `<vbx>`-Blöcken sowie Referenz für `Secure Dim`

Dieses Dokument beschreibt, welche allgemeinen VBX-Namespaces in VBXW für den
produktiven Einsatz freigegeben sind und wie sie verwendet werden. Es ergänzt
`docs/VBXW.md`, ersetzt aber nicht die dort beschriebene Server- und
Sicherheitsarchitektur.

---

## 1. Freigabestatus

| Komponente | Status | Zugang in VBXW |
|---|---|---|
| `web` | freigegeben, immer verfügbar | automatisch in jeder Seite |
| `net` | freigegeben, optional | `#use net` |
| `json` | freigegeben, optional | `#use json` |
| `Secure Dim` | freigegeben, VBXW-spezifisch | Sprachmittel in `<vbx>`-Blöcken |

VBXW prüft optionale `#use`-Module beim Übersetzen gegen eine feste Allowlist.
Freigegeben sind `convert`, `crypt`, `db`, `debug`, `json`, `map`, `net`,
`password`, `smtp`, `string` und `template`; `web` wird automatisch ergänzt.
Andere optionale Module sowie `api` und der interne Secure-Namespace werden
abgelehnt. Die allgemeinen Standardmodule und globalen Funktionen bleiben
unabhängig von `#use` verfügbar.

`net` und `json` liegen in `stdlib` und sind damit auch in VBXC, VBXR und VBXD
vorhanden. Die hier beschriebenen Regeln gelten für den Einsatz in VBXW-Seiten.

---

## 2. Aktivierung

- Beide Namespaces werden über `#use` im `<vbx>`-Block aktiviert:
  `#use net`, `#use json` oder gemeinsam `#use net,json`.
- Modulnamen werden getrimmt und kleingeschrieben; Groß-/Kleinschreibung ist
  unkritisch.
- `web` muss nicht angegeben werden; VBXW ergänzt es bei jeder Seite.
- `net.Html` ist in der Registry dem Modul `encode` zugeordnet und daher über
  `#use net` **nicht** erreichbar. Stattdessen `web.Html` verwenden; die
  Registrierung von `net.Html` ist ein bekannter Fehler und wird nicht als
  eigener Anwendungsfall freigegeben.
- `api` ist in VBXW gesperrt. Der interne Namespace `__secure` ist nicht
  öffentlich und darf nicht verwendet werden.
- Die Beispiele in diesem Dokument verwenden zusätzlich `map` (Aufbau von
  JSON-Antworten) und `password` (Passwort-Hashing). Beide sind optional und
  benötigen ebenfalls `#use`.

---

## 3. Namespace `net`

`net` stellt ausgehende Netzwerk- und HTTP-Aufrufe bereit. Es ergänzt `web`,
das ausschließlich eingehende Anfragen verarbeitet. Alle ausgehenden Zugriffe
unterliegen in VBXW dem standardmäßig aktiven SSRF-Schutz (siehe Abschnitt 3.3
und `docs/VBXW.md`).

### 3.1 Funktionsumfang

**Ausgehendes HTTP**

| Funktion | Signatur | Verhalten |
|---|---|---|
| `net.Get` | `url [, token, retries, baseDelayMs, maxDelayMs]` | GET, Standard-Timeout 15 s, Retry bei Netzwerkfehler/5xx/429, Body im Speicher begrenzt durch `security.net.max_response_size` |
| `net.Post` | `url, data [, token, retries, baseDelayMs, maxDelayMs]` | POST, JSON wird an `{`/`[` erkannt, sonst Formularinhalt; sonst wie `net.Get` |
| `net.PostFile` | `url, pfad, contentType [, token, retries, baseDelayMs, maxDelayMs, timeoutMs]` | sendet eine Datei als Body; Upload wird vollständig in den Speicher gelesen, die Antwort des Ziels unterliegt `security.net.max_response_size` |
| `net.Download` | `url [, path, token, retries, baseDelayMs, maxDelayMs]` | lädt eine Datei direkt in das Ziel; nur HTTP 200, **kein Timeout**, überschreibt das Ziel; Dateigröße begrenzt durch `security.net.max_download_size` |
| `net.Available` | `url` | prüft Erreichbarkeit (HEAD, bei Fehler GET, 5 s), 2xx gilt als erreichbar |
| `net.Status` | `[url]` | ohne Argument letzter Statuscode, mit URL HEAD-Abfrage; globaler Zustand |

**Namensauflösung und TCP**

| Funktion | Signatur | Verhalten |
|---|---|---|
| `net.Resolve` | `host, type [, dnsServer]` | Auflösung mit 5 s Timeout; hängt an den DNS-Server immer `:53` an |
| `net.ResolveAll` | `host` | alle IPv4-/IPv6-Adressen, ohne eigenen Timeout |
| `net.CanResolve` | `host [, dnsServer]` | prüft Auflösbarkeit (2 s), entfernt Schema und Pfad |
| `net.Connect` | `host, port` | TCP-Verbindungstest, 3 s |
| `net.Ping` | `host [, port]` | TCP-Test, 2 s, Standardport 443 |

**Diagnose und Netzwerkinformationen**

| Funktion | Signatur | Verhalten |
|---|---|---|
| `net.LocalIPs` | `()` | aktive lokale IPv4-Adressen ohne Loopback/Link-Local |
| `net.MACs` | `()` | MAC-Adressen aktiver Schnittstellen |
| `net.PublicIP` | `()` | externe IP über drei Provider, je 5 s |
| `net.IPIsValid` | `ip` | prüft IPv4/IPv6-Syntax |
| `net.LastStatus` | `()` | letzter Statuscode, prozessweit global |

**Spezialfälle**

| Funktion | Signatur | Verhalten |
|---|---|---|
| `net.PostForm` | `url, token, title, message [, link]` | Gotify-Push, Token als URL-Parameter |
| `net.WakeOnLan` | `mac [, broadcastIP, port]` | UDP-Magic-Packet, Standardport 9 |
| `net.Html` | `text` | wie `web.Html`; über `#use net` nicht erreichbar |

### 3.2 Freigegebene Verwendung

**Empfohlen**

- `net.Get`, `net.Post` für ausgehende HTTP-Aufrufe, etwa an VBXD oder eine
  interne API.
- `net.Available` für einen einfachen Erreichbarkeitstest vor einer Aktion.
- `net.IPIsValid` für die Prüfung von Adresseingaben.
- `net.Resolve`, `net.ResolveAll`, `net.CanResolve` für Diagnose, solange der
  DNS-Server ohne Port angegeben wird.

**Bedingt freigegeben**

- `net.Status` und `net.LastStatus`: nur für Diagnose; der Status ist
  prozessweit und nicht requestbezogen.
- `net.Connect`, `net.Ping`: Health-Checks, aber synchron und blockierend.
- `net.LocalIPs`, `net.MACs`, `net.PublicIP`: geben Netzwerkinformationen
  preis; nur in kontrollierten Seiten einsetzen.
- `net.PostFile`, `net.Download`: nur mit festen, serverseitig bestimmten
  Pfaden und Zielen. `net.Download` hat kein Timeout und überschreibt die
  Zieldatei ohne Rückfrage.

**Nicht freigegeben**

- `net.PostForm` (Gotify-Spezialfall, Token in der URL).
- `net.WakeOnLan` (Infrastruktursteuerung aus Webseiten).
- `net.Html` (durch `web.Html` ersetzt; zusätzlich Registrierungsfehler).

### 3.3 Nutzungsregeln

- **Blockierendes Verhalten:** Ein langsamer Netzaufruf blockiert andere
  Seitenanfragen nicht, belegt aber bis zu seinem Ende einen Platz im Limit
  `request.max_concurrent`. Timeouts und Retries klein halten und `net` nicht
  in stark frequentierten Seiten einsetzen.
- **Größenbegrenzung ausgehender HTTP-Antworten:** In VBXW gelten
  `security.net.max_response_size` (Standard `10mb`) für alle in den Speicher
  gelesenen Antworten und `security.net.max_download_size` (Standard `10mb`)
  für die Zieldatei von `net.Download`. Die Grenzen prüfen die tatsächlich
  empfangenen Bytes, auch ohne `Content-Length`, bei Chunked Transfer Encoding
  und nach Dekomprimierung. `net.PostFile` begrenzt nur die Antwort, nicht den
  Upload. Bei Überschreitung brechen die Funktionen den Empfang ab, schließen
  die Verbindung und liefern einen Fehlerwert; `net.Download` entfernt die
  unvollständige Datei. Die Begrenzung ist VBXW-spezifisch und gilt nicht in
  VBXC, VBXR oder VBXD.
- **SSRF-Schutz (Standard aktiv):** Private, lokale, link-locale, reservierte
  und Cloud-Metadaten-Ziele sind ohne exakte Freigabe blockiert; öffentliche
  Ziele bleiben erreichbar. Freigaben stehen ausschließlich in
  `security.ssrf.allow` als `IP:PORT` bzw. `[IPv6]:PORT` (keine Hostnamen,
  Wildcards, Netzbereiche oder Zonen-IDs). Geprüft werden alle
  `net`-Funktionen einschließlich DNS, TCP, UDP, HTTP, Redirects und
  IPv4-gemappter IPv6-Adressen; DNS-Antworten werden vollständig geprüft und
  die Verbindung wird an die geprüfte IP gebunden. Unbehandelte Fehler liefern
  `403` (blockiert), `502` (Netzwerk-/Verbindungsfehler) oder `504`
  (Timeout); Protokolle enthalten keine Zugangsdaten oder vertraulichen
  Request-Daten. Beim Start wird jeder Allowlist-Eintrag auf Erreichbarkeit
  geprüft und protokolliert; nicht erreichbare Ziele verhindern den Start
  nicht und sind keine dauerhafte Freigabe.
- **Keine Header-Steuerung:** Neben `User-Agent` und den Auth-Präfixen lassen
  sich keine eigenen Header setzen. Verfügbar sind `gl:` (GitLab),
  `gh:`/`b:` (Bearer) und `a:` (roher Authorization-Header); ohne Präfix wird
  Bearer verwendet.
- **Nur GET/POST/HEAD:** PUT, PATCH und DELETE stehen nicht zur Verfügung.
- **Pfade:** `net.PostFile` und `net.Download` lösen relative Pfade gegen das
  Arbeitsverzeichnis des Prozesses auf, nicht gegen `server.root`. Absolute
  Pfade sind erlaubt. Es gibt keine Sandbox.
- **Fehlerbehandlung:** `net`-Funktionen liefern bei Fehlern einen Fehlerwert.
  Dieser kann nicht in einer Variablen gespeichert werden; Aufrufe mit
  `Try/Catch` absichern.

### 3.4 Beispiel

```vbx
#use net

Try
    Dim antwort = net.Get("https://api.example.internal/status")
    web.SetContentType("application/json")
    web.Write(antwort)
Catch err
    web.SetStatus(502)
    web.SetContentType("text/plain")
    web.Write("Upstream nicht erreichbar")
End Try
```

---

## 4. Namespace `json`

`json` verarbeitet JSON. Der Namespace kennt zwei getrennte Nutzungsmodi:
zustandslose Funktionen und Funktionen auf einem prozessweit globalen
Dokument.

### 4.1 Zustandslos (für Anfragen und Antworten)

| Funktion | Signatur | Verhalten |
|---|---|---|
| `json.Parse` | `jsonStr` | prüft nur die Syntax (`true` oder Fehlerwert) |
| `json.FromJSON` | `jsonString` | wandelt beliebiges JSON in Map/Array um |
| `json.ToJSON` | `daten` | erzeugt kompaktes JSON |
| `json.PropertyCount` | `objekt` | Anzahl der Top-Level-Eigenschaften |
| `json.Merge` | `target, source` | flaches Zusammenführen, verändert `target` |
| `json.SetInObject` | `obj, key, wert` | setzt ein Feld in einer Map |
| `json.Search` | `jsonStr, key` | erstes Vorkommen rekursiv; leerer String bei Fehler |
| `json.SearchAll` | `jsonStr, key` | alle Vorkommen rekursiv |
| `json.SearchWhereGet` | `jsonStr, returnKey, cond…` | erste passende oberste Ebene |
| `json.SearchWhereExists` | `jsonStr, cond…` | ob ein oberstes Objekt passt |
| `json.SearchDeepWhereGet` | `jsonStr, returnKey, cond…` | rekursive Suche mit Bedingungen |
| `json.SearchDeepWhereGetContains` | `jsonStr, returnKey, cond…` | wie zuvor, `~` als Teilstringsuche |

Diese Funktionen sind für Request-Daten, JSON-Endpunkte und die Auswertung
externer Antworten freigegeben. Sie halten keinen Zustand zwischen Anfragen.

### 4.2 Engine-basiert (prozessweiter Speicher)

| Funktion | Signatur | Verhalten |
|---|---|---|
| `json.Load` | `pfad` | lädt ein JSON-Objekt aus einer Datei |
| `json.Save` | `[pfad]` | speichert atomar; ohne Pfad gilt der zuletzt geladene Pfad |
| `json.ParseToEngine` | `jsonStr` | lädt ein JSON-Objekt in den globalen Speicher |
| `json.Get` | `pfad` | liest über Punkt-Notation und Array-Indizes |
| `json.Set` | `pfad, wert` | setzt einen Wert, legt Zwischenknoten an |
| `json.Delete` | `pfad` | entfernt einen Schlüssel |
| `json.Exists` | `pfad` | prüft Existenz |
| `json.Keys` | `pfad` | sortierte Schlüsselliste |
| `json.Append` | `pfad, wert` | hängt an ein Array an |
| `json.ToArray` | `pfad` | liefert ein Array |
| `json.Query` | `pfad, filter` | `filter` im Format `schlüssel=wert`; vergleicht die oberste Array-Ebene exakt |
| `json.FindKey` | `pfad, wert` | sucht im Objekt am Pfad nach einem Wert und liefert den Schlüssel |
| `json.RenameKey` | `pfad, alt, neu` | benennt einen Schlüssel um |
| `json.SetKey` | `pfad, key, wert` | setzt einen direkten Schlüssel |

Die Engine ist ein **prozessweit globales Singleton**. Ihr Inhalt bleibt über
Anfragen und Seiten hinweg erhalten. Sie ist deshalb nur für bewusst
serverweiten Zustand geeignet, nicht für requestbezogene Daten.

### 4.3 Nutzungsregeln

- **Request-Daten** immer über `json.FromJSON` und `json.ToJSON` verarbeiten.
  `json.Load` und `json.ParseToEngine` akzeptieren nur JSON-Objekte, keine
  Arrays; Arrays über `json.FromJSON` einlesen.
- **Kein Request-Zustand in der Engine:** `json.ParseToEngine`, `json.Set` und
  `json.Delete` verändern den globalen Speicher für alle nachfolgenden Seiten.
- **Pfade:** `json.Load` löst den Pfad gegen das Arbeitsverzeichnis des
  Prozesses auf. `json.Save` übernimmt einen explizit übergebenen Pfad
  unverändert; ohne Pfad gilt der geladene Pfad. Es gibt keine Bindung an
  `server.root`.
- **Fehlerverhalten:** `json.Search`, `json.SearchWhereGet` und
  `json.SearchWhereExists` liefern bei ungültigem JSON still `""` bzw. `false`;
  die übrigen Funktionen liefern einen Fehlerwert. Rückgaben mit `Try/Catch`
  oder `IsError` prüfen.
- **Bekannte Einschränkungen:** `json.Delete` kürzt Array-Elemente im
  Eltern-Slice nicht. `json.Append` ersetzt einen Nicht-Array-Wert still durch
  ein neues Array. `json.SearchDeepWhereGet` vergleicht Schlüssel
  case-sensitiv, `json.SearchDeepWhereGetContains` case-insensitiv.
- **Ressourcen:** Es gibt keine Größen- oder Tiefenbegrenzung in den
  JSON-Funktionen. `request.max_body` begrenzt nur den Anfragetext, nicht
  Dateien oder externe Antworten.
- **Erfolgswert:** Engine-Funktionen liefern bei Erfolg den String `"ok"`
  (nicht `"OK"`).

### 4.4 Beispiel

```vbx
#use json,map

Try
    Dim roh = web.Body()
    Dim eingabe = json.FromJSON(roh)

    Dim antwort = map.Create()
    map.Set(antwort, "status", "ok")
    map.Set(antwort, "name", json.Search(roh, "name"))

    web.SetContentType("application/json")
    web.Write(json.ToJSON(antwort))
Catch err
    Dim fehler = map.Create()
    map.Set(fehler, "error", "ungültige Anfrage")

    web.SetStatus(400)
    web.SetContentType("application/json")
    web.Write(json.ToJSON(fehler))
End Try
```

---

## 5. Secure Dim

`Secure Dim` kennzeichnet Variablen, deren Werte nicht an Browser, Protokolle
oder Fehlermeldungen gelangen dürfen. Die Kennzeichnung ist eine reine
VBXW-Funktion; VBXC, VBXR und VBXD kennen `Secure` nicht. Die ausführliche
Beschreibung der Umsetzung steht in `docs/VBXW.md`, Abschnitt 7.1.

### 5.1 Syntax

```vbx
#use password

Secure Dim pw = web.Form("password")
Secure Dim token
token = web.Form("token")
```

Zulässig sind `Secure Dim name` und `Secure Dim name = ausdruck`, auch mit
mehreren Namen. Arrays, `Const`, `Public` und eine Kombination mit anderen
Anweisungen werden abgelehnt.

### 5.2 Regeln

- Jeder Wert, der aus einem geschützten Ausdruck entsteht, bleibt geschützt:
  Zuweisungen, Verkettungen, Funktionsparameter, Rückgabewerte, Array- und
  Map-Elemente sowie Schleifenvariablen.
- Als unkritische Verarbeitung gelten nur `Len`, `IsEmpty`, `password.Hash`,
  `password.Verify` und `password.NeedsRehash`. Hashes dürfen ausgegeben
  werden, Klartextpasswörter nicht.
- Geschützte Werte dürfen nicht an `web.Write`, `web.Html`, `web.Render`,
  `web.RenderFile`, die Formularhilfen, `web.Redirect`, `web.SetHeader`,
  `web.SetCookie`, `web.SetContentType`, `Print`/`Println`, `debug.Assert`
  oder `debug.AssertEquals` übergeben werden. Die Übersetzung lehnt das mit
  einer Zeilenangabe ab.
- Die statische Prüfung ist eine Absicherung, keine Garantie. Dynamische Pfade
  und indirekte Datenbank- oder Dateizugriffe kann sie nicht sehen.
- Zur Laufzeit wird die Antwort vollständig gepuffert. Enthält Body, Header,
  Cookie oder Redirect-Ziel einen geschützten Wert, wird die Antwort verworfen,
  ein Sicherheitsereignis ohne den Wert protokolliert und neutral `500`
  ausgeliefert. `Print`-Ausgaben werden vor der Weitergabe geprüft;
  Fehlerprotokolle werden redigiert, das Zugriffsprotokoll maskiert
  vertrauliche Query-Parameter.
- Geschützte Werte gelten nur für die aktuelle Anfrage. Jede Anfrage besitzt
  einen eigenen Speicher.
- Erkannt werden mindestens Rohwert, HTML-escaped, URL-kodiert sowie
  JSON-/JavaScript-escaped. Weitere Transformationen sind nicht abgedeckt.
- Werte unter acht Zeichen werden nur als eigenständiger Wert erkannt, nicht
  als Teilstring.
- Passwortfelder sollen `type="password"` verwenden und per `POST` übertragen
  werden, nicht über Query-Strings.

### 5.3 Beispiel

```vbx
#use password

Secure Dim pw = web.Form("password")

If Len(pw) = 0 Then
    web.Write("Passwort fehlt")
Else
    Dim hash = password.Hash(pw)
    web.Write(web.Html(hash))
End If
```

---

## 6. Sicherheitsgrenzen dieser Freigabe

- **Feste Freigabe statt Website-Rechten:** Die Allowlist gilt für alle VBXW-
  Seiten gemeinsam und kann nicht pro Website oder Route eingeschränkt werden.
  Die Standardmodule `app`, `file` und `folder` sind außerdem unabhängig von
  `#use` verfügbar; Seiten bleiben vertrauenswürdiger Anwendungscode.
- **SSRF-Schutz und Antwortgrenzen vorhanden, übrige Härtung offen:** Der
  standardmäßig aktive SSRF-Schutz mit exakter IP:Port-Allowlist
  (`security.ssrf`), DNS-Pinning, Redirect-Neuprüfung und Startprüfung sowie
  die konfigurierbaren Antwortgrenzen (`security.net`) sind umgesetzt.
  `net.Download` hat weiterhin kein Timeout und überschreibt Ziele ohne
  Rückfrage; `net` bleibt synchron und blockierend.
- **Keine Isolation der JSON-Engine:** Der globale Zustand bleibt bestehen.
- **Kein Plugin-Konzept:** WASM-Plugins werden weiterhin über `#use` geladen,
  laufen im Prozess und sind nicht pro Website isoliert.

Mögliche nächste Schritte sind die konfigurierbare Freigabe pro Website und
festen Timeouts für ausgehende HTTP-Aufrufe (insbesondere `net.Download`).
Antwortgrößen- und Ziel-/Redirect-Policy sind umgesetzt. Bekannte
`net`-Grenzen sind `net.Html` (Modul `Encode`), `net.Status` (vertauschte
Registerfelder) und `net.Resolve` (unbedingtes `:53`).

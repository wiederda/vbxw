# VBXW – Freigegebene Namespaces und Secure Dim

Dieses Dokument beschreibt die in VBXW-Seiten freigegebenen Namespaces, die
Nutzungsregeln für `net` und `json` sowie das Sprachmittel `Secure Dim`. Der
Hauptleitfaden steht in [`VBXW.md`](VBXW.md), die `web.*`-Funktionen in
[`../md/web.md`](../md/web.md).

## 1. Freigabe und Aktivierung

Folgende Namespaces und Module stehen in VBXW-Seiten zur Verfügung:

| Bereich | Aktivierung |
|---|---|
| `web` | automatisch in jeder Seite |
| Global-Funktionen (`Len`, `Trim`, `UCase`, …) | immer verfügbar |
| Standardmodule `math`, `app`, `array`, `date`, `file`, `folder` | ohne `#use` verfügbar |
| optionale Module `convert`, `crypt`, `db`, `debug`, `json`, `map`, `net`, `password`, `smtp`, `string`, `template` | `#use <modul>` |

Optionale Module werden mit `#use` in einem `<vbx>`-Block eingebunden,
einzeln oder mit Komma getrennt:

```vbx
#use json,map
#use net
```

- Modulnamen werden getrimmt und unabhängig von der Schreibweise ausgewertet.
- `web` muss nicht angegeben werden und wird bei jeder Seite automatisch
  ergänzt.
- Andere optionale Namespaces werden beim Übersetzen mit einer Fehlermeldung
  abgelehnt.
- Die Freigabe gilt für alle Seiten der VBXW-Instanz. Sie lässt sich nicht pro
  Website oder Route einschränken.

Die vollständige Referenz von `web` steht in [`../md/web.md`](../md/web.md).
Für `net` und `json` gelten die folgenden Regeln.

## 2. Namespace `net`

`net` stellt ausgehende Netzwerk- und HTTP-Funktionen bereit und ergänzt
`web`, das eingehende Anfragen verarbeitet. Alle ausgehenden Zugriffe
unterliegen dem standardmäßig aktiven SSRF-Schutz und den konfigurierbaren
Größenbegrenzungen.

### 2.1 Funktionsumfang

**Ausgehendes HTTP**

| Funktion | Signatur | Verhalten |
|---|---|---|
| `net.Get` | `url [, token, retries, baseDelayMs, maxDelayMs]` | GET; Standard-Timeout 15 s, Wiederholung bei Netzwerkfehler/5xx/429; Antwort im Speicher durch `security.net.max_response_size` begrenzt |
| `net.Post` | `url, data [, token, retries, baseDelayMs, maxDelayMs]` | POST; JSON wird an `{`/`[` erkannt, sonst Formularinhalt; sonst wie `net.Get` |
| `net.PostFile` | `url, pfad, contentType [, token, retries, baseDelayMs, maxDelayMs, timeoutMs]` | sendet eine Datei als Body; die Antwort des Ziels unterliegt `security.net.max_response_size` |
| `net.Download` | `url [, path, token, retries, baseDelayMs, maxDelayMs]` | lädt eine Datei in das Ziel; nur HTTP 200, **kein Timeout**, überschreibt das Ziel; Dateigröße durch `security.net.max_download_size` begrenzt |
| `net.Available` | `url` | prüft Erreichbarkeit (HEAD, bei Fehler GET, 5 s); 2xx gilt als erreichbar |
| `net.Status` | `[url]` | ohne Argument letzter Statuscode, mit URL HEAD-Abfrage; prozessweiter Zustand |

**Namensauflösung und TCP**

| Funktion | Signatur | Verhalten |
|---|---|---|
| `net.Resolve` | `host, type [, dnsServer]` | Auflösung mit 5 s Timeout; `dnsServer` wird mit `:53` ergänzt |
| `net.ResolveAll` | `host` | alle IPv4-/IPv6-Adressen |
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
| `net.LastStatus` | `()` | letzter Statuscode, prozessweit |

**Weitere Funktionen**

| Funktion | Signatur | Verhalten |
|---|---|---|
| `net.PostForm` | `url, token, title, message [, link]` | Push-Benachrichtigung (Gotify-Format); Token als URL-Parameter |
| `net.WakeOnLan` | `mac [, broadcastIP, port]` | UDP-Magic-Packet, Standardport 9 |

### 2.2 Empfohlene Verwendung

- `net.Get` und `net.Post` für ausgehende HTTP-Aufrufe an feste, vertrauenswürdige
  Ziele.
- `net.Available` für einen einfachen Erreichbarkeitstest.
- `net.IPIsValid` für die Prüfung von Adresseingaben.
- `net.Resolve`, `net.ResolveAll` und `net.CanResolve` für Diagnosezwecke.

Bedingt einsetzen:

- `net.Status` und `net.LastStatus` nur zur Diagnose; der Status ist
  prozessweit und nicht requestbezogen.
- `net.Connect` und `net.Ping` für Health-Checks; sie sind synchron und
  blockierend.
- `net.LocalIPs`, `net.MACs` und `net.PublicIP` geben Netzwerkinformationen
  preis und gehören nur in kontrollierte Seiten.
- `net.PostFile` und `net.Download` nur mit festen, serverseitig bestimmten
  Pfaden. `net.Download` hat kein Timeout und überschreibt die Zieldatei ohne
  Rückfrage.
- `net.PostForm` und `net.WakeOnLan` sind Spezialfälle für Infrastruktur und
  Push-Benachrichtigungen und sollten nur bei konkretem Bedarf verwendet
  werden.

### 2.3 Nutzungsregeln

- **Blockierendes Verhalten:** Ein langsamer Netzaufruf blockiert andere
  Seitenanfragen nicht, belegt aber bis zu seinem Ende einen Platz im Limit
  `request.max_concurrent`. Timeouts und Wiederholungen klein halten und `net`
  nicht in stark frequentierten Seiten einsetzen.
- **Größenbegrenzung ausgehender Antworten:** `security.net.max_response_size`
  (Standard `10mb`) begrenzt alle in den Speicher gelesenen HTTP-Antworten,
  `security.net.max_download_size` (Standard `10mb`) begrenzt die Zieldatei
  von `net.Download`. Geprüft werden die tatsächlich empfangenen Bytes, auch
  ohne `Content-Length`, bei Chunked Transfer Encoding und nach
  Dekomprimierung. Bei Überschreitung werden Empfang und Verbindung abgebrochen
  und ein Fehlerwert geliefert; `net.Download` entfernt die unvollständige
  Datei. `net.PostFile` begrenzt nur die Antwort des Ziels, nicht die
  hochgeladene Datei.
- **SSRF-Schutz (Standard aktiv):** Private, lokale, link-locale, reservierte
  und Cloud-Metadaten-Ziele sind ohne exakte Freigabe blockiert; öffentliche
  Ziele bleiben erreichbar. Freigaben stehen ausschließlich in
  `security.ssrf.allow` als exakte Paare `IP:PORT` bzw. `[IPv6]:PORT` (keine
  Hostnamen, Wildcards, Netzbereiche oder Zonen-IDs). Geprüft werden alle
  ausgehenden Zugriffe einschließlich DNS, TCP, UDP, HTTP, Weiterleitungen und
  IPv4-gemappter IPv6-Adressen. DNS-Antworten werden vollständig geprüft und
  die Verbindung an die geprüfte IP gebunden. Unbehandelte Fehler liefern
  `403` (blockiert), `502` (Netzwerk-/Verbindungsfehler) oder `504` (Timeout);
  Protokolle enthalten keine Zugangsdaten oder vertraulichen Anfragedaten. Die
  Freigabeliste gilt für alle Seiten der Instanz. Nicht erreichbare Einträge
  verhindern den Start nicht.
- **Keine Header-Steuerung:** Neben `User-Agent` lassen sich keine eigenen
  Header setzen. Als Token-Präfixe sind `gl:` (GitLab), `gh:`/`b:` (Bearer)
  und `a:` (roher Authorization-Header) vorgesehen; ohne Präfix wird Bearer
  verwendet.
- **Nur GET/POST/HEAD:** PUT, PATCH und DELETE stehen nicht zur Verfügung.
- **Pfade:** `net.PostFile` und `net.Download` lösen relative Pfade gegen das
  Arbeitsverzeichnis des Prozesses auf, nicht gegen `server.root`. Absolute
  Pfade sind erlaubt. Es gibt keine Sandbox; Ziele und Pfade müssen fest und
  kontrolliert sein.
- **Fehlerbehandlung:** `net`-Funktionen liefern bei Fehlern einen Fehlerwert.
  Aufrufe mit `Try/Catch` absichern.

### 2.4 Beispiel

```vbx
#use net

Try
    Dim antwort = net.Get("https://upstream.example.internal/status")
    web.SetContentType("application/json")
    web.Write(antwort)
Catch err
    web.SetStatus(502)
    web.SetContentType("text/plain")
    web.Write("Upstream nicht erreichbar")
End Try
```

## 3. Namespace `json`

`json` verarbeitet JSON. Der Namespace kennt zustandslose Funktionen für
Anfragedaten und Funktionen auf einem prozessweit globalen Dokumentspeicher.

### 3.1 Zustandslos (für Anfragen und Antworten)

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
externer Antworten gedacht. Sie halten keinen Zustand zwischen Anfragen.

### 3.2 Engine-basiert (prozessweiter Speicher)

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

Die Engine ist ein prozessweit gemeinsamer Speicher. Ihr Inhalt bleibt über
Anfragen und Seiten hinweg erhalten. Sie ist nur für bewusst serverweiten
Zustand geeignet, nicht für requestbezogene Daten.

### 3.3 Nutzungsregeln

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
  `json.SearchWhereExists` liefern bei ungültigem JSON `""` bzw. `false`; die
  übrigen Funktionen liefern einen Fehlerwert. Rückgaben mit `Try/Catch` oder
  `IsError` prüfen.
- **Bekannte Einschränkungen:** `json.Delete` kürzt Array-Elemente im
  Eltern-Slice nicht. `json.Append` ersetzt einen Nicht-Array-Wert durch ein
  neues Array. `json.SearchDeepWhereGet` vergleicht Schlüssel
  case-sensitiv, `json.SearchDeepWhereGetContains` case-insensitiv.
- **Ressourcen:** Es gibt keine Größen- oder Tiefenbegrenzung in den
  JSON-Funktionen. `request.max_body` begrenzt nur den Anfragetext, nicht
  Dateien oder externe Antworten.
- **Erfolgswert:** Engine-Funktionen liefern bei Erfolg den String `"ok"`.

### 3.4 Beispiel

```vbx
#use json,map

Try
    Dim roh = web.Body()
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

## 4. Secure Dim

`Secure Dim` kennzeichnet Variablen, deren Werte nicht an Browser, Protokolle
oder Fehlermeldungen gelangen dürfen. Die Kennzeichnung ist eine
VBXW-Funktion und gilt nur für den VBX-Code in VBXW-Seiten.

### 4.1 Syntax

```vbx
#use password

Secure Dim pw = web.Form("password")
Secure Dim token
token = web.Form("token")
```

Zulässig sind `Secure Dim name` und `Secure Dim name = ausdruck`, auch mit
mehreren Namen. Arrays, `Const`, `Public` und eine Kombination mit anderen
Anweisungen werden abgelehnt.

### 4.2 Regeln

- Jeder Wert, der aus einem geschützten Ausdruck entsteht, bleibt geschützt:
  Zuweisungen, Verkettungen, Funktionsparameter, Rückgabewerte, Array- und
  Map-Elemente sowie Schleifenvariablen.
- Als unkritische Verarbeitung gelten `Len`, `IsEmpty`, `password.Hash`,
  `password.Verify` und `password.NeedsRehash`. Hashes dürfen ausgegeben
  werden, Klartextpasswörter nicht. CSRF-Tokens und Session-IDs sind keine
  automatischen Geheimnisse und dürfen wie bisher ausgegeben werden, solange
  sie nicht selbst als `Secure` deklariert sind.
- Geschützte Werte dürfen nicht an `web.Write`, `web.Html`, `web.Render`,
  `web.RenderFile`, die Formularhilfen (`web.TextBox`, `web.TextArea`,
  `web.Input`, `web.Hidden`, `web.CheckBox`, `web.RadioButton`,
  `web.ListBox`, `web.ComboBox`, `web.Button`, `web.Label`), `web.Redirect`,
  `web.SetHeader`, `web.SetCookie`, `web.SetContentType`, `Print`/`Println`,
  `debug.Assert` oder `debug.AssertEquals` übergeben werden. Die Übersetzung
  lehnt solche direkten Ausgaben mit einer Zeilenangabe ab.
- Die statische Prüfung ist eine Absicherung, keine Garantie. Dynamische
  Pfade wie `web.TextBox("password")` ohne Wert oder indirekte Datei- und
  Datenbankzugriffe kann sie nicht erkennen. Deshalb prüft VBXW zusätzlich die
  tatsächliche Ausgabe zur Laufzeit.
- Laufzeitprüfung: Die Antwort wird vollständig gepuffert. Enthält Body,
  Header, Cookie oder Redirect-Ziel einen geschützten Wert, wird die gesamte
  Antwort verworfen, ein Sicherheitsereignis ohne den Wert protokolliert und
  neutral `500` ausgeliefert. `Print`-Ausgaben werden vor der Weitergabe an
  Konsole bzw. Debug-Log geprüft und bei einem Treffer blockiert;
  Fehlerprotokolle werden redigiert. Das Zugriffsprotokoll erfasst nur
  Methode, Pfad ohne Query-String, Status, Größe und Dauer und keine
  Query-Parameter oder sonstigen vertraulichen Anfragedaten.
- Geschützte Werte gelten nur für die aktuelle Anfrage. Jede Anfrage besitzt
  einen eigenen Speicher; parallele oder aufeinanderfolgende Anfragen sehen
  keine fremden Geheimnisse.
- Erkannt werden mindestens Rohwert, HTML-escaped, URL-kodiert sowie
  JSON-/JavaScript-escaped. Weitere Transformationen (etwa Verschlüsselung
  oder eigene Kodierungen) sind nicht abgedeckt.
- Werte unter acht Zeichen werden nur als eigenständiger Wert erkannt, nicht
  als Teilstring, um Fehlalarme zu vermeiden.
- Passwortfelder sollen `type="password"` verwenden und per `POST` übertragen
  werden, nicht über Query-Strings.

### 4.3 Beispiel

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

## 5. Grenzen und Betriebshinweise

- **Feste Freigabe:** Die Allowlist gilt für alle VBXW-Seiten gemeinsam. Die
  Standardmodule `file` und `folder` sowie die übrigen Standardmodule sind
  unabhängig von `#use` verfügbar. Seiten bleiben vertrauenswürdiger
  Anwendungscode; Benutzereingaben dürfen keine Datei- oder Systemzugriffe
  steuern.
- **Ausgehende Zugriffe:** Der SSRF-Schutz und die Größenlimits sind
  standardmäßig aktiv. `net.Download` hat weiterhin kein Timeout, und `net`
  bleibt synchron und blockierend.
- **JSON-Engine:** Der globale Speicher wird nicht pro Anfrage isoliert. Für
  requestbezogene Daten die zustandslosen Funktionen verwenden.
- **Geheimnisse:** Zugangsdaten, Passwörter und Tokens nicht in Seiten,
  Protokolle oder Fehlermeldungen schreiben. Für vertrauliche Werte
  `Secure Dim` verwenden und Passwörter ausschließlich als Argon2id-Hash
  speichern.

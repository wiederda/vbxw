# VBXW

VBXW ist ein eigenständiger Webserver für HTML-Seiten mit eingebettetem
VBX-Code. Er liefert normale `.html`- und `.htm`-Seiten sowie statische Dateien
aus und führt die `<vbx>`-Codeblöcke einer Seite bei jeder Anfrage serverseitig
aus. Für Formulare, Sessions, Anmeldung, CSRF-Schutz, Uploads und ausgehende
Netzwerkaufrufe stehen fertige VBX-Funktionen bereit.

VBXW ist ein eigenständiges Projekt und nutzt den gemeinsamen Kern
`vbx-core` (VBX-Sprache, Compiler, VM und allgemeine Module). Andere Projekte,
die `vbx-core` verwenden, sind davon getrennt; eine gemeinsame Nutzung mit
ihnen ist möglich, aber nicht erforderlich.

Für den Einstieg:

- [`../README.md`](../README.md) – Schnellstart und Projektüberblick
- [`VBXW-FastCGI.md`](VBXW-FastCGI.md) – Betrieb hinter Apache oder nginx
- [`VBXW-Namespaces.md`](VBXW-Namespaces.md) – freigegebene Namespaces, `net`,
  `json` und `Secure Dim`
- [`../md/web.md`](../md/web.md) – vollständige Referenz der `web.*`-Funktionen

## 1. Schnellstart

Die mitgelieferte Demo zeigt Seiten, Sessions, Fragmente, Formulare,
Validierung, CSRF-Schutz und Partials:

```bash
go run ./cmd/vbxw -config beispiele/vbxw-demo/config.json
```

Danach im Browser öffnen: `http://127.0.0.1:9080/`

Ein eigenes Projekt braucht nur eine kleine `config.json` und ein
Dokumentenverzeichnis:

```json
{
  "server": {
    "root": "./www",
    "address": "127.0.0.1",
    "port": 8080
  }
}
```

```html
<!-- www/index.html -->
<h1>Hallo</h1>
<vbx>
    Dim name = web.Query("name", "Welt")
    web.Write("<p>Hallo " & web.Html(name) & "!</p>")
</vbx>
```

```bash
go run ./cmd/vbxw -config config.json
```

## 2. Aufbau von VBXW

| Pfad | Aufgabe |
|---|---|
| `vbxw` (Paket) | Serverkern: HTTP/HTTPS, Routing, statische Dateien, Middleware |
| `fastcgi/` | FastCGI-Transport und Listener |
| `configfile/` | `config.json` und `VBXW_*`-Umgebungsvariablen |
| `service/` | Dienstintegration (Windows, systemd, launchd) |
| `vbxhtml/` | Verarbeitung eingebetteter `<vbx>`-Blöcke und Fehlerseiten |
| `internal/files/` | sichere Abbildung von URL-Pfaden auf Dateien |
| `web/`, `namespaces/web/` | Anfrage-/Antworttypen und das Modul `web` |
| `cmd/vbxw` | Hauptprogramm (Standalone und `-mode fastcgi`) |
| `cmd/vbxw-fcgi` | eigenständiges FastCGI-Startprogramm |
| `cmd/internal/vbxwapp` | gemeinsame Startlogik der VBXW-Programme |
| `beispiele/` | Demo, FastCGI-Beispiele und Testskripte |

Alle Servereinstellungen stehen in einer zentralen `config.json`.
Kommandozeilenparameter für einzelne Einstellungen wie Port oder
Dokumentenverzeichnis gibt es nicht. Der Server verwaltet seinen gesamten
Lebenszyklus selbst; seitenbezogene Start- oder Stopp-Prozeduren wie
`OnWebStart` gibt es nicht.

## 3. Seitenmodell

### 3.1 HTML mit VBX-Blöcken

HTML- und HTM-Dateien dürfen beliebig viele `<vbx>`-Blöcke enthalten:

```html
<h1>Anmeldung</h1>
<vbx>
    Dim name = web.Query("name", "Welt")
    web.Write("<p>Hallo " & web.Html(name) & "</p>")
</vbx>
<p>Weiter unten steht normales HTML.</p>
```

Dabei gilt:

- `<vbx>` beginnt einen Codeblock, `</vbx>` beendet ihn.
- Das HTML außerhalb der Blöcke wird unverändert ausgeliefert.
- Jeder Block wird serverseitig ausgeführt; seine Ausgabe ersetzt den Block.
- Der Browser erhält ausschließlich das fertige HTML-Dokument.
- Variablen und Prozeduren gelten innerhalb einer Seite über alle Blöcke
  hinweg und werden bei jeder Anfrage neu angelegt. Seiten halten keinen
  Zustand zwischen Anfragen; dafür sind Sessions vorgesehen.
- `web.Write` schreibt in die HTTP-Antwort. `Print` schreibt auf die
  Serverausgabe (Konsole/Protokoll) und ist nicht für Seiteninhalte gedacht.

Die Erkennung ist textuell und unabhängig von der HTML-Struktur. `<vbx>`
innerhalb von HTML-Kommentaren oder Attributwerten wird deshalb ebenfalls als
Codeblock behandelt. `</vbx>` darf deshalb nicht innerhalb eines VBX-Strings
stehen. Verschachtelte Blöcke, ein einzelnes `</vbx>` und ein nicht
geschlossener Block sind Fehler.

### 3.2 Namespaces und `#use`

In Seiten stehen das Modul `web` sowie die allgemeinen Standardmodule bereit.
`web` ist immer verfügbar und muss nicht eingebunden werden. Optionale Module
werden mit `#use` in einem `<vbx>`-Block aktiviert:

```vbx
#use json,map
```

- Immer verfügbar: `web` und Global-Funktionen wie `Len`, `Trim` oder `UCase`.
- Ohne `#use` verfügbar: `math`, `app`, `array`, `date`, `file`, `folder`.
- Mit `#use` verfügbar: `convert`, `crypt`, `db`, `debug`, `json`, `map`,
  `net`, `password`, `smtp`, `string`, `template`.
- Andere optionale Namespaces werden beim Übersetzen abgelehnt.

Eine Übersicht steht in [`../Namespace Übersicht VBXW.md`](../Namespace%20%C3%9Cbersicht%20VBXW.md).
Regeln für `net`, `json` und `Secure Dim` stehen in
[`VBXW-Namespaces.md`](VBXW-Namespaces.md).

### 3.3 Wiederverwendbare Inhalte und Partials

Mit der Include-Direktive lassen sich HTML-/VBX-Bausteine einbinden:

```html
<!-- vbx:include partials/header.html -->
<main>
<vbx>
    Dim name = web.Query("name", "Welt")
    web.Write("<p>Hallo " & web.Html(name) & "</p>")
</vbx>
</main>
```

- Die Direktive steht allein auf einer Zeile und außerhalb eines
  `<vbx>`-Blocks. Ohne VBXW bleibt sie ein normaler HTML-Kommentar.
- Der Pfad ist relativ zur einbindenden Datei. Erlaubt sind nur `.html`- und
  `.htm`-Dateien innerhalb des Dokumentenverzeichnisses; absolute Pfade,
  Dotfiles und Pfadausbrüche werden abgelehnt.
- Der Inhalt wird beim Übersetzen eingesetzt. Variablen, Subs und Functions
  gelten über die ganze Seite, auch über Partials hinweg.
- Partials dürfen weitere Partials einbinden; Include-Schleifen sind Fehler.
- Änderungen an einer eingebundenen Datei lösen beim nächsten Zugriff eine
  neue Übersetzung aus.

Ein Partial kann auch eine wiederverwendbare Komponente mit Prozedur
bereitstellen:

```html
<!-- partials/karte.html -->
<vbx>
Sub Karte(titel, text)
    web.Write("<div class=""karte""><h2>" & web.Html(titel) & "</h2><p>" & web.Html(text) & "</p></div>")
End Sub
</vbx>
```

```html
<!-- seite.html -->
<!-- vbx:include partials/karte.html -->
<vbx>Karte("Hallo", "<b>Welt</b>")</vbx>
```

### 3.4 Formulare und Eingaben

Formulare bleiben normales HTML. VBX füllt die Elemente mit Daten, liest die
Eingaben aus und prüft sie. Die Elementfunktionen erzeugen nur das jeweilige
HTML-Element; Layout und Gestaltung übernehmen HTML und CSS.

```html
<form method="post">
<vbx>
Dim fehler = web.Validate("email", "required,email", "E-Mail")
If fehler <> "" Then
    web.Write("<p class=""fehler"">" & web.Html(fehler) & "</p>")
End If
web.Write(web.CSRFField())
web.Write(web.Label("email", "E-Mail"))
web.Write(web.TextBox("email"))
web.Write(web.Button("Senden"))
</vbx>
</form>
```

- `web.TextBox`, `web.TextArea`, `web.Hidden`, `web.Input`,
  `web.CheckBox`, `web.RadioButton`, `web.Button`, `web.Label`,
  `web.ListBox` und `web.ComboBox` erzeugen die Elemente. Attribute und Werte
  werden escaped; Ereignisattribute wie `onclick` werden abgelehnt.
- Ohne ausdrücklichen Wert übernehmen die Elemente den aktuellen
  Formularwert. Nach einem POST erscheinen die Eingaben deshalb erneut.
- `web.Form`, `web.FormAll`, `web.FormValues`, `web.FormAllValues` und
  `web.FormBool` lesen Formular- und Query-Werte. Mehrfachauswahlen und
  Checkbox-Gruppen liefern alle Werte.
- `web.Validate` prüft ein Feld, `web.ValidateAll` mehrere Felder anhand einer
  Map. Regeln umfassen Pflichtfeld, Länge, Zahlenbereich, E-Mail, URL, Muster,
  erlaubte Werte und Übereinstimmung mit einem anderen Feld.

Alle Signaturen und Regeln stehen in [`../md/web.md`](../md/web.md).

### 3.5 Ereignisse, AJAX und Fragmente

Ereignisse werden vom Browser als normale Anfragen ausgelöst. VBXW erkennt
ein Ereignis am Feld `event` (Formular oder Query) oder am Header
`X-VBX-Event`. `web.Event()` liefert den Namen, `web.IsEvent(name)` prüft ihn:

```vbx
Select Case web.Event()
Case "submit"
    Verarbeiten()
Case "change"
    NeuLaden()
End Select
```

`web.IsAjax()` erkennt Hintergrundanfragen an `X-Requested-With:
XMLHttpRequest`, `X-VBX-Ajax: 1` oder `ajax=1`.

Für Teilaktualisierungen lassen sich benannte Bereiche markieren:

```html
<h1>Liste</h1>
<!-- vbx:fragment liste -->
<ul>
<vbx>
For Each eintrag In eintraege
    web.Write("<li>" & web.Html(eintrag) & "</li>")
Next
</vbx>
</ul>
<!-- /vbx:fragment -->
```

- Ein Fragment wird mit `?vbx-fragment=liste` oder dem Header
  `X-VBX-Fragment: liste` angefordert. Die Antwort enthält nur den Bereich
  zwischen den Markierungen, vollständig verarbeitet.
- Unbekannte Fragmente liefern `404`.
- Markierungen stehen allein auf einer Zeile und außerhalb eines
  `<vbx>`-Blocks. Verschachtelung, doppelte Namen, ein fehlendes Ende und ein
  einzelnes `<!-- /vbx:fragment -->` sind Fehler.
- Fragmente sind eigenständig: Variablen der übrigen Seite stehen nicht zur
  Verfügung. Daten kommen aus Query, Formular, Cookies oder Sessions.
- Der volle Seitenaufruf bleibt unverändert; die Markierungen erscheinen nicht
  in der Antwort.

```js
async function listeAktualisieren() {
  const antwort = await fetch("/seite.html?vbx-fragment=liste", {
    headers: { "X-VBX-Ajax": "1" },
  });
  document.querySelector("#liste").innerHTML = await antwort.text();
}
```

### 3.6 Übersetzung und Ausführung

Beim ersten Zugriff wird eine Seite in ein VBX-Programm übersetzt: Das
umgebende HTML wird zu `web.Write`-Aufrufen, die Codeblöcke werden unverändert
eingefügt. Dadurch teilen sich alle Blöcke einer Seite dieselben Variablen,
und die Ausgabe steht automatisch an der richtigen Stelle.

- Die Übersetzung wird im Cache der Instanz gehalten. Alle Anfragen teilen sich
  die übersetzten Programme; jeder VBXW-Prozess besitzt einen eigenen Cache.
  Ändert sich die Seite oder ein eingebundenes Partial (geprüft über SHA-256,
  Größe und Änderungszeit), wird beim nächsten Zugriff neu übersetzt. Ein
  Neustart nach dem Bearbeiten einer Seite ist nicht nötig.
- Gleichzeitige Erstzugriffe auf dieselbe Datei lösen nur eine Übersetzung aus.
  Laufende Anfragen arbeiten mit der Fassung weiter, mit der sie begonnen
  haben. Der Cache enthält nur Programme, keine ausgeführten Ergebnisse.
- Jede Anfrage führt das Programm in einer eigenen VM mit eigenen
  Seitenvariablen aus. Bis zu `request.max_concurrent` Anfragen laufen direkt
  parallel; ein langsamer Netzaufruf blockiert andere Anfragen nicht.
- Fehler in einem Block führen zu `500`. Einzelheiten mit der Zeile der
  HTML-Seite stehen im Protokoll, nicht im Antworttext.

Mit `preload.enabled: true` werden passende Seiten beim Start im Hintergrund
übersetzt, ohne VBX-Code auszuführen. `preload.patterns` enthält relative
Glob-Muster innerhalb des Dokumentenverzeichnisses; ohne Angabe gelten
`*.html` und `*.htm` im Wurzelverzeichnis. Die Vorübersetzung blockiert den
Serverstart nicht; Fehler einzelner Dateien werden protokolliert.

### 3.7 Sessions, Anmeldung und CSRF-Schutz

Sessions liegen nur im Arbeitsspeicher des Prozesses. Die Lebensdauer beträgt
standardmäßig 30 Minuten (`session.timeout`) und verlängert sich bei jedem
Zugriff. Es werden höchstens 4096 Sessions gehalten; bei Erreichen der Grenze
wird die am längsten unbenutzte Session verdrängt. Das Session-Cookie heißt
`VBXSID`, ist `HttpOnly` und `SameSite=Lax`; über TLS erhält es das Flag
`Secure`. Mehrere VBXW-Prozesse teilen keine Sessions.

- `web.SessionStart`, `web.SessionID`, `web.SessionGet`, `web.SessionSet`,
  `web.SessionDelete`, `web.SessionClear`, `web.SessionDestroy` und
  `web.SessionRegenerate` steuern Sessions.
- `web.Login`, `web.Logout`, `web.User` und `web.IsLoggedIn` verwalten eine
  Anmeldung in der Session und erneuern beim Anmelden die Session-ID.
  Berechtigungen und Passwortprüfung bleiben Aufgabe der Seite; für
  Passwörter steht das optionale Modul `password` (Argon2id) bereit.
- `request.csrf` aktiviert die zentrale CSRF-Prüfung (Standard `true`). Sie
  gilt für `POST`, `PUT`, `PATCH` und `DELETE`; `GET`, `HEAD` und `OPTIONS`
  sind ausgenommen. Fehlt der Token oder ist er ungültig, lehnt VBXW die
  Anfrage vor der Seitenausführung mit `403` ab. Tokens aus Query-Parametern
  werden nicht akzeptiert.
- Formulare geben den Token mit `web.CSRFField()` aus; AJAX sendet ihn im
  Header `X-CSRF-Token`. `web.CSRFToken()` und `web.CSRFValid()` stehen für
  Sonderfälle bereit.
- Uploads werden über `web.Upload` gelesen und mit `web.UploadSave` gespeichert.
  Dateinamen werden bereinigt, vorhandene Dateien nie überschrieben.
  Multipart-Anfragen sind auf 1000 Teile begrenzt; die Gesamtgröße begrenzt
  `request.max_body`.

### 3.8 Templates

`web.Render(templateText, data)` rendert ein HTML-Template mit
`html/template`; dynamische Werte werden kontextabhängig escaped.
`web.RenderFile(path, data)` lädt das Template aus einer Datei. Für eigene
HTML-Ausgaben steht `web.Html` bereit; `web.Write` gibt Text unverändert aus.

## 4. Konfiguration

### 4.1 Beispiel

```json
{
  "server": {
    "root": "./www",
    "address": "0.0.0.0",
    "port": 0,
    "tls": {
      "enabled": false,
      "cert": "",
      "key": "",
      "pqc": true
    }
  },
  "session": {
    "timeout": "30m"
  },
  "request": {
    "max_body": 1048576,
    "max_concurrent": 64,
    "csrf": true
  },
  "security": {
    "ssrf": {
      "enabled": true,
      "allow": []
    },
    "net": {
      "max_response_size": "10mb",
      "max_download_size": "10mb"
    }
  },
  "shutdown": {
    "timeout": "10s"
  },
  "logging": {
    "level": "info",
    "directory": "logs"
  },
  "preload": {
    "enabled": false
  }
}
```

### 4.2 Bereiche und Standardwerte

| Bereich | Einstellung | Bedeutung | Standard |
|---|---|---|---|
| `server` | `root` | Dokumentenverzeichnis | `./www` |
| `server` | `address` | Bind-Adresse | `0.0.0.0` |
| `server` | `port` | Port; `0` wählt `80` ohne TLS bzw. `443` mit TLS | `0` |
| `server.tls` | `enabled` | TLS aktivieren | `false` |
| `server.tls` | `cert` | Zertifikatsdatei (PEM) | – |
| `server.tls` | `key` | privater Schlüssel (PEM) | – |
| `server.tls` | `pqc` | hybrider PQC-Schlüsselaustausch (`true`), nur klassisch (`false`) oder Go-Standard (fehlt) | – |
| `session` | `timeout` | Lebensdauer einer Session | `30m` |
| `request` | `max_body` | maximale Größe des Anfragetexts in Bytes | `1048576` |
| `request` | `max_concurrent` | gleichzeitig ausgeführte Seitenanfragen | `64` |
| `request` | `csrf` | zentrale CSRF-Prüfung | `true` |
| `security.ssrf` | `enabled` | SSRF-Schutz für ausgehende Zugriffe | `true` |
| `security.ssrf` | `allow` | Ausnahmen als exakte Paare `IP:PORT` bzw. `[IPv6]:PORT` | leer |
| `security.net` | `max_response_size` | maximale Größe ausgehender HTTP-Antworten im Speicher | `10mb` |
| `security.net` | `max_download_size` | maximale Dateigröße für `net.Download` | `10mb` |
| `shutdown` | `timeout` | Frist für geordnetes Beenden | `10s` |
| `logging` | `level` | `debug`, `info`, `warning` oder `error` | `info` |
| `logging` | `file` | optionale Logdatei; im Windows-Dienst Ereignisprotokoll, sonst `stderr` | – |
| `logging` | `directory` | Log-Verzeichnis für `access.log` | Verzeichnis von `logging.file`, sonst `logs/` neben der Konfiguration |
| `logging.rotation` | `type` | `size` oder `daily`; nur mit `logging.file` | – |
| `logging.rotation` | `max_file_size` | maximale Dateigröße; bei `size` Pflicht, bei `daily` unzulässig | – |
| `logging.rotation` | `max_files` | Zahl aufbewahrter Archive | `5` |
| `fastcgi` | `network` | `unix`, `tcp` oder `inherit` | Linux/macOS `unix`, Windows `tcp` |
| `fastcgi` | `address` | Socket-Pfad oder Loopback-`host:port` | Linux/macOS `vbxw-fcgi.sock`, Windows `127.0.0.1:9000` |
| `fastcgi` | `socket_mode` | Rechte selbst angelegter Unix-Sockets (Oktalwert) | `0600` |
| `preload` | `enabled` | Übersetzungscache beim Start vorfüllen | `false` |
| `preload` | `patterns` | relative Glob-Muster im Dokumentenverzeichnis | `*.html`, `*.htm` im Wurzelverzeichnis |

Wichtige Regeln:

- Größenangaben wie `10mb` akzeptieren Bytes oder Einheiten `b`, `kb`, `mb`,
  `gb` (Groß-/Kleinschreibung unkritisch). Ungültige, leere, negative oder
  `0`-Werte verhindern den Start.
- Relative Pfade (`server.root`, `server.tls.cert`, `server.tls.key`,
  `logging.file`, `logging.directory` und bei `fastcgi.network: "unix"` auch
  `fastcgi.address`) beziehen sich auf das Verzeichnis der Konfigurationsdatei.
  Dadurch startet ein Dienst unabhängig vom Arbeitsverzeichnis.
- Die Datei wird beim Start vollständig eingelesen und geprüft. Unbekannte
  Felder, ungültige Werte, fehlende Verzeichnisse und fehlerhafte TLS-Dateien
  verhindern den Start mit einer verständlichen Meldung. Änderungen werden
  erst nach einem Neustart übernommen.
- Für lokalen Betrieb `server.address` auf `127.0.0.1` setzen. Für
  Netzwerkbetrieb TLS über `server.tls` aktivieren.
- Multipart-Anfragen sind zusätzlich auf 1000 Formularfelder und Dateien
  zusammen begrenzt.
- Welche Felder im Container über `VBXW_*`-Umgebungsvariablen steuerbar sind,
  zeigt der Abgleich in [`VBXW-Docker.md`](VBXW-Docker.md#abgleich-mit-configjson).

### 4.3 TLS und PQC

Bei `server.tls.enabled: true` müssen Zertifikat und Schlüssel vorhanden,
lesbar und paarweise gültig sein; ist TLS deaktiviert, dürfen `cert` und `key`
nicht gesetzt sein. VBXW nutzt ausschließlich `crypto/tls` aus der
Go-Standardbibliothek und lässt TLS 1.2 als Mindestversion zu.

`server.tls.pqc` steuert den Schlüsselaustausch:

- fehlt: Go-Standard bleibt unverändert
- `true`: hybride PQC-Verfahren (bevorzugt `X25519MLKEM768`) und klassische
  Verfahren werden angeboten
- `false`: ausschließlich klassische Verfahren werden angeboten

Zertifikate und ihre Signaturen bleiben von `pqc` unberührt.

### 4.4 Protokollierung und Access-Log

- `logging.file` ist optional. Ist die Datei gesetzt, werden alle Meldungen
  der Stufe `logging.level` hineingeschrieben; im Vordergrundbetrieb bleiben
  Ausgaben auf `stderr` (im Container `stdout`/`stderr`) erhalten. Im
  Windows-Dienst erhält das Ereignisprotokoll zusätzlich Warnungen und Fehler.
- `logging.rotation.type: "size"` rotiert vor dem Schreibvorgang, sobald die
  aktive Datei `max_file_size` Bytes überschreiten würde.
- `logging.rotation.type: "daily"` rotiert beim Tageswechsel (lokale Zeit);
  `max_file_size` ist dabei unzulässig.
- Archive erhalten den Rotationszeitpunkt und enden auf `.bak`, z. B.
  `vbxw_20261222_073000.log.bak`; `max_files` begrenzt ihre Zahl (Standard
  `5`). `logging.rotation` gilt ausschließlich für `logging.file` und wird
  ohne `logging.file` abgelehnt.
- Jede Instanz schreibt ein eigenständiges `access.log` in das Log-Verzeichnis.
  Jede abgeschlossene Anfrage erzeugt genau eine Zeile im Key-Value-Format
  mit Zeitstempel (UTC), `method`, `path` (ohne Query-String), `status`,
  `bytes` und `duration`. Fehlerantworten und Panik-Antworten (`500`) werden
  ebenfalls erfasst.
- Nicht erfasst werden Client-IP, Query-Strings, Cookies, Session-IDs,
  Authorization-Header, Formulardaten, User-Agent und Referer. Zugriffszeilen
  gelangen nicht ins Betriebslog und Betriebsmeldungen nicht ins `access.log`.
- `access.log` wird derzeit nicht automatisch rotiert; `logging.rotation`
  betrifft nur `logging.file`. Das Log-Verzeichnis und seine Elternverzeichnisse
  werden beim Start angelegt.
- Im Windows-Dienst schreibt VBXW ins Ereignisprotokoll bzw. in `logging.file`;
  unter Linux/macOS landen Vordergrundmeldungen auf `stderr` (systemd-Journal
  bzw. launchd-Protokoll). Im Container gilt `VBXW_LOG_TARGET`.

## 5. Kommandozeile

| Aufruf | Funktion |
|---|---|
| `vbxw` | Server im Standalone-Betrieb mit `config.json` starten |
| `vbxw -mode fastcgi` | FastCGI-Responder mit dem `fastcgi`-Bereich starten |
| `vbxw -config <datei>` | alternative Konfigurationsdatei verwenden |
| `vbxw -h` | Hilfe anzeigen |
| `vbxw -version` | Version anzeigen |
| `vbxw install` | Betriebssystemdienst installieren (Standard: Standalone; mit `-mode fastcgi` als FastCGI-Responder) |
| `vbxw uninstall` | Betriebssystemdienst entfernen |
| `vbxw start` | Dienst starten |
| `vbxw stop` | Dienst stoppen |
| `vbxw status` | Dienststatus anzeigen |
| `vbxw-fcgi [-config <datei>]` | eigenständiges FastCGI-Startprogramm (unter Windows ohne Dienstintegration) |
| `vbxw-fcgi -version` | Version von `vbxw-fcgi` anzeigen |

Beispiele:

```bash
vbxw -config /etc/vbxw/config.json
vbxw -config /etc/vbxw/config.json -mode fastcgi
vbxw install -config /etc/vbxw/config.json -mode fastcgi
vbxw-fcgi -config /etc/vbxw/config.json
```

- Ohne Befehl wird der Server gestartet; ohne `-mode` im Standalone-Betrieb.
  Fehlt die Standarddatei `config.json`, bricht `vbxw` mit einer Meldung ab.
- Optionen akzeptieren auch `--config`, `--mode`, `--help` und `--version`
  sowie die Schreibweise `-config=<datei>`.
- `-mode` ist nur beim Serverstart und bei `install` zulässig.
- Die Dienstbefehle benötigen in der Regel erhöhte Rechte. `install`
  hinterlegt den vollständigen Pfad der Konfigurationsdatei dauerhaft;
  `uninstall`, `start`, `stop` und `status` arbeiten über den jeweiligen
  Dienstmanager.
- Unter Windows wird bei `install` und jedem Dienststart die Ereignisquelle
  `vbxw` registriert, sodass Ereignis-IDs 1 bis 3 lesbare Beschreibungen
  anzeigen.
- Unter Linux empfiehlt sich für FastCGI-Dienste zusätzlich systemd-Socket-
  Aktivierung (`StandardInput=socket` und `fastcgi.network: "inherit"`).
- Werte in der Konfiguration können nicht über Kommandozeilenparameter
  überschrieben werden.

## 6. Containerbetrieb

Für den Containerbetrieb liegen `Dockerfile` und `compose.yaml` im
Repository. Das Image zielt auf `linux/amd64`, läuft als unprivilegierter
Benutzer und enthält `vbxw` sowie `vbxw-fcgi`. Das Dockerfile setzt
`VBXW_CONTAINER=1`; in diesem Modus liest VBXW ausschließlich die
`VBXW_*`-Umgebungsvariablen. `config.json` und `-config` werden nicht
ausgewertet.

```bash
mkdir -p data tls
docker compose up -d --build
docker compose logs -f vbxw
```

Die Standardinhalte liegen im Repository unter `www/index.html`
(„Willkommen bei VBXW“) und `errors/` mit den Standard-Fehlerseiten. Danach
ist die Anwendung unter `http://127.0.0.1:9080/` und der Healthcheck unter
`http://127.0.0.1:9080/healthz` erreichbar. Die vollständige Anleitung mit
allen Umgebungsvariablen und Standardwerten, TLS/PQC, Volumes, Healthcheck,
Fehlerseiten, FastCGI und Betriebsgrenzen steht in
[`VBXW-Docker.md`](VBXW-Docker.md).

## 7. FastCGI-Betrieb

VBXW kann als FastCGI-Responder hinter Apache oder nginx betrieben werden.
Der Webserver liefert statische Dateien selbst aus und leitet `.html`- und
`.htm`-Anfragen an VBXW weiter. Der FastCGI-Betrieb ist ein zusätzlicher
Modus; Konfiguration, Seitenverarbeitung und Sicherheitsrichtlinien bleiben
gleich.

```bash
vbxw -config /etc/vbxw/config.json -mode fastcgi
vbxw-fcgi -config /etc/vbxw/config.json
```

- Der FastCGI-Endpunkt ist ein Unix-Socket (`unix`), ein Loopback-TCP-Endpunkt
  (`tcp`) oder ein von `stdin` übernommener Listener (`inherit`).
- Öffentliche TCP-Adressen, ungültige Socket-Rechte und nicht-lokale Bindungen
  werden bei der Konfigurationsprüfung abgelehnt.
- HTTPS gilt im FastCGI-Betrieb nur dann als gesichert, wenn der vorgeschaltete
  Webserver den FastCGI-Parameter exakt auf `HTTPS=on`, `HTTPS=ON` oder
  `HTTPS=1` setzt. Client-Header wie `X-Forwarded-Proto` oder `REQUEST_SCHEME`
  werden dafür nicht verwendet.
- Beim Beenden werden keine neuen Verbindungen mehr angenommen, laufende
  Anfragen dürfen bis `shutdown.timeout` abschließen, und selbst angelegte
  Unix-Sockets werden entfernt.
- Sessions sind prozesslokal: Mehrere VBXW-Prozesse teilen keine Sessions.
  Zulässig ist ein Prozess oder ein Betrieb mit klebenden Verbindungen je
  Prozess.

Vollständige Parameterzuordnung, Endpunktschutz, Shutdown-Regeln und fertige
Apache-/nginx-Beispiele stehen in [`VBXW-FastCGI.md`](VBXW-FastCGI.md) und
unter [`../beispiele/vbxw-fastcgi/`](../beispiele/vbxw-fastcgi/README.md).

## 8. Fehlerseiten

VBXW liefert statische HTML-Fehlerseiten für die Statuscodes `400`, `401`,
`403`, `404`, `405`, `413`, `429`, `500`, `502`, `503` und `504`. Für einen
HTTP-Fehler sucht es die passende Datei `<status>.html` in dieser Reihenfolge:

1. websitebezogenes `errors/`-Verzeichnis: bei einem `www/`-Dokumenten-
   verzeichnis das Geschwisterverzeichnis auf derselben Ebene wie `www`,
   ansonsten `<root>/errors`. Im Instanzlayout mit `config.json` ist das
   `errors/` neben der Konfiguration.
2. globales `errors/`-Verzeichnis neben der ausführbaren Datei, z. B.
   `C:\Program Files\vbx\errors` bei `C:\Program Files\vbx\vbxw.exe`.

Verhalten:

- Beim Start legt VBXW das globale `errors/`-Verzeichnis an, falls es fehlt,
  und entpackt jede fehlende Standardseite einzeln aus der ausführbaren Datei
  dort hinein. Bereits vorhandene Dateien werden niemals überschrieben;
  eigene Anpassungen bleiben erhalten. Wird eine Standardseite gelöscht, wird
  sie beim nächsten Start wiederhergestellt.
- Websitebezogene `errors/`-Verzeichnisse werden weder automatisch angelegt
  noch mit Standardseiten befüllt.
- Die erste vorhandene und lesbare Fehlerseite wird ausgeliefert, und zwar als
  statisches HTML mit `Content-Type: text/html; charset=utf-8`,
  `X-Content-Type-Options: nosniff` und dem ursprünglichen HTTP-Status. Die
  Datei wird nicht als VBX-Seite übersetzt oder ausgeführt.
- Ist keine Fehlerseite verfügbar, wird der ursprüngliche HTTP-Status ohne
  HTML-Inhalt zurückgegeben; einen Rückfall auf eingebettete oder intern
  erzeugte HTML-Seiten gibt es zur Laufzeit nicht.
- Ein `errors/`-Verzeichnis ist nicht direkt über HTTP erreichbar; solche
  Pfade werden weder ausgeliefert noch als Seite ausgeführt. Nicht lesbare
  oder außerhalb liegende Dateien (auch Symlinks) werden übersprungen.
- Ein Fehler in einem VBX-Block führt zu `500`; Einzelheiten mit der Zeile der
  HTML-Seite stehen im Protokoll, nicht im Antworttext.

## 9. Sicherheit

- **Bind-Adresse:** Standard ist `0.0.0.0`. Für rein lokalen Betrieb
  `server.address` auf `127.0.0.1` setzen. Für Netzwerkbetrieb TLS aktivieren.
- **Dateien:** Es werden nur Dateien aus `server.root` ausgeliefert; Dotfiles,
  Verzeichnislisten, Pfadausbrüche und Symlinks, die das Verzeichnis verlassen,
  sind ausgeschlossen.
- **VBX-Code:** Seiten laufen mit den Rechten des Serverprozesses und können
  die Standardmodule (etwa `file.*`) nutzen. Seiten sind deshalb
  vertrauenswürdiger Anwendungscode, kein fremder Inhalt. Benutzereingaben
  dürfen keine Datei- oder Systemzugriffe steuern.
- **HTML-Ausgabe:** `web.Write` gibt Text unverändert aus; dynamische Inhalte
  über `web.Html` oder `web.Render` einsetzen. `web.Render` escaped
  kontextabhängig. Formularelemente escapen Attribute und Inhalte und lehnen
  Ereignisattribute wie `onclick` ab.
- **CSRF:** standardmäßig aktiv; `request.csrf: false` schaltet die zentrale
  Prüfung ausdrücklich aus. Formulare senden den Token mit `web.CSRFField()`,
  AJAX im Header `X-CSRF-Token`. Tokens aus Query-Parametern werden nicht
  akzeptiert.
- **Sessions und Anmeldung:** Session-IDs sind zufällige 128-Bit-IDs aus
  `crypto/rand`; `web.Login` erneuert die Session-ID. Berechtigungen und
  Passwortprüfung bleiben Aufgabe der Seite. Passwörter werden mit dem
  optionalen Modul `password` als Argon2id-Hashes gespeichert
  (`password.Hash`, `password.Verify`, `password.NeedsRehash`).
- **SSRF-Schutz:** standardmäßig aktiv (`security.ssrf.enabled`). Private,
  lokale, reservierte, link-locale und Cloud-Metadaten-Ziele sind ohne exakte
  Freigabe blockiert. Freigaben stehen ausschließlich in `security.ssrf.allow`
  als exakte Paare `IP:PORT` bzw. `[IPv6]:PORT` (keine Hostnamen, Wildcards,
  Netzbereiche oder Zonen-IDs). Geprüft werden alle ausgehenden Zugriffe
  einschließlich DNS, TCP, UDP, HTTP, Weiterleitungen und IPv4-gemappter
  IPv6-Adressen. DNS-Antworten werden vollständig geprüft und Verbindungen an
  die geprüfte IP gebunden. Nicht erreichbare Freigaben verhindern den Start
  nicht.
- **Größenlimits ausgehender Antworten:** `security.net.max_response_size`
  begrenzt alle in den Speicher gelesenen HTTP-Antworten, `max_download_size`
  die Zieldatei von `net.Download` (Standard jeweils `10mb`). Geprüft werden
  die tatsächlich empfangenen Bytes, auch ohne `Content-Length`, bei
  Chunked-Transfer und nach Dekomprimierung. Bei Überschreitung werden Empfang
  und Verbindung abgebrochen; `net.Download` entfernt die unvollständige Datei.
- **Fehler und Protokolle:** Fehlerantworten enthalten keine internen Details.
  Zugriffsprotokolle enthalten nur Methode, Pfad ohne Query-String, Status,
  Größe und Dauer. Zugangsdaten und andere Geheimnisse gehören nicht in
  Seiten, Protokolle oder Fehlermeldungen.
- **Vertrauliche Werte (`Secure Dim`):** kennzeichnet Variablen, deren Werte
  nicht an Browser, Protokolle oder Fehlermeldungen gelangen dürfen. VBXW
  prüft dies beim Übersetzen und zur Laufzeit und liefert bei einem Verstoß
  eine neutrale `500`-Antwort. Syntax und Regeln stehen in
  [`VBXW-Namespaces.md`](VBXW-Namespaces.md#4-secure-dim).

### 9.1 Vertrauliche Werte (`Secure Dim`)

`Secure Dim` ist ein Sprachmittel von VBXW und kein Namespace:

```vbx
Secure Dim pw = web.Form("password")
Secure Dim token
token = web.Form("token")
```

- Zulässig sind `Secure Dim name` und `Secure Dim name = ausdruck`, auch mit
  mehreren Namen. Arrays, `Const`, `Public` und eine Kombination mit anderen
  Anweisungen werden abgelehnt.
- Geschützte Werte dürfen nicht an Ausgabefunktionen wie `web.Write`,
  `web.Html`, `web.Render`, `web.Redirect`, `web.SetHeader`, `web.SetCookie`,
  die Formularhilfen, `Print`/`Println` oder `debug.Assert*` übergeben werden.
- Laufzeitprüfung: Die Antwort wird gepuffert. Enthält Body, Header, Cookie
  oder Redirect-Ziel einen geschützten Wert, wird die Antwort verworfen, ein
  Sicherheitsereignis ohne den Wert protokolliert und neutral `500`
  ausgeliefert.
- Geschützte Werte gelten nur für die aktuelle Anfrage; parallele oder
  aufeinanderfolgende Anfragen sehen keine fremden Geheimnisse. Erkannt
  werden unter anderem Rohwert, HTML-escaped, URL-kodiert sowie
  JSON-/JavaScript-escaped; weitere Transformationen sind nicht abgedeckt.
- Details und Beispiele stehen in [`VBXW-Namespaces.md`](VBXW-Namespaces.md).

## 10. Betrieb und Grenzen

- **Plattformen:** Gebaut werden Windows und Linux (amd64); die VBX-Ausführung
  ist auf `amd64` beschränkt. Das Dockerfile baut ausschließlich für
  `linux/amd64`.
- **Dienste:** Windows nutzt den Service Control Manager und das
  Ereignisprotokoll, Linux systemd-Unit bzw. Socket-Aktivierung. Docker läuft
  als Vordergrundprozess ohne Dienstmanager. Eine launchd-Integration ist im
  Dienstpaket vorbereitet, der vollständige Build für macOS wird derzeit aber
  nicht unterstützt.
- **Signale und Shutdown:** `SIGINT` und `SIGTERM` bzw. der Windows-Dienst-Stopp
  lösen das geordnete Beenden aus. Neue Verbindungen werden abgelehnt,
  laufende Anfragen dürfen bis `shutdown.timeout` abschließen; danach werden
  verbliebene Verbindungen geschlossen.
- **Sessions:** nur im Arbeitsspeicher eines Prozesses; keine gemeinsame
  Ablage über mehrere Prozesse oder Container hinweg.
- **FastCGI:** Der Endpunkt hat keine eigene Authentifizierung und keine
  Transportverschlüsselung. Er ist lokal zu halten (Unix-Socket mit passenden
  Rechten oder Loopback-TCP); TLS endet am vorgeschalteten Webserver.
- **Erweiterbarkeit:** Über das Go-Paket `vbxw` stehen Router und Middleware
  für eigene Handler bereit; die Konfiguration und die Beispiele decken den
  normalen Betrieb als Webserver und FastCGI-Responder ab.

## 11. Weiterführende Dokumentation

- [`../README.md`](../README.md) – Einstieg, Bauen und Testen
- [`../md/web.md`](../md/web.md) – alle `web.*`-Funktionen
- [`VBXW-Namespaces.md`](VBXW-Namespaces.md) – freigegebene Namespaces,
  `net`, `json`, `Secure Dim`
- [`VBXW-FastCGI.md`](VBXW-FastCGI.md) – FastCGI-Betrieb und Beispiele
- [`../Namespace Übersicht VBXW.md`](../Namespace%20%C3%9Cbersicht%20VBXW.md)
  – Namespace-Übersicht
- [`../beispiele/vbxw-demo/README.md`](../beispiele/vbxw-demo/README.md) –
  vollständige Demo
- [`../beispiele/vbxw-fastcgi/README.md`](../beispiele/vbxw-fastcgi/README.md)
  – fertige Apache-/nginx-Konfigurationen und Docker-Compose-Beispiel

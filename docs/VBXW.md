# VBXW

VBXW ist der eigenständige Webserver für HTML-Seiten mit eingebettetem
VBX-Code. Klassische `.html`- und `.htm`-Dateien bilden die Grundlage; VBX
ergänzt sie an den Stellen, an denen serverseitige Verarbeitung erforderlich
ist. Darstellung und clientseitige Interaktionen übernehmen HTML, CSS und
JavaScript im Browser.

VBXW ist von VBXD unabhängig. Es setzt weder eine VBXD-Installation noch das
Dienstmodul `api` voraus. Die HTTP-API von VBXD kann später als Client genutzt
werden, ihre Implementierung wird nicht übernommen.

## 1. Zuständigkeiten

| Projekt | Zuständigkeit |
|---|---|
| VBX | Programmiersprache, Runtime und Module |
| VBXD | Dienstverwaltung, Dienstlebenszyklus und dienstbezogene API |
| VBXW | Webserver, HTTP-Verarbeitung und serverseitige Verarbeitung eingebetteter VBX-Codeblöcke |

Der Webserver verwaltet den vollständigen Lebenszyklus (Start, Initialisierung,
HTTP/HTTPS, Betrieb, geordnetes Beenden). Eine Seite entscheidet nicht über
Start oder Beenden des Servers. Anwendungsseitige Lebenszyklusprozeduren wie
`OnWebStart` oder `OnWebStop` gibt es deshalb nicht.

## 2. Aufbau

| Pfad | Aufgabe |
|---|---|
| `vbxw` | Serverkern: HTTP/HTTPS, Start und Beenden, Routing, statische Dateien, Fehler, Middleware |
| `vbxw/fastcgi` | FastCGI-Transport: `net/http/fcgi` (`FCGI_RESPONDER`), Listener für Unix-Socket/TCP/`inherit` und kontrollierter Shutdown |
| `vbxw/configfile` | `config.json`: Standardwerte, Pfadauflösung und vollständige Prüfung |
| `vbxw/service` | Dienstverwaltung: Windows SCM, systemd, launchd und Protokollziel |
| `vbxw/vbxhtml` | Seitenverarbeitung: `<vbx>`-Blöcke erkennen, übersetzen, je Anfrage ausführen |
| `vbxw/internal/files` | sichere Abbildung von URL-Pfaden auf Dateien |
| `vbxw/web` | serverneutrale Anfrage-, Antwort-, Cookie- und Session-Typen |
| `vbxw/namespaces/web` | VBX-Modul `web` (Funktionen für VBX-Code) |
| `cmd/vbxw` | Kommandozeile und Zusammenbau von Server und Seitenverarbeitung (Standalone und `-mode fastcgi`) |
| `cmd/vbxw-fcgi` | eigenständiges FastCGI-Startprogramm auf derselben gemeinsamen Startlogik |
| `cmd/internal/vbxwapp` | gemeinsame Startlogik für Konfiguration, Logging, Site und FastCGI-Transport |
| `md/web.md` | Referenz der `web.*`-Funktionen |

Der Serverkern `vbxw` kennt weder die VM noch `stdlib`. Die VBX-Anbindung
liegt in `vbxw/vbxhtml`. Dadurch bleibt der HTTP-Teil ohne VBX-Abhängigkeit
testbar.

### Namespace-Zuordnung

- Allgemeine VBX-Namespaces wie `math`, `file`, `json` oder `net` liegen in
  `stdlib` und stehen VBXC, VBXR, VBXD und den Standalone-Profilen zur
  Verfügung.
- Die Freigabe und die Nutzungsregeln der optionalen Namespaces `net` und
  `json` in VBXW-Seiten beschreibt `docs/VBXW-Namespaces.md`. Dieses Dokument
  bleibt die Referenz für Serverbetrieb und Sicherheitsarchitektur.
- Der Namespace `web` ist ausschließlich für VBXW bestimmt. Implementierung
  und Registrierung liegen in `vbxw/namespaces/web`; die Registrierung wird
  nur über `vbxw/vbxhtml` eingebunden.
- VBXC und VBXR importieren dieses Paket nicht. Sie registrieren `web.*`
  deshalb nicht und nehmen den Namespace auch nicht in Standalone-Profile auf.
  Ein VBXC-Programm mit `#use web` findet keinen passenden Runtime-Bestand;
  VBXR-Programme können die Funktionen nicht auflösen.
- `cmd/vbxweb` ist der frühere, VBB-basierte Ein-Datei-Prototyp. Er bindet das
  VBXW-Modul bewusst nur für seinen eigenen Betrieb ein.
- Der interne Namespace `__secure.Mark` für `Secure Dim` liegt ebenfalls in
  `vbxw/vbxhtml` und ist keine öffentliche API.

## 3. Seitenmodell

HTML- und HTM-Dateien dürfen beliebig viele VBX-Blöcke enthalten:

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
- Jeder Block läuft serverseitig; seine Ausgabe ersetzt den Block.
- Der Browser erhält ausschließlich das fertige HTML-Dokument.
- Variablen und Prozeduren gelten innerhalb einer Seite über alle Blöcke
  hinweg.
- Variablen werden bei jeder Anfrage neu angelegt; Seiten halten keinen
  Zustand zwischen Anfragen. Dafür sind Sessions vorgesehen.
- `web.Write` schreibt in die HTTP-Antwort. `Print` schreibt dagegen auf die
  Serverausgabe (Konsole/Protokoll) und ist nicht für Seiteninhalte gedacht.

Die Erkennung ist textuell und unabhängig von der HTML-Struktur. `<vbx>`
innerhalb von HTML-Kommentaren oder Attributwerten wird deshalb ebenfalls als
Codeblock behandelt. Aus demselben Grund darf `<vbx>` nicht innerhalb eines
Blocks und `</vbx>` nicht innerhalb einer VBX-Zeichenkette stehen.
Verschachtelte Blöcke, ein einzelnes `</vbx>` und ein nicht geschlossener
Block sind Fehler.

Die Blöcke dürfen `#use`-Angaben enthalten (`#use math,file`). Das Modul `web`
wird ausschließlich von VBXW registriert und steht in Seiten immer bereit; es
ist kein Bestandteil der allgemeinen `stdlib`. Das VBXD-Modul `api` wird
abgelehnt.

### Wiederverwendbare Inhalte und Komponenten

HTML-/VBX-Bausteine lassen sich mit einer Include-Direktive einbinden:

```html
<!-- vbx:include partials/header.html -->
<main>
<vbx>
    Dim name = web.Query("name", "Welt")
    web.Write("<p>Hallo " & web.Html(name) & "</p>")
</vbx>
</main>
```

Dabei gilt:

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

Ein Partial kann damit sowohl wiederverwendbares HTML als auch eine
Komponente mit VBX-Prozedur bereitstellen:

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

### Formulare und Eingaben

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
- Die Vollständigkeit der Darstellung bleibt Aufgabe der Seite; die
  Elementfunktionen schreiben weder `<form>` noch CSS.

Eine vollständige Referenz steht in `md/web.md`.

### Ereignisse, AJAX und Teilaktualisierungen

Ereignisse werden vom Browser als normale Anfragen ausgelöst. VBXW erkennt
ein Ereignis am Feld `event` (Formular oder Query) oder am Header
`X-VBX-Event`. `web.Event()` liefert den Namen, `web.IsEvent(name)` prüft ihn.
Die Zuordnung zu VBX-Prozeduren übernimmt die Seite:

```html
<vbx>
Select Case web.Event()
Case "submit"
    Verarbeiten()
Case "change"
    NeuLaden()
End Select
</vbx>
```

`web.IsAjax()` erkennt Hintergrundanfragen an `X-Requested-With:
XMLHttpRequest`, `X-VBX-Ajax: 1` oder `ajax=1`. Clientseitige Interaktionen
bleiben Aufgabe von JavaScript.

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

### Übersetzung und Ausführung

Beim ersten Zugriff wird eine Seite in ein VBX-Programm übersetzt: Das
umgebende HTML wird zu `web.Write`-Aufrufen, die Codeblöcke werden unverändert
eingefügt. Dadurch teilen sich alle Blöcke einer Seite dieselben Variablen,
und die Ausgabe steht automatisch an der richtigen Stelle.

- Die Übersetzung wird je Seite zwischengespeichert und bei Änderung der Seite
  oder eines eingebundenen Partials (Zeitstempel oder Größe) wiederholt. Ein
  Neustart ist nach dem Bearbeiten einer Seite nicht nötig.
- Jede Anfrage führt das Programm in einer eigenen VM aus. Globale
  Seitenvariablen sind dadurch je Anfrage frisch.
- Jede Anfrage führt das Programm in einer eigenen VM mit eigenem
  Ausführungskontext und eigenen Seitenvariablen aus. Bis zu
  `request.max_concurrent` Anfragen laufen direkt parallel; ein langsamer
  Netzaufruf blockiert andere Anfragen nicht.
- Fehler in einem Block führen zu `500`. Einzelheiten mit der Zeile der
  HTML-Seite stehen im Protokoll, nicht im Antworttext.

Ein kompiliertes Programm (`.vbb`) wird nicht benötigt.

## 4. Konfiguration und Kommandozeile

Alle Servereinstellungen stehen in einer zentralen `config.json`.
Kommandozeilenparameter für einzelne Servereinstellungen wie Port,
Dokumentenverzeichnis oder TLS gibt es nicht.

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
    "level": "info"
  }
}
```

Ein vollständiges, lauffähiges Beispiel liegt unter `beispiele/vbxw-demo/`.
Es enthält eine Startseite, einen Session-Zähler, eine Teilaktualisierung per
Fragment/AJAX, ein Kontaktformular mit Validierung, gemeinsame Partials und ein
statisches Stylesheet. Start aus dem Repository-Stamm:

```bash
go run ./cmd/vbxw -config beispiele/vbxw-demo/config.json
```

Danach ist die Demo unter `http://127.0.0.1:9080/` erreichbar.

### 4.2 Bereiche

| Bereich | Einstellung | Bedeutung |
|---|---|---|
| `server` | `root` | Dokumentenverzeichnis |
| `server` | `address` | Bind-Adresse |
| `server` | `port` | HTTP-/HTTPS-Port |
| `server.tls` | `enabled` | TLS aktivieren |
| `server.tls` | `cert` | Zertifikatsdatei (PEM) |
| `server.tls` | `key` | Private Schlüsseldatei (PEM) |
| `server.tls` | `pqc` | Hybriden PQC-Schlüsselaustausch aktivieren (`true`) oder auf klassische Verfahren beschränken (`false`); fehlt: Go-Standard |
| `session` | `timeout` | Lebensdauer einer Session |
| `request` | `max_body` | Maximale Größe des Request-Bodys in Bytes |
| `request` | `max_concurrent` | Maximale Zahl gleichzeitig ausgeführter Seitenanfragen; Standard `64` |
| `request` | `csrf` | Zentrale CSRF-Prüfung für `POST`, `PUT`, `PATCH` und `DELETE`; Standard `true` |
| `security.ssrf` | `enabled` | SSRF-Schutz für ausgehende Netzwerkzugriffe; Standard `true` |
| `security.ssrf` | `allow` | Ausnahmen für nicht öffentliche Ziele als exakte Paare `IP:PORT` bzw. `[IPv6]:PORT`; Standard leer |
| `security.net` | `max_response_size` | maximale Größe ausgehender HTTP-Antworten im Speicher als Byte-Wert oder mit Einheit `b`, `kb`, `mb`, `gb` (Groß-/Kleinschreibung unkritisch); Standard `10mb` |
| `security.net` | `max_download_size` | maximale Dateigröße für `net.Download` als Byte-Wert oder mit Einheit `b`, `kb`, `mb`, `gb`; Standard `10mb` |
| `shutdown` | `timeout` | Frist für geordnetes Beenden |
| `logging` | `level` | `debug`, `info`, `warning` oder `error` |
| `logging` | `file` | optionale Logdatei; relative Pfade beziehen sich auf die `config.json`; fehlt: bisheriges Ziel (Windows-Dienst Ereignisprotokoll, sonst `stderr`) |
| `logging.rotation` | `type` | automatische Rotation: `size` (Größe) oder `daily` (Tageswechsel); nur zusammen mit `logging.file` |
| `logging.rotation` | `max_file_size` | maximale Größe der aktiven Datei in Bytes; bei `size` Pflicht, bei `daily` unzulässig |
| `logging.rotation` | `max_files` | Zahl aufbewahrter Archive; Standard `5` |
| `fastcgi` | `network` | FastCGI-Endpunkt: `unix`, `tcp` oder `inherit`; optional, nur im FastCGI-Betrieb verwendet |
| `fastcgi` | `address` | Unix-Socket-Pfad (relativ zur `config.json` möglich) oder Loopback-`host:port`; bei `inherit` leer |
| `fastcgi` | `socket_mode` | Dateirechte selbst angelegter Unix-Sockets, z. B. `0600` oder `0660`; Standard `0600` |

### 4.3 Standardwerte und Pfade

- Bind-Adresse: `0.0.0.0`
- Port: `0` bedeutet Standardport; ohne TLS `80`, mit TLS `443`. Ein
  ausdrücklich konfigurierter Port hat Vorrang.
- Dokumentenverzeichnis: `./www`
- Session-Lebensdauer: `30m`
- Maximale Request-Größe: `1048576` Bytes
- Maximale gleichzeitige Seitenausführungen: `64`
- Multipart-Anfrage: höchstens 1000 Formularfelder und Dateien zusammen
- CSRF-Prüfung: aktiviert (mit `request.csrf: false` ausdrücklich abschaltbar)
- SSRF-Schutz: aktiviert mit leerer Allowlist (mit `security.ssrf.enabled: false`
  ausdrücklich abschaltbar). Öffentliche Ziele bleiben erreichbar; private,
  lokale, reservierte und Cloud-Metadaten-Ziele sind ohne exakte Freigabe
  blockiert. Gilt im Standalone- und FastCGI-Betrieb.
- Begrenzung ausgehender HTTP-Antworten: `security.net.max_response_size` und
  `security.net.max_download_size` stehen jeweils auf `10mb`
  (`10485760` Bytes). Ungültige, leere, negative oder `0`-Werte verhindern den
  Start.
- Shutdown-Frist: `10s`
- Log-Level: `info`
- Logdatei: nicht gesetzt; ohne `logging.file` bleibt das bisherige Ziel
  erhalten (Windows-Dienst: Ereignisprotokoll, sonst `stderr` bzw. im
  Container `stdout`/`stderr`). Fehlt `logging.rotation`, wird die Datei
  unbegrenzt fortgeschrieben; Elternverzeichnisse werden beim Start angelegt.
- `server.tls.pqc` fehlt: Das TLS-Verhalten bleibt unverändert; es gelten die
  Standardwerte der verwendeten Go-Version. Ab Go 1.24 enthält der Standard
  bereits den hybriden Schlüsselaustausch `X25519MLKEM768`.
- Relative Pfade (`server.root`, `server.tls.cert`, `server.tls.key`,
  `logging.file` und bei `fastcgi.network: "unix"` auch `fastcgi.address`)
  beziehen sich auf das Verzeichnis der Konfigurationsdatei. Damit startet ein
  Dienst unabhängig vom Arbeitsverzeichnis.
- FastCGI-Endpunkt: Ohne eigenen Bereich gilt auf Linux/macOS `unix` mit
  `vbxw-fcgi.sock` (relativ zur `config.json`), auf Windows `tcp` mit
  `127.0.0.1:9000`. `fastcgi.socket_mode` ist standardmäßig `0600`. Ein
  vorhandener Standalone-Betrieb ignoriert den optionalen `fastcgi`-Bereich.
- Für lokale Entwicklung kann `server.address` auf `127.0.0.1` gesetzt werden.
- Die Datei wird beim Start vollständig eingelesen und geprüft. Unbekannte
  Felder, ungültige Werte, fehlende Verzeichnisse und fehlerhafte TLS-Dateien
  verhindern den Start mit einer verständlichen Meldung. Änderungen werden
  erst nach einem Neustart übernommen; ein automatisches Nachladen gibt es
  nicht.

Protokollierung mit Logdatei:

```json
"logging": {
  "level": "info",
  "file": "logs/vbxw.log",
  "rotation": {
    "type": "size",
    "max_file_size": 10485760,
    "max_files": 5
  }
}
```

- `logging.file` ist optional. Ist die Datei gesetzt, werden alle Meldungen der
  Stufe `logging.level` in die Datei geschrieben. Im Vordergrundbetrieb bleiben
  die Ausgaben auf `stderr` (bzw. im Container `stdout`/`stderr`) zusätzlich
  erhalten. Im Windows-Dienst erhält das Ereignisprotokoll zusätzlich nur noch
  Warnungen und Fehler, damit Zugriffszeilen es nicht anfüllen.
- `logging.rotation.type: "size"` rotiert vor dem Schreibvorgang, sobald die
  aktive Datei `max_file_size` Bytes überschreiten würde. `max_file_size` ist
  bei `size` Pflicht.
- `logging.rotation.type: "daily"` rotiert beim Tageswechsel (lokale Zeit),
  auch ohne neuen Schreibvorgang; `max_file_size` ist dabei unzulässig. Eine
  leere Datei wird nicht archiviert.
- `max_files` begrenzt die Zahl der Archive (Standard `5`). Die aktive Datei
  behält ihren Namen. Archive erhalten den Rotationszeitpunkt und enden auf
  `.bak`, z. B. `vbxw_20261222_073000.log.bak`; bei mehreren Rotationen in
  derselben Sekunde ergänzt ein dreistelliger Zähler den Namen.
- `logging.rotation` ohne `logging.file`, unbekannte Rotationsarten, negative
  Werte oder ein Verzeichnis als `logging.file` werden beim Laden abgelehnt.

### 4.4 TLS-Prüfung und PQC

Bei `server.tls.enabled: true` müssen Zertifikat und Schlüssel vorhanden,
lesbar und paarweise gültig sein. Geprüft wird mit `tls.LoadX509KeyPair`;
ein Fehler verhindert den Serverstart. Ist TLS deaktiviert, dürfen `cert` und
`key` nicht gesetzt sein.

Der Schlüsselaustausch wird über `server.tls.pqc` gesteuert:

| Wert | Verhalten |
|---|---|
| fehlt | Go-Standard bleibt unverändert |
| `true` | hybride PQC-Verfahren und klassische Verfahren werden angeboten |
| `false` | ausschließlich klassische Verfahren werden angeboten |

- Bei `true` bietet VBXW die von Go unterstützten hybriden Verfahren an. Das
  bevorzugte Verfahren ist `X25519MLKEM768`; zusätzlich bleiben die übrigen
  Go-Standardverfahren und die klassischen Kurven verfügbar.
- Bei `false` werden `X25519MLKEM768` und die weiteren hybriden Verfahren
  ausdrücklich nicht angeboten. Klassische Verbindungen mit `X25519`,
  P-256, P-384 und P-521 funktionieren unverändert.
- Klassische Verfahren nutzen ECDHE über X25519 oder die NIST-Kurven P-256,
  P-384 und P-521. Hybride Verfahren kombinieren einen klassischen
  ECDHE-Anteil mit ML-KEM; bei `X25519MLKEM768` müssten beide Teile gebrochen
  werden, um den Sitzungsschlüssel zu ermitteln.
- Fehlt der Parameter, setzt VBXW keine eigenen Vorgaben. Damit bleibt das
  bisherige Verhalten einschließlich der Go-Standardwerte erhalten.
- Der hybride Schlüsselaustausch wird mit TLS 1.3 ausgehandelt. Klassische
  Clients und TLS 1.2 bleiben kompatibel, weil VBXW weiterhin TLS 1.2 als
  Mindestversion zulässt.
- `pqc` wirkt nur bei aktiviertem HTTPS. Bei `server.tls.enabled: false` wird
  der Wert ignoriert.
- PQC betrifft ausschließlich den Schlüsselaustausch. Zertifikate und ihre
  Signaturen bleiben unverändert; eine Umstellung auf quantenresistente
  Zertifikatssignaturen ist nicht Bestandteil dieser Ausbaustufe.
- Go 1.27 unterstützt mit ML-DSA (FIPS 204) bereits quantenresistente
  Zertifikatssignaturen. VBXW lässt die bestehende
  X.509-/PEM-Zertifikatsverwaltung dennoch unverändert; eine spätere Umstellung
  setzt passende Zertifikate und Client-Unterstützung voraus.
- Es werden keine zusätzlichen Kryptografie-Bibliotheken benötigt. VBXW nutzt
  ausschließlich `crypto/tls` aus der Go-Standardbibliothek.
- Das tatsächlich ausgehandelte Verfahren steht bei HTTPS-Anfragen im
  Protokoll als `tls_version` und `tls_curve`.

Die PQC-Unterstützung wird durch echte TLS-Handshakes in
`vbxw/server_test.go` geprüft:

- `pqc: true`: Ein Client, der ausschließlich `X25519MLKEM768` anbietet,
  handelt dieses Verfahren mit TLS 1.3 aus. Ein klassischer P-256-Client
  verbindet sich weiterhin mit TLS 1.2.
- `pqc: false`: Clients, die ausschließlich ein hybrides Verfahren anbieten,
  scheitern am Handshake. Klassische Clients verbinden sich erfolgreich, und
  es wird kein hybrides Verfahren ausgehandelt.
- Fehlender Parameter: Das Go-Standardverhalten bleibt erhalten; sowohl ein
  PQ-only-Client als auch ein klassischer Client verbinden sich erfolgreich.

Einschränkung: Die automatisierten Tests verwenden den TLS-Client der
Go-Standardbibliothek. Reale Browser werden nicht automatisiert gestartet; ihre
Kompatibilität folgt aus dem unveränderten TLS-1.2-Mindeststandard und den
klassischen Rückfallverfahren.

### 4.5 Kommandozeile

| Aufruf | Funktion |
|---|---|
| `vbxw` | Server im Standalone-Betrieb mit `config.json` starten |
| `vbxw -mode fastcgi` | FastCGI-Responder mit dem `fastcgi`-Bereich der Konfiguration starten |
| `vbxw -h` | Hilfe anzeigen |
| `vbxw -version` | Version anzeigen |
| `vbxw -config <datei>` | Alternative Konfigurationsdatei verwenden |
| `vbxw install` | Betriebssystemdienst installieren (Standard: Standalone; mit `-mode fastcgi` als FastCGI-Responder) |
| `vbxw uninstall` | Betriebssystemdienst entfernen |
| `vbxw start` | Dienst starten |
| `vbxw stop` | Dienst stoppen |
| `vbxw status` | Dienststatus anzeigen |
| `vbxw-fcgi [-config <datei>]` | eigenständiges FastCGI-Startprogramm (unter Windows ohne Dienstintegration) |
| `vbxw-fcgi -version` | Version von `vbxw-fcgi` anzeigen |

Beispiel:

```bash
vbxw -config /etc/vbxw/config.json
vbxw -config /etc/vbxw/config.json -mode fastcgi
vbxw install -config /etc/vbxw/config.json -mode fastcgi
vbxw-fcgi -config /etc/vbxw/config.json
```

Ohne Befehl wird der Server gestartet; ohne `-mode` bleibt es beim bisherigen
Standalone-Betrieb. Fehlt die Standarddatei `config.json`, bricht `vbxw` mit
einer Meldung ab. Die Dienstbefehle hinterlegen bei der Installation den
vollständigen Pfad der Konfigurationsdatei dauerhaft. `vbxw install` richtet
ohne `-mode` den Standalone-Start ein und mit `-mode fastcgi` den
FastCGI-Responder (`<vbxw> -config <datei> -mode fastcgi`); `-mode` ist nur
beim Serverstart und bei `install` zulässig. Beispiele für FastCGI-Dienste und
systemd-Socket-Aktivierung stehen in [VBXW-FastCGI.md](VBXW-FastCGI.md).

### 4.6 Containerbetrieb

Das Dockerfile setzt `VBXW_CONTAINER=1`. In diesem Modus liest VBXW
ausschließlich die folgenden Umgebungsvariablen; `config.json` und `-config`
werden nicht ausgewertet. Ohne die Kennzeichnung bleiben die Variablen
wirkungslos.

| Variable | Standard | Bedeutung |
|---|---|---|
| `VBXW_BIND` | `0.0.0.0` | Bind-Adresse |
| `VBXW_HTTP_PORT` | `80` | interner HTTP-Port |
| `VBXW_HTTPS_PORT` | `443` | interner HTTPS-Port |
| `VBXW_WEBROOT` | `/var/www/vbxw` | Dokumentenverzeichnis |
| `VBXW_TLS_ENABLED` | `false` | TLS aktivieren |
| `VBXW_TLS_CERT` | – | Zertifikatsdatei (PEM) |
| `VBXW_TLS_KEY` | – | privater Schlüssel (PEM) |
| `VBXW_TLS_PQC` | – | hybrider PQC-Schlüsselaustausch (`true`/`false`); fehlt: Go-Standard |
| `VBXW_LOG_LEVEL` | `info` | `debug`, `info`, `warning` oder `error` |
| `VBXW_LOG_TARGET` | `stdout` | `stdout` oder `stderr` |
| `VBXW_REQUEST_MAX_CONCURRENT` | `64` | maximale Zahl gleichzeitig ausgeführter Seitenanfragen |
| `VBXW_FASTCGI_NETWORK` | `unix` | `unix`, `tcp` oder `inherit` |
| `VBXW_FASTCGI_ADDRESS` | `/var/lib/vbxw/fastcgi.sock` | Socket-Pfad oder Loopback-Adresse; bei `tcp` Standard `127.0.0.1:9000`, bei `inherit` leer |
| `VBXW_FASTCGI_SOCKET_MODE` | `0600` | Rechte eines selbst angelegten Unix-Sockets (z. B. `0660`) |

- Bei aktiviertem TLS sind Zertifikat und Schlüssel Pflicht und werden wie im
  nativen Betrieb geprüft. Ohne TLS werden beide Variablen ignoriert, damit
  eine Compose-Datei für Reverse-Proxy-Betrieb unverändert bleibt.
- `VBXW_TLS_PQC` entspricht `server.tls.pqc`. Ohne die Variable bleibt das
  Go-Standardverhalten erhalten; ohne aktiviertes TLS wird der Wert ignoriert.
- Die internen Standardports sind `80`/`443` wie im nativen Betrieb. Ein
  ausdrücklich gesetzter Wert hat Vorrang; `0` bedeutet Standardport. Der
  Container läuft unprivilegiert; Compose erlaubt das Binden der Ports über
  `net.ipv4.ip_unprivileged_port_start=0`.
- Bei TLS lauscht VBXW auf dem HTTP- und dem HTTPS-Port. Der HTTP-Listener
  bleibt für Healthcheck und Reverse-Proxy-Betrieb erreichbar.
- Session-Laufzeit, Request-Größe und CSRF verwenden im Container die
  Standardwerte; dafür gibt es keine `config.json`. Die maximale Zahl
  gleichzeitiger Seitenausführungen lässt sich über
  `VBXW_REQUEST_MAX_CONCURRENT` setzen.
- `GET /healthz` antwortet im Containerbetrieb mit `200` und `ok`.
- Das Image enthält `vbxw` und `vbxw-fcgi`. Der Standard-Entrypoint bleibt der
  Standalone-Server `vbxw`. Für FastCGI wird der Start ausdrücklich umgestellt,
  z. B. mit `command: ["/usr/local/bin/vbxw", "-mode", "fastcgi"]` oder
  `entrypoint: ["/usr/local/bin/vbxw-fcgi"]`; `-config` bleibt im
  Containerbetrieb wirkungslos.
- Ein FastCGI-Port wird **nicht** über `ports:` veröffentlicht und nicht an
  eine externe Adresse gebunden. Der Standard-Socket liegt im beschreibbaren
  Volume `/var/lib/vbxw`. Für einen getrennten nginx-Container wird ein
  gemeinsames Socket-Volume (z. B. auf `/run/vbxw`) eingebunden,
  `VBXW_FASTCGI_ADDRESS=/run/vbxw/fastcgi.sock` gesetzt und der Zugriff über
  passende `uid`/`gid` sowie `VBXW_FASTCGI_SOCKET_MODE=0660` geregelt.

### 4.7 FastCGI-Betrieb

FastCGI ist ein zusätzlicher Betriebsmodus für den Betrieb hinter Apache oder
nginx. Der Standalone-Betrieb bleibt unverändert. Beide Wege verwenden
denselben Core: `vbxw/vbxhtml` übersetzt die Anfrage und ruft ausschließlich
`Site.Handle` mit `web.Request`/`web.Response` auf. FastCGI-spezifische Logik
liegt nur im Transportübergang. Die vollständigen Sicherheits- und
Betriebsentscheidungen stehen in
[VBXW-FastCGI.md](VBXW-FastCGI.md).

#### Architektur und Start

- `vbxw -mode fastcgi -config <datei>` oder `vbxw-fcgi -config <datei>` startet
  einen FastCGI-Responder auf Basis von Go `net/http/fcgi` (`FCGI_RESPONDER`).
- Der Transport übersetzt FastCGI-Parameter und Body in einen
  `http.Request`; `Site.ServeHTTP` delegiert dynamische Seiten unverändert an
  `Site.Handle`.
- `vbxw.Recover` und `vbxw.LogRequests` umschließen auch den FastCGI-Handler.
  Paniken werden mit Aufrufstapel protokolliert und als `500` beantwortet; das
  Zugriffsprotokoll maskiert vertrauliche Query-Parameter wie im
  Standalone-Betrieb.
- Die VBX-Ausführung läuft parallel bis zur Grenze
  `request.max_concurrent`. Parallele FastCGI-Verbindungen und Multiplexing
  werden nicht zusätzlich serialisiert; ein langsamer Netzaufruf blockiert
  andere Anfragen nicht.
- `vbxw-fcgi` übernimmt bei einer nativen Konfiguration ohne
  `fastcgi`-Bereich weiterhin einen von `stdin` übergebenen Listener
  (`inherit`), um bestehende Startskripte nicht zu brechen. Ein vorhandener
  `fastcgi`-Bereich hat Vorrang; im Containerbetrieb gilt die
  Umgebungskonfiguration.

Beispiel für einen FastCGI-Endpunkt in `config.json`:

```json
{
  "server": {
    "root": "/var/www/vbxw",
    "tls": { "enabled": false }
  },
  "fastcgi": {
    "network": "unix",
    "address": "/run/vbxw/fastcgi.sock",
    "socket_mode": "0600"
  },
  "shutdown": {
    "timeout": "10s"
  }
}
```

Die übrigen Einstellungen (`request.max_body`, `request.csrf`,
`session.timeout`, `logging.level`) gelten unverändert wie im
Standalone-Betrieb. Der `server`-Listener wird im FastCGI-Modus nicht geöffnet.

#### HTTPS-Vertrauensregel

`web.Request.Secure` und damit `web.Context.Secure`, das `Secure`-Flag von
Session-Cookies (`VBXSID`) sowie die TLS-Kennzeichnung im Protokoll sind im
FastCGI-Betrieb nur dann `true`, wenn der vorgeschaltete Webserver den
FastCGI-Parameter exakt auf `HTTPS=on`, `HTTPS=ON` oder `HTTPS=1` setzt.

- Clientseitig manipulierbare Header wie `X-Forwarded-Proto`, `X-Forwarded-SSL`,
  `Forwarded`, `HTTPS` (als HTTP-Header `HTTP_HTTPS`) oder `REQUEST_SCHEME`
  werden nicht als HTTPS-Nachweis verwendet.
- Apache (ab 2.4.26) setzt im TLS-VirtualHost
  `ProxyFCGISetEnvIf true HTTPS "on"` und im Klartext-VirtualHost
  `ProxyFCGISetEnvIf true !HTTPS`.
- nginx setzt ausschließlich `fastcgi_param HTTPS $https if_not_empty;`; bei
  HTTP wird der Parameter damit weggelassen.
- Ein falsch konfigurierter Webserver, der `HTTPS=on` auch über HTTP sendet,
  verursacht `Secure`-Cookies über HTTP. Die Beispiele in
  [VBXW-FastCGI.md](VBXW-FastCGI.md) schließen das aus.

#### Parameterzuordnung und Fehler

Die Übersetzung erfolgt über Go `net/http/fcgi` und
`net/http/cgi.RequestFromMap`; die vollständige Zuordnungstabelle steht in
[VBXW-FastCGI.md](VBXW-FastCGI.md). Die wichtigsten Regeln:

- `REQUEST_METHOD` und ein gültiger `SERVER_PROTOCOL` sind Pflicht; fehlende
  oder ungültige Angaben führen zu `500`, der Prozess bleibt für weitere
  Anfragen nutzbar.
- `REQUEST_URI` hat Vorrang vor `SCRIPT_NAME`/`PATH_INFO`/`QUERY_STRING`;
  letztere dienen nur als Fallback, wenn `REQUEST_URI` fehlt oder leer ist.
- `HTTP_HOST` wird zu `Host`; `REMOTE_ADDR`/`REMOTE_PORT` werden zu
  `RemoteIP`/`RemoteAddr`; `HTTP_*` wird zu Headern (Unterstriche zu
  Bindestrichen); `CONTENT_TYPE` und `CONTENT_LENGTH` werden übernommen.
- `SCRIPT_FILENAME`, `SERVER_NAME` und `SERVER_PORT` werden nicht in
  `web.Request` übernommen. VBXW löst Dateien selbst anhand von `server.root`
  und `Path` auf.
- Der Body wird über `FCGI_STDIN` gelesen und bereits beim Lesen durch
  `request.max_body` begrenzt; eine Überschreitung ergibt `413`.
- FastCGI-Parameter werden in einer Map gespeichert; bei doppelt gesendeten
  Schlüsseln gewinnt der zuletzt gelesene Wert. Webserver sollten jeden
  Schlüssel genau einmal senden.

#### Endpunktschutz

FastCGI Version 1 bietet keine native Authentifizierung und keine
Transportverschlüsselung. Der Endpunkt ist deshalb ausschließlich lokal zu
halten:

- **Unix Domain Socket ist der bevorzugte Betriebsweg.** Der Socket liegt
  außerhalb des Dokumentenverzeichnisses und wird mit `socket_mode` angelegt;
  Standard `0600` erlaubt nur dem VBXW-Benutzer Zugriff. Für Webserver unter
  anderem Benutzer ist eine gemeinsame Gruppe mit `0660` oder eine passende ACL
  vorgesehen.
- **TCP ist nur an Loopback zulässig** (`127.0.0.0/8` oder `::1`). Hostnamen
  wie `localhost` werden nicht akzeptiert. `0.0.0.0`, `::` und LAN-Adressen
  werden bei der Konfigurationsprüfung abgelehnt.
- **`inherit`** übernimmt einen bereits geöffneten Listener von `stdin`, etwa
  durch systemd-Socket-Aktivierung oder Apache `fcgistarter`. In diesem Fall
  legt der übergebende Dienst die Rechte fest.
- Eine belegte Adresse führt zu einem Startfehler. Ein vorhandener Socket wird
  nur entfernt, wenn er tatsächlich ein Socket ist und keine Verbindung
  annimmt; andere Dateien werden nicht gelöscht. Ein selbst angelegter
  Unix-Socket wird beim Beenden entfernt.

Linux: Empfohlen ist ein eigener Benutzer `vbxw`, ein Socket unter
`/run/vbxw/` und entweder eine gemeinsame Gruppe mit `socket_mode: "0660"`
oder systemd-Socket-Aktivierung. Ein vollständiges Beispiel für
`.socket`/`.service` steht in [VBXW-FastCGI.md](VBXW-FastCGI.md).

Windows: Standard ist `tcp` mit `127.0.0.1:9000` oder `[::1]:9000`. Der Port
wird nicht in der Windows-Firewall freigegeben und nicht nach außen
veröffentlicht. Unix-Sockets unter Windows sind nur mit ausdrücklich geprüfter
Webserver- und ACL-Unterstützung zu verwenden. `vbxw install -mode fastcgi`
registriert den FastCGI-Dienst direkt (Dienstkommandozeile
`vbxw -config <datei> -mode fastcgi`); alternativ kann die Dienstkommandozeile
mit `sc.exe create` gesetzt werden (siehe [VBXW-FastCGI.md](VBXW-FastCGI.md)).
`vbxw-fcgi` ist unter Windows nicht dienstfähig, sondern für den
Vordergrund-/Vorschaltbetrieb gedacht.

Docker: Das Image enthält `vbxw` und `vbxw-fcgi`; der Standard-Entrypoint
bleibt der Standalone-Server. Für FastCGI wird der Start ausdrücklich
umgestellt (`command: ["/usr/local/bin/vbxw", "-mode", "fastcgi"]` oder
`entrypoint: ["/usr/local/bin/vbxw-fcgi"]`). Ein FastCGI-Port wird niemals
über `ports:` veröffentlicht. Bevorzugt ist ein gemeinsames Socket-Volume mit
einem getrennten nginx-Container; alternativ kann nginx im selben
Container-/Pod-Netzwerk über `127.0.0.1:9000` zugreifen. Getrennte
Compose-Container erreichen sich nicht über Loopback.

#### Apache- und nginx-Beispiele

Die vollständigen, sicheren VirtualHost- bzw. Server-Beispiele stehen in
[VBXW-FastCGI.md](VBXW-FastCGI.md#5-sichere-konfigurationsbeispiele). Die
Kernstücke:

Apache (2.4.26 oder neuer, Module `mod_ssl`, `mod_proxy`, `mod_proxy_fcgi`):

```apache
# Nur im TLS-VirtualHost:
ProxyFCGISetEnvIf true HTTPS "on"
# Nur im Klartext-VirtualHost:
ProxyFCGISetEnvIf true !HTTPS

<FilesMatch "(?i)\.html?$">
    SetHandler "proxy:unix:/run/vbxw/fastcgi.sock|fcgi://localhost/"
</FilesMatch>
```

nginx:

```nginx
location ~* \.(html|htm)$ {
    include fastcgi_params;
    fastcgi_param SCRIPT_FILENAME $document_root$fastcgi_script_name;
    fastcgi_param HTTPS $https if_not_empty;
    fastcgi_pass unix:/run/vbxw/fastcgi.sock;
}
```

In beiden Fällen liefert der Webserver statische Dateien direkt aus und leitet
nur dynamische `.html`/`.htm`-Anfragen an VBXW weiter. Der Socket-Pfad muss zur
`config.json` und den Benutzer-/Gruppenrechten passen. Die TCP-Variante lautet
`proxy:fcgi://127.0.0.1:9000/` (Apache) bzw. `fastcgi_pass 127.0.0.1:9000;`
(nginx) und ist nur an Loopback zulässig.

Fertige Konfigurationsdateien für Apache und nginx, Beispielseiten, eine
Unix-Socket-Variante und ein Docker-Compose-Beispiel (nginx mit gemeinsamem
Socket-Volume) stehen in `beispiele/vbxw-fastcgi/` mit eigener
[README](../beispiele/vbxw-fastcgi/README.md). Die Konfigurationen wurden am
2026-12-22 unter Windows mit nginx 1.28.3 und Apache 2.4.72 über Loopback-TCP
praktisch geprüft (HTML mit VBX, Index, statische Datei, `404`, `HEAD`).

#### Shutdown

Beim Beenden (`SIGINT`, `SIGTERM`, Windows-Dienst-Stopp oder Abbruch des
Kontexts) gilt:

1. Der Listener wird geschlossen; es werden keine neuen Verbindungen mehr
   angenommen. Neue Anfragen auf bereits bestehenden Verbindungen werden mit
   `503 Service Unavailable` abgelehnt.
2. Laufende Handler dürfen bis `shutdown.timeout` abschließen.
3. Läuft die Frist ab, während noch Handler aktiv sind, werden alle
   Verbindungen geschlossen und `Serve` liefert `context.DeadlineExceeded`
   (Exit-Code 1).
4. Sobald keine Handler mehr laufen, werden verbliebene Leerlauf- und
   Keep-Alive-Verbindungen nach einem kurzen Auslaufintervall von 100 ms
   geschlossen und `Serve` liefert `nil` (Exit-Code 0). Die letzte Antwort
   einschließlich `END_REQUEST` wird dabei noch vollständig übertragen.

#### Sessions und verbleibende Einschränkungen

- Sessions sind prozesslokal (In-Memory) wie im Standalone-Betrieb. Mehrere
  VBXW-Prozesse hinter demselben Webserver teilen keine Sessions. Zulässig ist
  daher ein Prozess oder ein Betrieb mit klebenden Verbindungen je Prozess.
- FastCGI schützt den Endpunkt nicht selbst; der Schutz beruht vollständig auf
  Unix-Socket-Rechten, Loopback-Bindung und Container-Isolation. Ein öffentlich
  erreichbarer FastCGI-Endpunkt ist nicht vorgesehen.
- Der FastCGI-Transport ist nicht TLS-verschlüsselt; TLS endet am Webserver.
- Große Uploads sollten zusätzlich am Webserver begrenzt werden; VBXW begrenzt
  den Body über `request.max_body` und antwortet bei Überschreitung mit `413`.
- Die automatisierten Tests prüfen den FastCGI-Transport mit Go-Mitteln. Die
  Einbindung in reales nginx 1.28.3 und Apache 2.4.72 wurde am 2026-12-22 unter
  Windows über Loopback-TCP praktisch geprüft (`beispiele/vbxw-fastcgi/`); ein
  automatisierter Integrationstest, Linux mit Unix-Socket/TLS und ein
  Docker-Praxistest stehen noch aus.

## 5. Serverkern


### 5.1 Dateien und Routing

- Angefragte Dateien werden aus dem Dokumentenverzeichnis ausgeliefert.
- Ein Verzeichnis wird über eine vorhandene `index.html` bedient.
- `.html` und `.htm` werden verarbeitet, alle übrigen Dateien statisch
  ausgeliefert (`GET` und `HEAD`).
- Dotfiles, Verzeichnislisten und Pfadausbrüche sind ausgeschlossen.
  Symbolische Verknüpfungen dürfen das Dokumentenverzeichnis nicht verlassen.
- Unbekannte Pfade: `404`; statische Dateien mit anderer Methode: `405` mit
  `Allow`.

Für eigene Handler steht zusätzlich der Router des Serverkerns bereit:

```go
server.Router().Get("/benutzer/:id", handler)
server.Router().Post("/benutzer", handler)
server.Router().Any("/*pfad", fallback)
```

- `:name` erfasst genau ein Pfadsegment.
- `*name` erfasst den Rest des Pfades und muss am Ende stehen.
- Ein Pfad ohne Platzhalter passt exakt.
- Bekannter Pfad, falsche Methode: `405` mit `Allow`.
- `OPTIONS` auf einen bekannten Pfad: `204` mit `Allow`.
- `HEAD` fällt auf eine `GET`-Route zurück.
- Pfadparameter werden pro Anfrage im Context abgelegt (`vbxw.Param`).

### 5.2 Start und Beenden

`Server.Start` öffnet die Bind-Adresse und bedient Anfragen in einer
Goroutine. `Server.Serve(ctx)` startet den Server und beendet ihn geordnet,
sobald `ctx` endet. `Server.Shutdown(ctx)` beendet ihn direkt. Die Frist für
das Beenden steuert `Config.ShutdownTimeout`, in der Anwendung gesetzt aus
`shutdown.timeout` der `config.json`.

Signale werden in `cmd/vbxw` behandelt: `SIGINT` und `SIGTERM` lösen das
geordnete Beenden aus. Im Windows-Dienstbetrieb übersetzt der
Diensthandler die Befehle `Stop` und `Shutdown` des Service Control Managers
in dieselbe Beendigung.

### 5.3 Fehler und Paniken

- `vbxw.Error` schreibt eine schlichte Antwort ohne interne Einzelheiten.
- Paniken werden von der äußersten Middleware abgefangen, mit Aufrufstapel
  protokolliert und als `500` beantwortet.
- Ein Fehler in einem VBX-Block führt zu `500`; Einzelheiten stehen im
  Protokoll, nicht im Antworttext.

## 6. Betrieb

### 6.1 Windows, Linux, macOS

Der Serverkern `vbxw` baut ohne VBX-Abhängigkeit für Windows, Linux und macOS
(amd64 und arm64; per Cross-Build geprüft). `cmd/vbxw` baut für Windows und
Linux (amd64), ist aber nur auf amd64 lauffähig: Der JIT ist auf amd64
beschränkt. Unter macOS scheitert der vollständige Build weiterhin an
fehlenden `darwin`-Implementierungen in `stdlib`; die Dienstintegration über
launchd ist im Paket `vbxw/service` vorbereitet.

Die Dienstverwaltung ist von der Webserver-Implementierung getrennt und liegt
in `vbxw/service`:

| Betriebssystem | Umsetzung |
|---|---|
| Windows | Dienst über den Service Control Manager; Ereignisprotokoll und/oder Logdatei |
| Linux | systemd-Unit mit `ExecStart=<vbxw> -config <pfad>` |
| macOS | launchd-Daemon `com.vbx.vbxw` |
| Docker | Vordergrundprozess ohne Dienstmanager |

`vbxw install` hinterlegt den vollständigen Konfigurationspfad und richtet ohne
`-mode` den Standalone-Start ein; mit `-mode fastcgi` startet der Dienst den
FastCGI-Responder (`<vbxw> -config <pfad> -mode fastcgi`). `uninstall`, `start`,
`stop` und `status` arbeiten über den jeweiligen Dienstmanager. Windows meldet
Start, Stop und Shutdown an den SCM und protokolliert im Dienstbetrieb ins
Windows-Ereignisprotokoll (oder mit `logging.file` in die Logdatei; Warnungen
und Fehler gehen zusätzlich ins Ereignisprotokoll). Die Ereignisquelle `vbxw`
wird bei `install` und bei jedem Dienststart idempotent mit
`EventCreate.exe` als Nachrichtendatei registriert, sodass Ereignis-IDs 1 bis 3
den übergebenen Meldungstext als Beschreibung anzeigen. Linux schreibt auf die
Standardfehlerausgabe (systemd-Journal), macOS in die per launchd konfigurierte
Protokolldatei; mit `logging.file` wird zusätzlich in die Datei geschrieben.
Docker nutzt Standardausgabe und Standardfehler. `logging.file` legt
Elternverzeichnisse an; im Windows-Dienst muss der Dienstbenutzer dort
schreiben dürfen (Standarddienstkonto ist LocalSystem).

Unter Linux empfiehlt sich für FastCGI-Dienste zusätzlich systemd-Socket-
Aktivierung (`StandardInput=socket` in der Service-Unit und
`fastcgi.network: "inherit"` in der Konfiguration); die vollständigen
Beispiele stehen in [VBXW-FastCGI.md](VBXW-FastCGI.md).

### 6.2 Docker

Für den Containerbetrieb liegen `Dockerfile` und `compose.yaml` im
Repository. Das Image zielt auf `linux/amd64` und läuft als unprivilegierter
Benutzer. Das Dockerfile setzt `VBXW_CONTAINER=1`; VBXW liest dann die
`VBXW_*`-Umgebungsvariablen und keine `config.json`.

- Interne Standardports: HTTP `80`, HTTPS `443`; die Host-Ports in Compose
  sind standardmäßig `9080` und `9443`. Der unprivilegierte Container bindet
  die internen Ports über `net.ipv4.ip_unprivileged_port_start=0`.
- Bei aktiviertem TLS lauscht VBXW auf beiden Ports: HTTP bleibt für
  Healthcheck und Reverse-Proxy-Betrieb erreichbar, HTTPS liefert TLS.
- `GET /healthz` antwortet mit `200` und `ok`; der Compose-Healthcheck nutzt
  ihn.
- Persistente Daten kommen aus Volumes: `./www` (read-only), `./data`
  (persistent) und `./tls` (read-only, TLS-Dateien).
- `stop_grace_period` ist größer als `shutdown.timeout`. Docker sendet
  SIGTERM an VBXW als PID 1; der HTTP-Server wird geordnet beendet.
- Der JIT belegt ausführbaren Speicher (`mmap` + `mprotect`). Das
  Standard-seccomp-Profil von Docker erlaubt das; das Image läuft ohne
  zusätzliche Capabilities und ohne privilegierten Modus.
- Das Image enthält `vbxw` und `vbxw-fcgi`. Für FastCGI wird der Start
  ausdrücklich umgestellt (z. B. `command: ["/usr/local/bin/vbxw", "-mode", "fastcgi"]`
  oder `entrypoint: ["/usr/local/bin/vbxw-fcgi"]`). Ein FastCGI-Endpunkt wird
  nicht über `ports:` veröffentlicht; bevorzugt wird ein gemeinsames
  Socket-Volume mit einem getrennten nginx-Container (siehe Abschnitt 4.7 und
  [VBXW-FastCGI.md](VBXW-FastCGI.md)).

```bash
docker compose up -d --build
docker compose logs -f vbxw
```

Nur `linux/amd64` ist vorgesehen; das Dockerfile baut ausschließlich für
diese Plattform.

## 7. Sicherheit

- Die Bind-Adresse ist standardmäßig `0.0.0.0`. Für einen rein lokalen Betrieb
  `server.address` auf `127.0.0.1` setzen.
- Für Netzwerkbetrieb TLS über `server.tls` aktivieren und die Standardports
  beachten.
- Im FastCGI-Betrieb gilt `Secure=true` ausschließlich bei FastCGI-Parameter
  `HTTPS=on|ON|1` durch den kontrollierten Webserver; Client-Header wie
  `X-Forwarded-Proto` oder `HTTPS` werden nicht ausgewertet. Der FastCGI-Endpunkt
  bindet nur an Unix-Socket oder Loopback; externe TCP-Adressen werden
  abgelehnt. Einzelheiten und sichere Apache-/nginx-Beispiele stehen in
  [VBXW-FastCGI.md](VBXW-FastCGI.md).
- Mit `server.tls.pqc: true` bietet VBXW den hybriden Schlüsselaustausch
  `X25519MLKEM768` an und bleibt gleichzeitig mit klassischen Clients
  kompatibel. `false` beschränkt den Schlüsselaustausch auf klassische
  Verfahren. Zertifikate und ihre Signaturen bleiben davon unberührt.
- `web.Write` gibt Text unverändert aus. Dynamische Inhalte über `web.Html`
  oder `web.Render` einsetzen.
- `web.Render` nutzt `html/template` mit kontextabhängigem Escaping.
- Formularelemente escapen Attributwerte und Inhalte; ungültige
  Attributnamen und Ereignisattribute wie `onclick` werden abgelehnt.
- Sessions sind zufällige 128-Bit-IDs aus `crypto/rand`; das Cookie erhält bei
  TLS das `Secure`-Flag.
- Dateien werden nur aus dem Dokumentenverzeichnis ausgeliefert.
- Fehlerantworten enthalten keine internen Details.
- Der VBX-Code einer Seite läuft mit denselben Rechten wie der Serverprozess
  und kann die Standardmodule (etwa `file.*`) verwenden. Seiten sind deshalb
  vertrauenswürdiger Anwendungscode, kein fremder Inhalt.
- CSRF-Schutz: standardmäßig aktiv; `request.csrf: false` schaltet die zentrale
  Prüfung ausdrücklich aus. Sie gilt für `POST`, `PUT`, `PATCH` und `DELETE`;
  `GET`, `HEAD` und `OPTIONS` sind ausgenommen. Formulare geben den
  sessiongebundenen Token mit
  `web.CSRFField()` aus, AJAX nutzt den Header `X-CSRF-Token`. Fehlende oder
  ungültige Tokens werden vor der Seitenausführung mit `403` abgelehnt;
  Tokens aus Query-Parametern werden nicht akzeptiert.
- Upload-Absicherung und Session-Cookies sind vorhanden; Authentifizierung und
  eine weitergehende Begrenzung des Dateizugriffs sind nicht Bestandteil der
  aktuellen Ausbaustufe.
- **SSRF-Schutz:** standardmäßig aktiv (`security.ssrf.enabled`, Standard
  `true`). Ausnahmen sind ausschließlich exakte IP-Adress-Port-Paare in
  `security.ssrf.allow` (`IP:PORT`, `[IPv6]:PORT`; Port 1–65535). Hostnamen,
  Wildcards, Netzbereiche, Zonen-IDs und ungültige Einträge werden bei der
  Konfigurationsprüfung abgelehnt.
  - Geprüft werden alle von `net` ausgehenden Zugriffe, insbesondere
    `net.Get`, `net.Post`, `net.Status`/HEAD, `net.PostFile`,
    `net.Download`, `net.PostForm`, `net.Available`, `net.Connect`,
    `net.Ping`, `net.PublicIP`, `net.WakeOnLan` sowie die DNS-Funktionen.
  - IPv4-, IPv6- und IPv4-gemappte IPv6-Adressen werden geprüft. DNS-Namen
    werden aufgelöst und alle zurückgegebenen IP-Adressen validiert; die
    Verbindung verwendet ausschließlich die geprüfte numerische IP-Adresse.
    Das verhindert DNS-Rebinding. HTTP-Weiterleitungen werden vollständig neu
    aufgelöst, geprüft und gegen die Allowlist abgeglichen.
  - Beim Start wird jeder Allowlist-Eintrag syntaktisch validiert und mit
    kurzem TCP-Timeout auf Erreichbarkeit geprüft; das Ergebnis wird als
    `AVAILABLE`/`UNAVAILABLE` protokolliert. Nicht erreichbare Ziele
    verhindern den Start nicht und sind keine dauerhafte Freigabe.
  - Unbehandelte Netzwerkfehler liefern passende HTTP-Statuscodes:
    `403` bei SSRF-Blockierung, `502` bei Verbindungs-/Netzwerkfehler und
    `504` bei Zeitüberschreitung. Prozess und andere Requests bleiben
    unbeeinträchtigt. Protokolle enthalten keine Zugangsdaten, Auth-Header
    oder vertraulichen URL-Daten.
  - Die Richtlinie gehört zu VBXW und wird je Ausführungskontext (Instanz)
    bereitgestellt; VBX-Core-`net`, VBXC, VBXR und VBXD bleiben ohne
    VBXW-Kontext unverändert.
- **Begrenzung ausgehender HTTP-Antworten:** VBXW begrenzt die tatsächlich
  empfangenen Antwortdaten unabhängig von `Content-Length`, auch bei Chunked
  Transfer Encoding und nach Dekomprimierung (etwa gzip). Die Einstellungen
  liegen in `security.net.max_response_size` (Standard `10mb`) und
  `security.net.max_download_size` (Standard `10mb`). Werte sind positive
  Byte-Werte oder Angaben mit `b`, `kb`, `mb`, `gb` (Groß-/Kleinschreibung
  unkritisch; ungültige oder negative Werte werden bei der
  Konfigurationsprüfung abgelehnt).
  - `max_response_size` gilt für alle in den Speicher gelesenen Antworten,
    insbesondere `net.Get`, `net.Post`, `net.PostFile` (Antwort, nicht der
    Upload), `net.PostForm` und `net.PublicIP`; bei `net.Download` für
    Fehlerantworten, die nicht in die Datei geschrieben werden.
  - `net.Download` schreibt die erfolgreiche Antwort direkt in die Zieldatei
    und begrenzt sie separat durch `security.net.max_download_size`, nicht
    durch `max_response_size`. Bei Überschreitung wird der Empfang abgebrochen,
    die Verbindung geschlossen und die unvollständige Zieldatei entfernt.
  - `net.PostFile` begrenzt nicht die hochgeladene Datei, sondern weiterhin
    die Antwort des Zielservers über `max_response_size`.
  - Bei Überschreitung wird der Empfang abgebrochen, die Verbindung
    geschlossen und ein eindeutiger Fehlerwert (mit Hinweis auf
    `security.net.max_response_size` bzw. `security.net.max_download_size`)
    zurückgegeben. Der Prozess bleibt aktiv, parallele Anfragen werden nicht
    beeinträchtigt.
  - Die Begrenzung ist VBXW-spezifisch und wird über den jeweiligen
    Ausführungskontext bereitgestellt. Die gemeinsame `net`-Implementierung
    in VBX-Core bleibt ohne VBXW-Kontext unbegrenzt; VBXC, VBXR, VBXD und
    `cmd/vbxweb` bleiben unverändert.
- Passwörter werden mit dem optionalen Modul `password` als Argon2id-Hashes
  gespeichert (individuelles Salt, Standard 64 MiB/3/4, PHC-Format).
  `password.Verify` prüft zeitkonstant, `password.NeedsRehash` erkennt
  veraltete Parameter. Passwörter und Hashes gehören nicht in Logs, HTML,
  URLs oder Fehlermeldungen. Eine Login-Funktion ist nicht implementiert.

### 7.1 Vertrauliche Werte (`Secure Dim`)

`Secure Dim` kennzeichnet Variablen, deren Werte nicht an Browser,
Protokolle oder Fehlermeldungen gelangen dürfen. Die Kennzeichnung ist eine
VBXW-Funktion; die gemeinsame VBX-Sprache, der Parser, der Compiler und die VM
bleiben unverändert. In VBXC, VBXD und anderen Einbettungen gibt es `Secure`
nicht.

```vbx
Secure Dim pw = web.Form("password")
Secure Dim token
Secure Dim pepper = "internes-geheimnis"
token = web.Form("token")

If Len(pw) = 0 Then
    web.Write("Passwort fehlt")
Else
    Dim hash = password.Hash(pw)
    web.Write(web.Html(hash))
End If
```

Regeln:

- `Secure Dim name` und `Secure Dim name = ausdruck` sind zulässig, auch mit
  mehreren Namen. Arrays, `Const`, `Public` und eine Kombination mit anderen
  Anweisungen werden abgelehnt.
- Jeder Wert, der aus einem geschützten Ausdruck entsteht, bleibt geschützt:
  Zuweisungen, Verkettungen, Funktionsparameter, Rückgabewerte, Array- und
  Map-Elemente sowie Schleifenvariablen über geschützte Werte.
- Nur `Len`, `IsEmpty`, `password.Hash`, `password.Verify` und
  `password.NeedsRehash` gelten als unkritische Verarbeitung. Hashes dürfen
  ausgegeben werden, Klartextpasswörter nicht. CSRF-Tokens und Session-IDs
  sind keine automatischen Geheimnisse und dürfen wie bisher ausgegeben
  werden, solange sie nicht selbst als `Secure` deklariert sind.
- Geschützte Werte dürfen nicht an `web.Write`, `web.Html`, `web.Render`,
  `web.RenderFile`, die Formularhilfen (`web.TextBox`, `web.TextArea`,
  `web.Input`, `web.Hidden`, `web.CheckBox`, `web.RadioButton`,
  `web.ListBox`, `web.ComboBox`, `web.Button`, `web.Label`), `web.Redirect`,
  `web.SetHeader`, `web.SetCookie`, `Print`/`Println`, `debug.Assert` oder
  `debug.AssertEquals` übergeben werden. Solche direkten Ausgaben lehnt
  bereits die Übersetzung mit einer Zeilenangabe ab.
- Die statische Prüfung ist eine Absicherung, keine Garantie. Dynamische
  Pfade wie `web.TextBox("password")` ohne Wert oder indirekte
  Datenbank-/Dateizugriffe kann sie nicht sehen. Deshalb prüft VBXW zur
  Laufzeit zusätzlich die tatsächliche Ausgabe.
- Laufzeitprüfung: Die Antwort wird vollständig gepuffert. Enthält Body,
  Header, Cookie oder Redirect-Ziel einen geschützten Wert, wird die gesamte
  Antwort verworfen, ein Sicherheitsereignis ohne den Wert protokolliert und
  neutral `500` ausgeliefert. `Print`-Ausgaben werden vor der Weitergabe an
  Konsole bzw. Debug-Log geprüft und bei einem Treffer blockiert;
  Fehlerprotokolle werden redigiert. Das Zugriffsprotokoll maskiert
  vertrauliche Query-Parameter (`password`, `token`, `secret`, `apikey` usw.).
- Geschützte Werte gelten nur für die aktuelle Anfrage. Jede Anfrage besitzt
  einen eigenen Speicher; parallele oder aufeinanderfolgende Anfragen sehen
  keine fremden Geheimnisse.
- Erkannt werden mindestens der Rohwert, HTML-escaped, URL-kodiert sowie
  JSON-/JavaScript-escaped. Beliebige weitere Transformationen (etwa
  Verschlüsselung oder eigene Kodierungen) sind nicht abgedeckt.
- Kurze Werte (unter acht Zeichen) werden nur als eigenständiger Wert erkannt,
  nicht als Teilstring, um Fehlalarme zu vermeiden.
- Passwortfelder sollen mit `type="password"` und `POST` arbeiten und nicht
  über Query-Strings übertragen werden. Die vorhandenen Formularhelfer
  übernehmen wie bisher einen gesendeten Wert in den HTML-Quelltext, wenn kein
  expliziter Wert angegeben ist. Die `Secure`-Kennzeichnung ändert das
  Verhalten normaler, ungeschützter Formulare nicht; ein geschützter Wert, der
  auf diesem Weg erneut ausgegeben würde, wird von der Laufzeitprüfung
  blockiert.

## 8. Tests

- `vbxw`: Routing, Methoden, `HEAD`/`OPTIONS`, `405` mit `Allow`,
  Pfadparameter, kodierte Schrägstriche, statische Dateien, Dotfiles,
  Pfadausbruch, Symlink-Ausbruch, Start/Shutdown, TLS, Panikschutz,
  Konfigurationsprüfung.
- `vbxw/fastcgi`: Listener für Unix-Socket, TCP nur an Loopback, `inherit`,
  Verweigerung unsicherer Socket-Rechte und fremder Dateien, Entfernen
  verwaister Sockets, Fehler bei belegten Adressen; FastCGI-Transport mit
  HTTPS-Vertrauensregel (inkl. wirkungsloser Client-Header), vollständiger
  Parameterzuordnung, `REQUEST_URI`-Vorrang und Fallback, Body-Limit `413`,
  ungültigen Requests mit weiter nutzbarem Server, Multipart, Status/Header/
  Cookies, `HEAD`, Folgeanfragen, parallelen Verbindungen, Multiplexing und
  kontrolliertem Shutdown (offene Keep-Alive-Verbindungen, `503` auf neuen
  Anfragen, vollständige aktive Antworten, Fristablauf mit
  `DeadlineExceeded`).
- `vbxw/ssrf`: Allowlist-Parser (IPv4/IPv6, Portbereich, Ablehnung von
  Hostnamen/Wildcards/Netzbereichen/Zonen-IDs), geschützte IPv4-/IPv6- und
  IPv4-gemappte Bereiche, DNS-Auflösung mit Prüfung aller IPs und Pinning,
  HTTP-Transport ohne Proxy, Redirect-Neuprüfung, Startprüfung samt
  Protokollierung, Fehler- und Statuscode-Mapping, Protokoll ohne sensible
  Request-Daten.
- `vbxw/configfile`: Standardwerte, Standardports 80/443, ausdrücklicher
  Port, relative Pfade zur Konfigurationsdatei, unbekannte Felder, weitere
  Daten nach dem JSON, ungültige Adresse/Port/Dauer/Log-Stufe/Body-Limit,
  fehlendes Dokumentenverzeichnis sowie unvollständige und fehlerhafte
  TLS-Angaben; FastCGI-Standards, Socket-Rechte, Loopback-Prüfung, relative
  Socket-Pfade und Konfigurationsprüfung; Logdatei und Rotationsregeln
  (`size`/`daily`, `max_file_size`, `max_files`, Pflichtangaben und
  Verzeichnisablehnung); zusätzlich Containerbetrieb:
  Erkennung über `VBXW_CONTAINER=1`, Standardwerte, Umgebungsvariablen,
  TLS-Pflichtangaben, Log-Ziel, FastCGI-Umgebungsvariablen und die internen
  Listener.
- `cmd/vbxw`: Optionen und Befehle in beliebiger Reihenfolge, `-config` in
  beiden Schreibweisen, `-mode standalone|fastcgi`, Hilfe, Version und
  Fehlerfälle; zusätzlich Container-Konfigurationsquelle, Protokollziel,
  Health-Endpunkt sowie gemeinsamer Start und geordnetes Beenden mehrerer
  Listener.
- `cmd/internal/vbxwapp`: FastCGI-Listener, Middleware-Kette mit `Recover` und
  maskierendem Zugriffsprotokoll sowie Ende-zu-Ende-Start über einen
  Unix-Socket inklusive Shutdown und Socket-Aufräumen. `cmd/vbxw-fcgi` wird
  mitgebaut und nutzt dieselbe Startlogik; für das eigenständige
  Kommandozeilenprogramm existiert derzeit keine eigene Testdatei.
- `vbxw/logging`: Logdatei mit Größen- und Tagesrotation, Archivnamen und
  -zähler, Aufbewahrungsgrenze `max_files`, Überspringen leerer Dateien,
  Verzeichnisanlage, Validierung der Rotationsangaben und Schließen ohne
  laufende Hintergrundarbeit.
- `vbxw/service`: Windows-Dienst und -Handler, systemd-Unit, launchd-Daemon
  und Ereignisprotokoll sind plattformspezifisch übersetzt und geprüft. Die
  idempotente Registrierung der Ereignisquelle mit `EventCreate.exe` als
  Nachrichtendatei verhindert nicht auflösbare Ereignisbeschreibungen (bei
  fehlender Registrierung zeigte Windows für ID 1 „Unzulässige Funktion.“).
- `vbxw/vbxhtml`: Ausführung eingebetteter Blöcke, gemeinsame Variablen,
  frische Seitenvariablen je Anfrage, Zeilenenden, Anfrage-/Formulardaten,
  Status, Header, Cookies, Redirect, Kompilier- und Laufzeitfehler,
  Zeilenzuordnung, `#use`, abgelehntes `api`-Modul, statische Dateien,
  `index.html`, `404`/`405`, `HEAD` mit `Content-Length`, leere Seite,
  Neuladen nach Dateiänderung, Body-Limit, Includes/Partials,
  Formularelemente mit Validierung, CSRF-Schutz mit Session-Bindung,
  Query-Ablehnung, deaktiviertem Modus sowie Fragmente und Ereignisdaten;
  parallele Ausführung (langsamer `net.Get` blockiert andere Anfragen nicht,
  Seitenzustand-Isolation, `max_concurrent`-Limit);
  `Secure Dim`-Syntax, Datenflussanalyse, Ausgabesenken, Laufzeitprüfung von
  Body/Headern/Cookies/Redirects, kodierte Formen, kurze Werte,
  Anfrage-Isolation und Regressionen ohne Kennzeichnung; SSRF-Schutz
  (Standardblockade lokaler Ziele, exakte Allowlist, Redirect-Prüfung,
  Verbindungsfehler `502`, Statusmeldungen und Fehler-Statuszuordnung);
  Begrenzung ausgehender HTTP-Antworten (exakte Grenze, Überschreitung ohne
  Retry, Chunked ohne `Content-Length`, gzip nach Dekomprimierung, separate
  Downloadgrenze mit Entfernung unvollständiger Dateien, Uploadgrenze bei
  `PostFile`, parallele Anfragen unbeeinträchtigt, Schließen der Verbindung).
- `vbxw/netlimit`: Parser und Validierung der Größenangaben (`b`/`kb`/`mb`/`gb`,
  Groß-/Kleinschreibung unkritisch, Byte-Werte, Ablehnung negativer,
  ungültiger und zu großer Werte) sowie Standardwerte `10mb`.
- `vbxw/web`: Kontext je Anfrage, Formularelemente, Escaping, Auswahllisten,
  Mehrfachwerte, Validierungsregeln, CSRF-Token und -Methoden sowie Ereignis-
  und AJAX-Erkennung.
- `vbxw/namespaces/web`: Registrierung und Verhalten der `web.*`-Builtins mit
  und ohne Webserver-Kontext, Formularbindung, Validierung und Ereignisse.
- `stdlib`: Die allgemeine Standardbibliothek enthält keine `web.*`-Builtins;
  ein eigener Test sichert diese Trennung ab. Zusätzlich: Argon2id
  hashen/verifizieren, individuelles Salt, Parameter auslesen, `NeedsRehash`,
  ungültige Eingaben und keine Passwortausgabe in Logs; ohne VBXW-Kontext
  bleibt `net.Get` unbegrenzt (auch mit reiner `NetPolicy` ohne Größenlimit).

## 9. Stand der Entwicklungsphasen

| Phase | Inhalt | Stand |
|---|---|---|
| 1 | HTTP/HTTPS, Start/Shutdown, Request/Response, Routing, GET/POST, statische Dateien, Fehlerbehandlung | umgesetzt |
| 2 | VBX-Runtime, `<vbx>`-Erkennung, Trennung von HTML und Code, Ausführung, Request-Daten, Kontext je Anfrage, Fehlerbehandlung | umgesetzt |
| 3 | HTML und Templates, Layouts und Komponenten | umgesetzt (`vbx:include`, Partials, `web.Render`/`web.RenderFile`) |
| 4 | Formulare und Eingaben, Komponenten, Validierung | umgesetzt (`web.Form*`, Formularelemente, `web.Validate`/`web.ValidateAll`) |
| 5 | Sessions und Ereignisse, AJAX, Teilaktualisierung | umgesetzt (Sessions, `web.Event`/`IsEvent`, benannte Fragmente) |
| 6 | Sicherheit: Authentifizierung, CSRF/XSS, TLS, Uploads | teilweise umgesetzt (CSRF-Token, Upload-Absicherung, Session-Cookie mit Secure/SameSite, `Secure Dim` mit statischer und Laufzeitprüfung, SSRF-Schutz mit Allowlist und DNS-/Redirect-Prüfung; Authentifizierung und weitergehende Dateizugriffsbegrenzung offen) |
| 7 | JSON-Endpunkte, Datenbank, Middleware, Uploads, mehrere Anwendungen, Caching | offen |
| 8 | Betrieb auf Windows, Linux, macOS und Docker, Deployment | teilweise (Windows-/Linux-Dienst, Docker-Image und Compose umgesetzt; Laufzeittest auf Docker und macOS-Build fehlen, JIT nur amd64) |
| FastCGI | Zusätzlicher Betriebsmodus hinter Apache/nginx mit gemeinsamem Core | umgesetzt (Konzept 5a, Listener/Config/CLI, Shutdown, Tests, Doku, Beispiele; reale Apache-/nginx-Praxis unter Windows geprüft, Linux-Unix-Socket/TLS und Docker-Praxis offen) |

## 10. Offene Punkte

- `darwin`-Implementierungen in `stdlib` und JIT-Unterstützung über amd64 hinaus für den Betrieb unter macOS; dadurch ist die launchd-Integration derzeit nicht im vollständigen `cmd/vbxw` nutzbar.
- JSON-Endpunkte und eigene APIs (Phase 7): keine Middleware/JSON-Backend implementiert.
- Datenbankanbindung (Phase 7): nicht implementiert.
- Middleware (Phase 7): nicht implementiert.
- Mehrere Anwendungen und Websites (Phase 7): nicht implementiert.
- Caching (Phase 7): nur leichter Cache im `Site.cache map`, keine erweiterte Middleware.
- Erweiterte Komponenten und Datenbindung (Phase 7): nicht implementiert.
- Deployment-Dokumentation für Produktionsbetrieb (Phase 8): Container- und Dienstbefehle vorhanden, aber keine vollständige Deployment-Anleitung (Benutzer, Rechte, Firewall, Zertifikatserneuerung).
- Docker-Image und `compose.yaml` sind vorhanden, wurden aber noch nicht auf einer Docker-Installation gebaut und betrieben. Offen sind der praktische Nachweis von JIT unter dem Standard-Sicherheitsprofil, Healthcheck, TLS über Compose, Persistenz und SIGTERM-Shutdown.
- FastCGI: Die automatisierten Tests verwenden Go-FastCGI-Transporttests und einen Unix-Socket-Ende-zu-Ende-Test. Zusätzlich wurde die Einbindung in reales nginx 1.28.3 und Apache 2.4.72 am 2026-12-22 unter Windows über Loopback-TCP praktisch geprüft (Beispiele in `beispiele/vbxw-fastcgi/`); Linux mit Unix-Socket/TLS, ein automatisierter Integrationstest und ein Docker-Betrieb mit getrenntem Socket-Volume stehen aus. `vbxw install` richtet ohne `-mode` den Standalone-Betrieb ein; FastCGI-Dienste werden mit `vbxw install -mode fastcgi` oder einer eigenen Dienstdefinition (`vbxw -config <datei> -mode fastcgi`) registriert. Sessions sind prozesslokal; ein Mehrprozessbetrieb mit gemeinsamem Session-Store ist nicht umgesetzt. Ein öffentlicher FastCGI-Endpunkt bleibt ausgeschlossen.
- TLS: Zertifikatsdateien werden beim Start geprüft und geladen; automatische Erneuerung, HSTS und erweitert
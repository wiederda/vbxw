# VBXW

VBXW ist ein eigenständiger Webserver für HTML-Seiten mit eingebettetem
VBX-Code. Er liefert normale `.html`- und `.htm`-Seiten sowie statische
Dateien aus und führt die `<vbx>`-Codeblöcke einer Seite bei jeder Anfrage
serverseitig aus. Darüber hinaus stehen Funktionen für Formulare, Sessions,
CSRF-Schutz, Uploads und ausgehende HTTP-Aufrufe bereit.

VBXW ist ein eigenständiges Projekt und nutzt den gemeinsamen Kern
`vbx-core` (VBX-Sprache, Compiler, VM und allgemeine Module). Andere Projekte,
die `vbx-core` verwenden, sind davon getrennt; eine gemeinsame Nutzung mit
ihnen ist möglich, aber nicht erforderlich.

## Schnellstart

Die mitgelieferte Demo zeigt Seiten, Sessions, Fragmente, Formulare,
Validierung, CSRF-Schutz und Partials:

```bash
go run ./cmd/vbxw -config beispiele/vbxw-demo/config.json
```

Danach im Browser öffnen: `http://127.0.0.1:9080/`

Ein minimales eigenes Projekt benötigt nur einen Konfigurationsdatei
`config.json` und ein Dokumentenverzeichnis:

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

## Dokumentation

- [`docs/VBXW.md`](docs/VBXW.md) – Hauptleitfaden: Seitenmodell, Formulare,
  Ereignisse, Sessions, Konfiguration, Kommandozeile, Betrieb, Fehlerseiten
  und Sicherheit
- [`md/web.md`](md/web.md) – Referenz aller `web.*`-Funktionen
- [`docs/VBXW-Namespaces.md`](docs/VBXW-Namespaces.md) – freigegebene
  Namespaces, `net`, `json` und `Secure Dim`
- [`Namespace Übersicht VBXW.md`](Namespace%20%C3%9Cbersicht%20VBXW.md) – Übersicht
  der in VBXW verfügbaren Namespaces
- [`docs/VBXW-Docker.md`](docs/VBXW-Docker.md) - Containerbetrieb:
  `VBXW_*`-Umgebungsvariablen, Volumes, TLS, Healthcheck und FastCGI
- [`docs/VBXW-FastCGI.md`](docs/VBXW-FastCGI.md) - Betrieb hinter Apache und
  nginx über FastCGI, Unix-Sockets, HTTPS-Erkennung und Shutdown
- [`beispiele/vbxw-demo/`](beispiele/vbxw-demo/README.md) – vollständige Demo
- [`beispiele/vbxw-fastcgi/`](beispiele/vbxw-fastcgi/README.md) – fertige
  Apache-/nginx-Konfigurationen und Docker-Compose-Beispiel

## Bauen und Testen

Voraussetzung ist Go. Der Serverkern und die VM laufen auf `amd64`
(Windows und Linux); das Dockerfile baut ausschließlich für `linux/amd64`.

```bash
go build ./...
go vet ./...
go test ./...
```

Die Programme:

```bash
go build -o vbxw ./cmd/vbxw
go build -o vbxw-fcgi ./cmd/vbxw-fcgi
```

`vbxw` ist der Hauptserver (Standalone oder mit `-mode fastcgi`).
`vbxw-fcgi` ist ein eigenständiges FastCGI-Startprogramm auf derselben
Startlogik. Der gemeinsame Kern `vbx-core` wird lokal über `go.mod`
eingebunden (siehe `replace vbx-core => ../vbx-core`).

## Struktur

- `*.go` – Serverkern: HTTP/HTTPS, Routing, statische Dateien, Middleware
- `fastcgi/` – FastCGI-Transport und Listener
- `configfile/` – `config.json` und `VBXW_*`-Umgebungsvariablen
- `service/` – Dienstintegration (Windows, systemd, launchd)
- `vbxhtml/` – Verarbeitung eingebetteter `<vbx>`-Blöcke und Fehlerseiten
- `internal/files/` – sichere Abbildung von URL-Pfaden auf Dateien
- `web/`, `namespaces/web/` – Anfrage-/Antworttypen und das Modul `web`
- `cmd/vbxw` – Hauptprogramm (Standalone und FastCGI)
- `cmd/vbxw-fcgi` – eigenständiges FastCGI-Startprogramm
- `cmd/internal/vbxwapp` – gemeinsame Startlogik der VBXW-Programme
- `docs/`, `md/` - Dokumentation
- `www/`, `errors/` - Standard-Startseite und Standard-Fehlerseiten
- `beispiele/` - Demo, Testskripte und FastCGI-Beispiele
- `Dockerfile`, `compose.yaml` - Containerbetrieb

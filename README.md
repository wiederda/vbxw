# vbxw

VBXW ist der eigenständige Webserver der VBX-Plattform. Er liefert HTML- und
HTM-Seiten aus und führt darin eingebettete `<vbx>`-Codeblöcke serverseitig
aus. Er ist von VBXD unabhängig und nutzt den gemeinsamen Kern `vbx-core`.

## Modul

Modulpfad: `vbxw`

Der gemeinsame Kern wird lokal über `go.mod` eingebunden:

```go
require vbx-core v0.0.0

replace vbx-core => ../vbx-core
```

## Struktur

- `*.go` – Serverkern: HTTP/HTTPS, Routing, statische Dateien, Middleware
- `fastcgi/` – FastCGI-Transport und Listener
- `configfile/` – `config.json` und `VBXW_*`-Umgebungsvariablen
- `service/` – Dienstintegration (Windows, systemd, launchd)
- `vbxhtml/` – Verarbeitung eingebetteter `<vbx>`-Blöcke
- `internal/files/` – sichere Abbildung von URL-Pfaden auf Dateien
- `web/`, `namespaces/web/` – Anfrage-/Antworttypen und Modul `web`
- `cmd/vbxw` – Hauptprogramm (Standalone und FastCGI)
- `cmd/vbxw-fcgi` – eigenständiges FastCGI-Startprogramm
- `cmd/vbxweb` – früherer VBB-basierter Prototyp
- `cmd/internal/vbxwapp` – gemeinsame Startlogik der VBXW-Programme
- `docs/` – `VBXW.md`, `VBXW-FastCGI.md`, `VBXW-Namespaces.md`
- `md/web.md` – Referenz der `web.*`-Funktionen
- `beispiele/` – Demo, Testskripte und FastCGI-Beispiele für Apache/nginx
- `Dockerfile`, `compose.yaml` – Containerbetrieb

## FastCGI hinter Apache und nginx

`vbxw-fcgi` (oder `vbxw -mode fastcgi`) arbeitet wie PHP-FPM als
FastCGI-Responder: Apache (`mod_proxy_fcgi`) und nginx
(`ngx_http_fastcgi_module`) liefern statische Dateien selbst aus und leiten
`.html`/`.htm` an VBXW weiter, das die `<vbx>`-Blöcke ausführt. Fertige
Konfigurationen, Beispielseiten und ein Docker-Compose-Beispiel stehen in
[`beispiele/vbxw-fastcgi/`](beispiele/vbxw-fastcgi/README.md); das
Sicherheits- und Betriebskonzept in
[`docs/VBXW-FastCGI.md`](docs/VBXW-FastCGI.md).

## Bauen und Testen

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

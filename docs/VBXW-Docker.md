# VBXW im Docker-Container

VBXW lässt sich als unprivilegierter Container betreiben. Im Repository
liegen dafür `Dockerfile` und `compose.yaml`. Das Image baut ausschließlich
für `linux/amd64` und enthält den Standalone-Server `vbxw` sowie das
FastCGI-Startprogramm `vbxw-fcgi`. Zusätzlich bringt es eine
Standard-Startseite („Willkommen bei VBXW“) und die Standard-Fehlerseiten
mit.

Im Containerbetrieb liest VBXW seine Einstellungen ausschließlich aus
`VBXW_*`-Umgebungsvariablen. Eine `config.json` und die Option `-config`
werden nicht ausgewertet. Das Image setzt `VBXW_CONTAINER=1` bereits fest;
im Container ist keine weitere Kennzeichnung nötig.

Ein Container betreibt genau einen VBXW-Prozess. Sessions und der
Übersetzungscache liegen im Arbeitsspeicher dieses Prozesses; mehrere
Container teilen sie nicht.

## Schnellstart

Die mitgelieferte `compose.yaml` bindet die Standardinhalte aus `./www` und
`./errors` ein. Für persistente Daten und TLS-Dateien werden `data` und `tls`
benötigt:

```bash
mkdir -p data tls
docker compose up -d --build
```

Danach ist VBXW unter `http://127.0.0.1:9080/` mit der Standardseite
„Willkommen bei VBXW“ erreichbar. Der Healthcheck antwortet unter
`http://127.0.0.1:9080/healthz`:

```bash
docker compose logs -f vbxw
curl -i http://127.0.0.1:9080/healthz
docker compose down
```

- `./www` wird schreibgeschützt nach `/var/html/vbxw/www` eingebunden und
  enthält die Standard-`index.html` sowie eigene Seiten.
- `./errors` wird schreibgeschützt nach `/var/html/vbxw/errors` eingebunden und
  enthält die Standard-Fehlerseiten.
- `./data` wird nach `/var/lib/vbxw` eingebunden und enthält persistente
  Daten, relative Schreibzugriffe von VBX-Code und standardmäßig
  `logs/access.log`.
- `./tls` wird schreibgeschützt nach `/run/secrets` eingebunden. Die
  Beispielpfade sind `/run/secrets/vbxw_cert` und `/run/secrets/vbxw_key`.
- Der Container läuft als Benutzer und Gruppe `10001:10001`. `./data` muss
  für diese UID/GID schreibbar sein; TLS-Dateien müssen für diese UID/GID
  lesbar sein. Auf Linux kann `./data` beispielsweise mit
  `chown -R 10001:10001 data` vorbereitet werden.

## Image und Laufzeit

| Eigenschaft | Wert |
|---|---|
| Zielplattform | `linux/amd64` |
| Laufzeitbasis | Alpine Linux mit `ca-certificates` |
| Programme | `/usr/local/bin/vbxw`, `/usr/local/bin/vbxw-fcgi` |
| Standard-Website | `/var/html/vbxw/www/index.html` („Willkommen bei VBXW“) |
| Standard-Fehlerseiten | `/var/html/vbxw/errors/<status>.html` |
| Standard-Entrypoint | `/usr/local/bin/vbxw` (Standalone-Betrieb) |
| Benutzer/Gruppe | `10001:10001` |
| Arbeitsverzeichnis | `/var/lib/vbxw` |
| Deklarierte Ports | `80` (HTTP), `443` (HTTPS) |
| Container-Kennzeichnung | `VBXW_CONTAINER=1` |

- Das `Dockerfile` ist mehrstufig; die Laufzeit enthält nur die Binaries,
  Zertifikatsdaten sowie die Standardinhalte aus `www/` und `errors/`. Das
  Build-Argument `VERSION` setzt die angezeigte Version (Standard `dev`).
- Das Image legt `/var/html/vbxw/www` mit der Standard-`index.html` und
  `/var/html/vbxw/errors` mit den Standard-Fehlerseiten an. Ohne eingebundene
  Volumes werden diese Inhalte ausgeliefert; eigene Bind-Mounts ersetzen sie.
- `EXPOSE` öffnet keine Host-Ports. Die Zuordnung erfolgt über `ports:` in
  `compose.yaml` oder `-p` bei `docker run`.
- Der Container läuft unprivilegiert. Ports unter `1024` lassen sich in
  Docker über
  `sysctls: net.ipv4.ip_unprivileged_port_start: 0` im Container-
  Netzwerk-Namespace binden, wie in `compose.yaml` gesetzt. Alternativ
  werden `VBXW_HTTP_PORT` und `VBXW_HTTPS_PORT` auf Ports ab `1024` gelegt
  und diese Ports veröffentlicht.
- `compose.yaml` ergänzt `read_only: true`, `tmpfs: /tmp`,
  `cap_drop: ALL` und `no-new-privileges:true`. Weil VBXW beim Start
  `access.log` öffnet, muss das Log-Verzeichnis in einem schreibbaren
  Volume liegen (`./data` bzw. `/var/lib/vbxw`).
- Standardmäßig startet `vbxw` im Standalone-Betrieb. Für den
  FastCGI-Betrieb wird der Startbefehl ausdrücklich umgestellt, z. B.
  `command: ["/usr/local/bin/vbxw", "-mode", "fastcgi"]` oder
  `command: ["/usr/local/bin/vbxw-fcgi"]`.

## Umgebungsvariablen

VBXW wertet im Containerbetrieb ausschließlich die folgenden Variablen aus.
Nicht gesetzte oder nur aus Leerzeichen bestehende Variablen verwenden den
angegebenen Standardwert. Ungültige Werte verhindern den Start und werden mit
dem Namen der Variablen gemeldet.

### Betrieb und Netzwerk

| Variable | Standard | Bedeutung |
|---|---|---|
| `VBXW_CONTAINER` | im Image `1` | Aktiviert den Containerbetrieb nur bei exakt `1`; jeder andere Wert schaltet in den nativen Betrieb mit `config.json`. Im mitgelieferten Image nicht überschreiben. |
| `VBXW_BIND` | `0.0.0.0` | Bind-Adresse der internen Listener; gültige IP-Adresse oder `localhost`. Für rein lokalen Betrieb z. B. `127.0.0.1`. |
| `VBXW_HTTP_PORT` | `80` | Interner HTTP-Port (`1` bis `65535`); bei leerem Wert oder `0` gilt der Standard. Der HTTP-Listener bleibt auch bei aktiviertem TLS geöffnet. |
| `VBXW_HTTPS_PORT` | `443` | Interner HTTPS-Port (`1` bis `65535`); wird nur bei aktiviertem TLS als Listener geöffnet, ungültige Werte werden aber auch ohne TLS abgelehnt. Bei aktiviertem TLS müssen HTTP- und HTTPS-Port verschieden sein. |
| `VBXW_WEBROOT` | `/var/html/vbxw/www` | Dokumentenverzeichnis; relative Pfade beziehen sich auf das Arbeitsverzeichnis. Muss vorhanden und ein Verzeichnis sein. |
| `VBXW_REQUEST_MAX_CONCURRENT` | `64` | Maximale Zahl gleichzeitig ausgeführter Seitenanfragen; ganze Zahl größer `0`. |

### TLS

| Variable | Standard | Bedeutung |
|---|---|---|
| `VBXW_TLS_ENABLED` | `false` | Aktiviert TLS mit einem Wahrheitswert; üblich sind `true` und `false`. |
| `VBXW_TLS_CERT` | leer | Pfad zum PEM-Zertifikat im Container; bei aktiviertem TLS Pflicht. |
| `VBXW_TLS_KEY` | leer | Pfad zum privaten PEM-Schlüssel im Container; bei aktiviertem TLS Pflicht. |
| `VBXW_TLS_PQC` | nicht gesetzt | Optionaler Wahrheitswert (`true`/`false`) für den Schlüsselaustausch: nicht gesetzt belässt das Go-Standardverhalten; `true` bietet hybride PQC-Verfahren (bevorzugt `X25519MLKEM768`) und klassische Verfahren an; `false` bietet ausschließlich klassische Verfahren an. |

- Bei `VBXW_TLS_ENABLED=true` müssen Zertifikat und Schlüssel vorhanden,
  lesbar und ein gültiges Paar sein. Zusätzlich zum HTTPS-Listener bleibt der
  HTTP-Listener auf `VBXW_HTTP_PORT` aktiv; VBXW leitet HTTP nicht
  automatisch auf HTTPS um.
- Bei deaktiviertem TLS werden `VBXW_TLS_CERT`, `VBXW_TLS_KEY` und
  `VBXW_TLS_PQC` nicht verwendet, auch wenn sie gesetzt sind. So kann eine
  Compose-Datei für Reverse-Proxy-Betrieb unverändert bleiben.

### Protokollierung und Access-Log

| Variable | Standard | Bedeutung |
|---|---|---|
| `VBXW_LOG_LEVEL` | `info` | Protokollstufe der Betriebsmeldungen: `debug`, `info`, `warning` (Alias `warn`) oder `error`. |
| `VBXW_LOG_TARGET` | `stdout` | Ausgabeziel der Betriebsmeldungen: `stdout` oder `stderr`. |
| `VBXW_LOG_DIR` | `logs` | Verzeichnis für die instanzbezogene Datei `access.log`; relative Pfade beziehen sich auf das Arbeitsverzeichnis `/var/lib/vbxw`. Verzeichnis und Elternverzeichnisse werden beim Start angelegt. |

- Mit den Standardwerten liegt das Access-Log unter
  `/var/lib/vbxw/logs/access.log` und landet im Volume `./data`.
- `VBXW_LOG_TARGET` betrifft nur die Betriebsmeldungen. Das Access-Log wird
  immer als Datei im Log-Verzeichnis geschrieben und enthält je Anfrage eine
  Zeile mit UTC-Zeitstempel, Methode, Pfad ohne Query-String, Status, Größe
  und Dauer. Zugangsdaten, Cookies, Query-Parameter und Formulardaten werden
  nicht protokolliert.
- Das Access-Log wird derzeit nicht automatisch rotiert. Für längere
  Laufzeiten muss es extern rotiert oder über eine andere Ablage gesammelt
  werden. Die Docker-Logrotation in `compose.yaml` betrifft nur die
  Standardausgabe des Containers.

### FastCGI

| Variable | Standard | Bedeutung |
|---|---|---|
| `VBXW_FASTCGI_NETWORK` | `unix` | Transport des FastCGI-Endpunkts: `unix`, `tcp` oder `inherit`. |
| `VBXW_FASTCGI_ADDRESS` | siehe unten | Socket-Pfad bei `unix`, Loopback-Adresse `host:port` bei `tcp`; bei `inherit` muss der Wert leer sein. |
| `VBXW_FASTCGI_SOCKET_MODE` | `0600` | Oktalrechte eines selbst angelegten Unix-Sockets. Der Eigentümer muss lesen und schreiben dürfen; Ausführungsrechte und Rechte für andere Benutzer sind unzulässig (z. B. `0600` oder `0660`). |

Standardwerte für `VBXW_FASTCGI_ADDRESS`:

- `VBXW_FASTCGI_NETWORK=unix`: `/var/lib/vbxw/fastcgi.sock`
- `VBXW_FASTCGI_NETWORK=tcp`: `127.0.0.1:9000`; gültig sind ausschließlich
  Loopback-Adressen (`127.0.0.0/8` oder `::1`) mit Port `1` bis `65535`
- `VBXW_FASTCGI_NETWORK=inherit`: leer; der Listener wird von `stdin`
  übernommen

Die FastCGI-Variablen werden auch im Standalone-Betrieb geprüft; ungültige
Angaben verhindern den Start. Der FastCGI-Endpunkt wird nur im Modus
`fastcgi` geöffnet.

### Fest vorgegebene Einstellungen

Weil im Container keine `config.json` gilt, sind diese Werte nicht über
Umgebungsvariablen änderbar und verwenden die Anwendungsstandardwerte:

- Session-Laufzeit: `30m`; Sessions nur im Arbeitsspeicher des Prozesses
- Maximale Anfragegröße: `1048576` Bytes (1 MiB)
- CSRF-Schutz: aktiv
- SSRF-Schutz: aktiv; keine Freigabeliste
- Größenlimits ausgehender Antworten und Downloads: jeweils `10mb`
- Shutdown-Frist: `10s`
- Vorladen des Übersetzungscaches: aus
- Rotation von `logging.file`: nicht verfügbar; `VBXW_LOG_TARGET` schreibt
  Betriebsmeldungen nach `stdout` oder `stderr`

## Abgleich mit `config.json`

Die folgende Gegenüberstellung ordnet jedes Feld der nativen `config.json`
einer `VBXW_*`-Variable zu oder nennt den im Container fest vorgegebenen Wert.
Im Containerbetrieb wird keine `config.json` gelesen.

| `config.json` | Nativer Standard | Im Container |
|---|---|---|
| `server.root` | `./www` (relativ zur `config.json`) | `VBXW_WEBROOT`, Standard `/var/html/vbxw/www` |
| `server.address` | `0.0.0.0` | `VBXW_BIND`, Standard `0.0.0.0` |
| `server.port` | `0` (automatisch `80` ohne TLS, `443` mit TLS) | `VBXW_HTTP_PORT` (Standard `80`) und `VBXW_HTTPS_PORT` (Standard `443`) |
| `server.tls.enabled` | `false` | `VBXW_TLS_ENABLED`, Standard `false` |
| `server.tls.cert` | leer | `VBXW_TLS_CERT`, Standard leer |
| `server.tls.key` | leer | `VBXW_TLS_KEY`, Standard leer |
| `server.tls.pqc` | nicht gesetzt (Go-Standard) | `VBXW_TLS_PQC`, Standard nicht gesetzt |
| `session.timeout` | `30m` | fest `30m` |
| `request.max_body` | `1048576` | fest `1048576` (1 MiB) |
| `request.max_concurrent` | `64` | `VBXW_REQUEST_MAX_CONCURRENT`, Standard `64` |
| `request.csrf` | `true` | fest `true` |
| `security.ssrf.enabled` | `true` | fest `true` |
| `security.ssrf.allow` | leer | fest leer (keine Freigabeliste) |
| `security.net.max_response_size` | `10mb` | fest `10mb` |
| `security.net.max_download_size` | `10mb` | fest `10mb` |
| `shutdown.timeout` | `10s` | fest `10s` |
| `logging.level` | `info` | `VBXW_LOG_LEVEL`, Standard `info` |
| `logging.file` | leer | nicht verwendet; Betriebsmeldungen gehen an `VBXW_LOG_TARGET` |
| `logging.directory` | abgeleitet (`logging.file`-Verzeichnis, sonst `logs/` neben der Konfiguration) | `VBXW_LOG_DIR`, Standard `logs` (relativ zu `/var/lib/vbxw`) |
| `logging.rotation.type` | nicht gesetzt | nicht verwendet; `access.log` wird nicht automatisch rotiert |
| `logging.rotation.max_file_size` | nicht gesetzt | nicht verwendet |
| `logging.rotation.max_files` | `5` (nur bei gesetzter Rotation) | nicht verwendet |
| `fastcgi.network` | Linux/macOS `unix`, Windows `tcp` | `VBXW_FASTCGI_NETWORK`, Standard `unix` |
| `fastcgi.address` | Linux/macOS `vbxw-fcgi.sock` (relativ zur `config.json`), Windows `127.0.0.1:9000` | `VBXW_FASTCGI_ADDRESS`; Standard je Netzwerk: `unix` `/var/lib/vbxw/fastcgi.sock`, `tcp` `127.0.0.1:9000`, `inherit` leer |
| `fastcgi.socket_mode` | `0600` | `VBXW_FASTCGI_SOCKET_MODE`, Standard `0600` |
| `preload.enabled` | `false` | fest `false` |
| `preload.patterns` | leer; bei `enabled: true` gelten `*.html`, `*.htm` im Wurzelverzeichnis | fest leer (Preload aus) |

Besonderheiten gegenüber dem nativen Betrieb:

- `VBXW_CONTAINER` und `VBXW_LOG_TARGET` haben keine Entsprechung in der
  `config.json`. `VBXW_HTTP_PORT` und `VBXW_HTTPS_PORT` ersetzen gemeinsam
  `server.port`: Der HTTP-Listener ist immer aktiv, der HTTPS-Listener kommt
  bei `VBXW_TLS_ENABLED=true` hinzu.
- Relative Pfade in `config.json` beziehen sich auf das Verzeichnis der
  Konfigurationsdatei. Relative Container-Pfade (`VBXW_WEBROOT`,
  `VBXW_LOG_DIR`, `VBXW_TLS_CERT`, `VBXW_TLS_KEY` und ein Unix-Pfad in
  `VBXW_FASTCGI_ADDRESS`) beziehen sich auf das Arbeitsverzeichnis
  `/var/lib/vbxw`.
- Bei deaktiviertem TLS lehnt die native Konfiguration gesetzte `cert`- oder
  `key`-Werte ab. Im Container bleiben `VBXW_TLS_CERT` und `VBXW_TLS_KEY`
  unberücksichtigt, damit dieselbe Compose-Datei auch hinter einem
  Reverse Proxy verwendet werden kann.
- Der Standard-Socket `vbxw-fcgi.sock` der nativen Konfiguration liegt neben
  der `config.json`; der Container-Standard `/var/lib/vbxw/fastcgi.sock` liegt
  im persistenten Arbeitsverzeichnis.
- `logging.file` und `logging.rotation` gibt es im Container nicht; die
  Betriebsmeldungen schreibt VBXW nach `stdout` oder `stderr`, das Access-Log
  bleibt eine separate Datei im Log-Verzeichnis.

## Listener, TLS und Healthcheck

- Im Containerbetrieb lauscht VBXW immer auf `VBXW_BIND:VBXW_HTTP_PORT`.
  Bei aktiviertem TLS kommt ein zweiter Listener auf
  `VBXW_BIND:VBXW_HTTPS_PORT` hinzu. Beide Ports werden unabhängig
  freigegeben.
- `GET /healthz` steht nur im Containerbetrieb bereit und antwortet mit
  Status `200`, `Content-Type: text/plain; charset=utf-8`,
  `Cache-Control: no-store` und dem Text `ok`. Die mitgelieferte
  `compose.yaml` prüft `http://127.0.0.1:80/healthz`. Wird
  `VBXW_HTTP_PORT` geändert, muss die Healthcheck-Adresse in der
  Compose-Datei angepasst werden.
- Für TLS hinter einem Reverse Proxy bleibt `VBXW_TLS_ENABLED=false`; der
  Proxy terminiert TLS und leitet auf den internen HTTP-Port weiter. Bei
  direktem TLS zeigt der HTTPS-Listener auf `VBXW_HTTPS_PORT`; der
  HTTP-Listener bleibt für Healthcheck und gegebenenfalls Weiterleitungen
  erreichbar.
- Die mitgelieferte `compose.yaml` veröffentlicht standardmäßig Host-Port
  `9080` auf Container-Port `80` und Host-Port `9443` auf Container-Port
  `443`. Bei deaktiviertem TLS ist der HTTPS-Port nicht belegt; die
  Freigabe kann dann entfernt werden.

## Volumes und Compose-Betrieb

Die mitgelieferte `compose.yaml` verwendet:

| Einstellung | Zweck |
|---|---|
| `./www:/var/html/vbxw/www:ro` | Schreibgeschützte Webinhalte inkl. Standard-`index.html` |
| `./errors:/var/html/vbxw/errors:ro` | Schreibgeschützte Standard- und eigene Fehlerseiten |
| `./data:/var/lib/vbxw` | Schreibbares Arbeits- und Logverzeichnis; enthält `logs/access.log` und relative Anwendungsdaten |
| `./tls:/run/secrets:ro` | Schreibgeschützte TLS-Dateien; kann leer bleiben, solange TLS deaktiviert ist |
| `sysctls: net.ipv4.ip_unprivileged_port_start: 0` | Erlaubt dem unprivilegierten Benutzer das Binden von Ports unter `1024` im Container |
| `read_only: true`, `tmpfs: /tmp` | Schreibgeschütztes Root-Dateisystem mit flüchtigem `/tmp` |
| `cap_drop: ALL`, `no-new-privileges:true` | Keine zusätzlichen Rechte für den Prozess |
| `stop_grace_period: 35s` | Mehr Zeit als die `10s`-Shutdown-Frist, damit Docker VBXW per `SIGTERM` geordnet beenden kann |
| `logging` (`json-file`, `10m`, `3` Dateien) | Rotation der Container-Standardausgabe durch Docker |
| `healthcheck` | Regelmäßiger Aufruf von `/healthz` über den internen HTTP-Port |

`VBXW` ist als PID 1 im Container der Hauptprozess (`ENTRYPOINT` in
Exec-Form) und empfängt `SIGTERM` direkt. Beim Beenden nimmt der Server keine
neuen Verbindungen mehr an; laufende Anfragen dürfen bis zur
Shutdown-Frist abschließen.

### Direkter Start mit `docker run`

```bash
docker build -t vbxw:latest .
mkdir -p data tls
docker run -d --name vbxw \
  --read-only --tmpfs /tmp --cap-drop ALL \
  --security-opt no-new-privileges:true \
  --sysctl net.ipv4.ip_unprivileged_port_start=0 \
  -p 9080:80 \
  -v "$PWD/data:/var/lib/vbxw" \
  vbxw:latest
```

Das Image liefert die Standardseite und die Standard-Fehlerseiten ohne
weitere Bind-Mounts aus `/var/html/vbxw/www` und `/var/html/vbxw/errors` aus.
Für eigene Inhalte können zusätzlich
`-v "$PWD/www:/var/html/vbxw/www:ro"` und
`-v "$PWD/errors:/var/html/vbxw/errors:ro"` ergänzt werden.

Für direkten TLS-Betrieb zusätzlich `--sysctl` beibehalten bzw. die
HTTPS-Portfreigabe ergänzen, `./tls:/run/secrets:ro` einbinden und
`VBXW_TLS_ENABLED=true` sowie `VBXW_TLS_CERT` und `VBXW_TLS_KEY` setzen.
Private Schlüssel sollten nicht ins Image kopiert, sondern als Volume oder
Container-Secret eingebunden werden.

## Fehlerseiten im Container

Das Image enthält die Standard-Fehlerseiten bereits unter
`/var/html/vbxw/errors/` (`400.html`, `401.html`, `403.html`, `404.html`,
`405.html`, `413.html`, `429.html`, `500.html`, `502.html`, `503.html` und
`504.html`). Im Repository liegt dasselbe Verzeichnis als `./errors` und wird
von `compose.yaml` schreibgeschützt nach `/var/html/vbxw/errors` eingebunden.

- Das Dokumentenverzeichnis `/var/html/vbxw/www` trägt den Namen `www`. VBXW
  sucht websitebezogene Fehlerseiten deshalb automatisch im
  Geschwisterverzeichnis `/var/html/vbxw/errors`.
- Das Verzeichnis wird von VBXW nicht automatisch angelegt oder verändert;
  im Image und im Repository ist es bereits vorhanden. Eigene Seiten können
  die Standardseiten ersetzen.
- Ein Fehlerseitenverzeichnis ist nicht direkt über HTTP erreichbar. Fehlt
  eine passende Seite, antwortet VBXW mit dem HTTP-Status ohne HTML-Inhalt.
- Die globalen Standardseiten neben der ausführbaren Datei würden unter
  `/usr/local/bin/errors` liegen. Der unprivilegierte Container mit
  schreibgeschütztem Root-Dateisystem benötigt diesen Fallback nicht, weil die
  websitebezogenen Standardseiten unter `/var/html/vbxw/errors` bereitstehen.

## FastCGI im Container

Das Image enthält beide Programme. Für den FastCGI-Betrieb wird der
Startbefehl des Containers umgestellt und der Endpunkt über die
FastCGI-Variablen konfiguriert. Der Endpunkt wird nicht über `ports:`
veröffentlicht und nie an eine öffentliche Adresse gebunden.

Bevorzugt wird ein Unix-Socket in einem gemeinsamen Volume mit einem
getrennten nginx- oder Apache-Container. Beide Container müssen auf den
Socket zugreifen können (gleiche UID/GID oder passende Gruppe; Socket-Rechte
z. B. `0660`). Ein vollständiges Beispiel liegt unter
[`../beispiele/vbxw-fastcgi/docker/`](../beispiele/vbxw-fastcgi/docker/)
mit `compose.nginx.yaml` und `nginx.conf`. Grundlagen zu Endpunktschutz,
HTTPS-Erkennung und Shutdown stehen in
[`VBXW-FastCGI.md`](VBXW-FastCGI.md).

```yaml
services:
  vbxw-fcgi:
    image: vbxw:latest
    command: ["/usr/local/bin/vbxw-fcgi"]
    environment:
      VBXW_CONTAINER: "1"
      VBXW_WEBROOT: "/var/html/vbxw/www"
      VBXW_FASTCGI_NETWORK: "unix"
      VBXW_FASTCGI_ADDRESS: "/run/vbxw/fastcgi.sock"
      VBXW_FASTCGI_SOCKET_MODE: "0660"
    volumes:
      - ./www:/var/html/vbxw/www:ro
      - fastcgi-socket:/run/vbxw
```

Im FastCGI-Betrieb gibt es keinen HTTP-Listener und damit keinen
`/healthz`-Endpunkt. Die Beispielkonfiguration prüft stattdessen die
Existenz des Unix-Sockets.

## Betriebsgrenzen

- Das Image unterstützt ausschließlich `linux/amd64`; VBX-Code wird in
  diesem Container nicht auf anderen Architekturen nativ ausgeführt.
- Ein Container ist eine Instanz mit eigenem Speicher. Sessions und
  Übersetzungscache werden nicht zwischen mehreren Containern geteilt. Für
  mehrere Instanzen sind klebende Verbindungen je Instanz oder eine
  einzelne Instanz nötig.
- Die Anwendung liest im Container keine `config.json`. Alle änderbaren
  Einstellungen sind in den Tabellen oben aufgeführt; alle übrigen Werte
  entsprechen den Standardwerten der Anwendung.

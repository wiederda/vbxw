# VBXW-FastCGI: HTML mit VBX hinter Apache und nginx

Dieses Beispiel zeigt die Einbindung von VBXW als FastCGI-Responder – analog
zu PHP-FPM: Apache und nginx liefern normale Dateien selbst aus und leiten nur
`.html`- und `.htm`-Anfragen an `vbxw-fcgi`. VBXW führt die `<vbx>`-Blöcke in
diesen Seiten aus und liefert das fertige HTML zurück. Die Webserver laden
VBXW nicht als natives Modul, sondern binden es über ihre FastCGI-Module ein
(`mod_proxy_fcgi` bei Apache, `ngx_http_fastcgi_module` bei nginx).

Grundlagen und Produktionskonfiguration:

- [`docs/VBXW-FastCGI.md`](../../docs/VBXW-FastCGI.md) – Sicherheits- und
  Betriebskonzept, Unix-Sockets, TLS, systemd, Windows-Dienst, Docker
- [`docs/VBXW.md`](../../docs/VBXW.md) - Abschnitt 7 FastCGI-Betrieb
- [`docs/VBXW-Docker.md`](../../docs/VBXW-Docker.md) - Containerbetrieb und
  `VBXW_*`-Umgebungsvariablen
- [`beispiele/vbxw-demo`](../vbxw-demo) – vollständige Demo mit Sessions,
  Fragmenten und Kontaktformular

## Dateien

| Datei | Zweck |
|---|---|
| `config.json` | VBXW-Konfiguration mit FastCGI über Loopback-TCP `127.0.0.1:9000` (Windows und Linux) |
| `config-unix.json` | Alternative mit Unix-Socket `vbxw-fcgi.sock` (Linux/macOS) |
| `www/index.html` | HTML-Seite mit `<vbx>`-Block, Query-Parameter `?name=...` und Formular |
| `www/formular.html` | POST-Formular mit CSRF-Schutz und Session-Speicherung |
| `www/ohne-vbx.html` | reine HTML-Seite ohne VBX-Block (wird unverändert ausgeliefert) |
| `www/style.css` | statische Datei, die der Webserver direkt ausliefert |
| `apache/vbxw.conf` | Apache-VirtualHost (HTTP, Loopback-TCP) |
| `nginx/vbxw.conf` | nginx-Serverblock (HTTP, Loopback-TCP) |
| `docker/compose.nginx.yaml` | Docker-Compose-Beispiel: nginx und `vbxw-fcgi` mit gemeinsamem Socket-Volume |
| `docker/nginx.conf` | zugehörige vollständige nginx-Konfiguration |

## Schnellstart mit Apache oder nginx

1. VBXW bauen und den FastCGI-Responder starten (aus dem Repository-Stamm):

   ```bash
   go build -o vbxw-fcgi ./cmd/vbxw-fcgi
   vbxw-fcgi -config beispiele/vbxw-fastcgi/config.json
   ```

   Alternativ funktioniert auch `vbxw -config beispiele/vbxw-fastcgi/config.json -mode fastcgi`.
   Der Responder lauscht auf `127.0.0.1:9000`; die Logausgabe erscheint auf
   stderr.

2. Webserver-Konfiguration anpassen und einbinden:

   - **Apache:** in `apache/vbxw.conf` die Zeile `Define VBXW_WEBROOT ...` auf
     das eigene `www`-Verzeichnis setzen (absolute Pfade, unter Windows mit
     `C:/...`), dann die Datei in die Apache-Konfiguration aufnehmen
     (z. B. `Include`). Benötigt `mod_proxy` und `mod_proxy_fcgi`, Apache
     2.4.26 oder neuer.
   - **nginx:** in `nginx/vbxw.conf` den `root`-Pfad auf das eigene
     `www`-Verzeichnis setzen und den `server`-Block in den `http`-Bereich der
     `nginx.conf` aufnehmen (z. B. `/etc/nginx/conf.d/vbxw.conf`).

3. Webserver-Konfiguration prüfen und neu laden:

   ```bash
   # Apache
   apachectl configtest && apachectl graceful

   # nginx
   nginx -t && nginx -s reload
   ```

4. Aufrufen:

   ```text
   http://127.0.0.1:8080/index.html?name=Ada
   http://127.0.0.1:8080/
   http://127.0.0.1:8080/ohne-vbx.html
   http://127.0.0.1:8080/style.css
   ```

   Die Startseite zeigt `name=Ada` aus dem Query-String; `/style.css` liefert
   der Webserver ohne VBXW-Beteiligung aus.

## Funktionstest mit curl

```bash
# Dynamische HTML-Seite mit VBX und Query-Parameter
curl -sS "http://127.0.0.1:8080/index.html?name=Ada"

# POST mit CSRF: erst Token und Session-Cookie holen, dann senden
curl -sS -c cookies.txt http://127.0.0.1:8080/formular.html -o formular.html
TOKEN=$(grep -o 'name="_csrf" value="[0-9a-f]*"' formular.html | sed 's/.*value="//; s/"$//')
curl -sS -b cookies.txt -X POST http://127.0.0.1:8080/formular.html \
  --data-urlencode "_csrf=$TOKEN" --data-urlencode "name=Ada"

# POST ohne Token muss 403 liefern
curl -sS -o /dev/null -w "%{http_code}\n" -b cookies.txt \
  -X POST http://127.0.0.1:8080/formular.html --data-urlencode "name=Ada"
```

## Unix-Socket unter Linux/macOS

Für Produktion ist ein Unix-Socket gegenüber Loopback-TCP bevorzugt. Dazu
`config-unix.json` verwenden oder den `fastcgi`-Bereich anpassen:

```json
"fastcgi": {
  "network": "unix",
  "address": "/run/vbxw/fastcgi.sock",
  "socket_mode": "0660"
}
```

Der Socket liegt außerhalb des Dokumentenverzeichnisses. Läuft der Webserver
unter einem anderen Benutzer als VBXW, muss der Zugriff über eine gemeinsame
Gruppe (Socket-Rechte `0660`, passende Gruppe/ACL) oder systemd-Socket-
Aktivierung geregelt werden. Details und Beispiele stehen in
[`docs/VBXW-FastCGI.md`](../../docs/VBXW-FastCGI.md), Abschnitte 2 und 5.
In den Webserver-Konfigurationen wird dann `fastcgi_pass unix:/run/vbxw/fastcgi.sock;`
(nginx) bzw. `SetHandler "proxy:unix:/run/vbxw/fastcgi.sock|fcgi://localhost/"`
(Apache) verwendet.

## HTTPS

TLS endet am Webserver. VBXW erkennt HTTPS ausschließlich am FastCGI-Parameter
`HTTPS=on` (bzw. `ON`/`1`):

- nginx: `fastcgi_param HTTPS $https if_not_empty;` (in den Beispielen bereits
  enthalten),
- Apache im TLS-VirtualHost: `ProxyFCGISetEnvIf true HTTPS "on"`, im
  Klartext-VirtualHost `ProxyFCGISetEnvIf true !HTTPS`.

Client-Header wie `X-Forwarded-Proto` werden nicht als HTTPS-Nachweis verwendet.
Vollständige TLS-Beispiele stehen in
[`docs/VBXW-FastCGI.md`](../../docs/VBXW-FastCGI.md), Abschnitt 5.

## Docker mit nginx

Im Verzeichnis `beispiele/vbxw-fastcgi/docker`:

```bash
docker compose -f compose.nginx.yaml up --build
```

Danach ist das Beispiel unter `http://127.0.0.1:9080/` erreichbar. `vbxw-fcgi`
und nginx teilen sich das benannte Volume `fastcgi-socket` unter `/run/vbxw`;
beide Container laufen als UID/GID `10001:10001`, der Socket hat die Rechte
`0660`. Der FastCGI-Endpunkt wird nicht veröffentlicht. Der Containerbetrieb
ist wegen fehlender Docker-Installation in der Entwicklungsumgebung nicht
praktisch getestet; die native Einbindung mit Apache und nginx ist geprüft
(siehe unten). Für Apache im Container gilt dasselbe Socket-Volume-Prinzip mit
`mod_proxy_fcgi`; die passende VirtualHost-Konfiguration steht in
[`docs/VBXW-FastCGI.md`](../../docs/VBXW-FastCGI.md), Abschnitt 5.1.

## Sicherheit

- Der FastCGI-Endpunkt ist ausschließlich lokal erreichbar: Unix-Socket mit
  passenden Rechten oder Loopback-TCP (`127.0.0.1`/`::1`). Externe
  Bind-Adressen lehnt VBXW ab.
- `vbxw-fcgi` ist kein Webserver: Zugriffsschutz, TLS und das Ausliefern
  statischer Dateien übernimmt der vorgeschaltete Webserver.
- `request.csrf: true` in der Beispielkonfiguration schützt POST-Formulare.
- Sessions sind prozesslokal; für mehrere VBXW-Prozesse wären Sticky Sessions
  oder ein gemeinsamer Session-Store nötig.

## Geprüft

Am 2026-12-22 wurde die Einbindung unter Windows mit echtem nginx 1.28.3 und
Apache 2.4.72 (Apache Lounge, Win64) über Loopback-TCP getestet: Aufruf von
`/index.html?name=Ada`, `/` (Indexauflösung), `/ohne-vbx.html`, statischem
`/style.css`, fehlender Seite (`404`) und `HEAD`; VBXW hat die Seiten jeweils
verarbeitet und die VBX-Ausgabe geliefert. Linux mit Unix-Socket, TLS sowie
der Docker-Betrieb stehen noch aus.

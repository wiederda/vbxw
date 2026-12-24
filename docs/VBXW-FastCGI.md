# VBXW – FastCGI-Betrieb

VBXW kann als FastCGI-Responder hinter Apache oder nginx betrieben werden –
ähnlich wie PHP-FPM. Der vorgeschaltete Webserver liefert statische Dateien
selbst aus und leitet `.html`- und `.htm`-Anfragen an VBXW weiter. VBXW führt
die `<vbx>`-Codeblöcke aus und liefert das fertige HTML zurück.

Der FastCGI-Betrieb ist ein zusätzlicher Modus neben dem Standalone-Betrieb.
Beide Wege nutzen dieselbe Seitenverarbeitung, dieselbe Konfiguration und
dieselbe Sicherheitsrichtlinie (`security.ssrf`, `security.net`,
`request.max_body`, `request.max_concurrent`, `request.csrf`).

Fertige Beispiele stehen in
[`../beispiele/vbxw-fastcgi/`](../beispiele/vbxw-fastcgi/README.md).

## 1. Starten und konfigurieren

Den FastCGI-Responder startet man mit einem der folgenden Befehle:

```bash
vbxw -config /etc/vbxw/config.json -mode fastcgi
vbxw-fcgi -config /etc/vbxw/config.json
```

`vbxw-fcgi` nutzt dieselbe Startlogik wie `vbxw`. Ohne `-mode` läuft `vbxw`
im Standalone-Betrieb. Der Bereich `fastcgi` in `config.json` ist optional und
wird nur im FastCGI-Betrieb verwendet:

```json
{
  "server": {
    "root": "/var/www/vbxw"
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

| Feld | Bedeutung | Standard |
|---|---|---|
| `fastcgi.network` | `unix`, `tcp` oder `inherit` | Linux/macOS: `unix`; Windows: `tcp` |
| `fastcgi.address` | Socket-Pfad (relativ zur `config.json` möglich) oder Loopback-`host:port`; bei `inherit` leer | Unix: `vbxw-fcgi.sock`; Windows: `127.0.0.1:9000` |
| `fastcgi.socket_mode` | Dateirechte eines selbst angelegten Unix-Sockets (Oktalwert) | `0600` |

Regeln:

- **`unix`**: VBXW legt den Socket mit `socket_mode` an. Erlaubt sind
  Oktalwerte, die dem Eigentümer Lesen und Schreiben erlauben, keine
  Ausführungsrechte und keine Rechte für „andere“ (`o`) enthalten; üblich sind
  `0600` und `0660`. Ein vorhandener Socket wird nur entfernt, wenn er
  tatsächlich ein Socket ist und keine Verbindung annimmt. Andere Dateien
  werden nicht gelöscht. Beim Beenden entfernt VBXW einen selbst angelegten
  Socket.
- **`tcp`**: Die Adresse muss eine Loopback-IP mit Port `1` bis `65535` sein
  (`127.0.0.0/8` oder `::1`). `0.0.0.0`, `::`, LAN-Adressen und Hostnamen wie
  `localhost` werden abgelehnt.
- **`inherit`**: VBXW übernimmt einen bereits geöffneten Listener von `stdin`
  (z. B. Apache `fcgistarter` oder systemd-Socket-Aktivierung). Die Rechte
  legt der übergebende Dienst fest. `vbxw-fcgi` verwendet `inherit`
  weiterhin dann, wenn eine ältere Konfiguration noch keinen Bereich `fastcgi`
  enthält; ein vorhandener Bereich hat Vorrang.
- Eine belegte Adresse führt zu einem Startfehler mit klarer Meldung.
- Im FastCGI-Betrieb wird der normale `server`-Listener nicht geöffnet.
  `server.root` bestimmt weiterhin das Dokumentenverzeichnis.

## 2. HTTPS-Erkennung

`Secure`-Cookies und die TLS-Kennzeichnung richten sich danach, ob eine
Anfrage über HTTPS kam. Im FastCGI-Betrieb gilt eine Anfrage **nur dann** als
HTTPS, wenn der vorgeschaltete Webserver den FastCGI-Parameter exakt auf
`HTTPS=on`, `HTTPS=ON` oder `HTTPS=1` setzt. Jeder andere Wert oder ein
fehlender Parameter bedeutet HTTP.

Nicht als HTTPS-Nachweis verwendet werden:

- `X-Forwarded-Proto`, `X-Forwarded-SSL`, `Forwarded` und andere
  `X-Forwarded-*`-Header,
- ein HTTP-Header `HTTPS` (kommt bei FastCGI als `HTTP_HTTPS` an),
- `REQUEST_SCHEME` und `SERVER_PORT`.

Clientseitig manipulierbare Header dürfen also nicht als HTTPS-Nachweis
dienen. Der kontrollierte Webserver muss den Parameter setzen.

**Apache** (ab 2.4.26, Modul `mod_proxy_fcgi`): Im TLS-VirtualHost
ausdrücklich `HTTPS=on` setzen, im Klartext-VirtualHost entfernen:

```apache
# TLS-VirtualHost
ProxyFCGISetEnvIf true HTTPS "on"

# Klartext-VirtualHost
ProxyFCGISetEnvIf true !HTTPS
```

**nginx** setzt den Parameter ausschließlich aus der Servervariable `$https`:

```nginx
fastcgi_param HTTPS $https if_not_empty;
```

Bei HTTP ist `$https` leer; `if_not_empty` lässt den Parameter dann ganz weg.

Auswirkungen:

- Bei `Secure=true` erhalten neue Session-Cookies (`VBXSID`) und per
  `web.SetCookie(..., {"secure": true})` gesetzte Cookies das Flag `Secure`.
- Bei `Secure=false` werden keine `Secure`-Flags gesetzt.
- Ein falsch konfigurierter Webserver, der `HTTPS=on` auch über HTTP sendet,
  verursacht `Secure`-Cookies über HTTP. Die Beispiele in Abschnitt 6 schließen
  das aus.

## 3. Schutz des FastCGI-Endpunkts

FastCGI bietet keine native Authentifizierung und keine
Transportverschlüsselung. Jeder Prozess, der den Endpunkt erreichen kann, kann
beliebige FastCGI-Parameter und Anfragedaten senden. Der Endpunktschutz ist
deshalb Aufgabe des Betriebssystems und der Container-Konfiguration.

| Betriebsweg | Schutz | Bewertung |
|---|---|---|
| Unix Domain Socket | Dateisystemrechte für Eigentümer/Gruppe, keine Netzwerkfreigabe | **Bevorzugt** auf Linux/macOS (und mit Einschränkungen unter Windows) |
| TCP an Loopback (`127.0.0.1`/`::1`) | nur lokale Prozesse; kein Zugriff von außen | Zulässig, wenn kein Unix-Socket möglich ist; Standard unter Windows |
| TCP an externe Adresse | keine Authentifizierung und keine Verschlüsselung | **Nicht zulässig**; wird von VBXW abgelehnt |

- Ein öffentlich erreichbarer FastCGI-Endpunkt ist nicht vorgesehen. VBXW
  lehnt jede nicht-lokale TCP-Adresse bei der Konfigurationsprüfung ab.
- Auch ein lokaler Endpunkt ist nur so sicher wie seine Rechte. VBXW sollte
  unter einem eigenen, minimal berechtigten Benutzer laufen; nicht benötigte
  lokale Benutzer dürfen keinen Zugriff erhalten.
- Socket-Verzeichnis und Socket dürfen nicht im Dokumentenverzeichnis liegen.
- TLS endet am Webserver; die Übergabe zwischen Webserver und VBXW muss über
  den geschützten lokalen Endpunkt erfolgen.

### Linux

Empfohlen ist ein eigener Benutzer `vbxw`, ein Socket unter `/run/vbxw/`
(z. B. `/run/vbxw/fastcgi.sock`) und eine gemeinsame Gruppe mit dem
Webserver-Benutzer (`www-data`, `nginx` oder ähnlich).

- Der Socket erhält `socket_mode: "0660"` und eine passende Gruppe/ACL; das
  Socket-Verzeichnis darf nicht für andere beschreibbar sein.
- Alternativ übernimmt systemd die Socket-Verwaltung über Socket-Aktivierung.
  Der Dienst nutzt `StandardInput=socket` und in der `config.json`
  `fastcgi.network: "inherit"` (mit leerem `address`). Dann verwaltet systemd
  Rechte und Lebensdauer des Sockets.

Beispiel mit gemeinsamer Gruppe `www-data` (Namen an die Distribution
anpassen):

```ini
# /etc/systemd/system/vbxw-fastcgi.socket
[Unit]
Description=VBXW FastCGI-Socket

[Socket]
ListenStream=/run/vbxw/fastcgi.sock
SocketUser=vbxw
SocketGroup=www-data
SocketMode=0660
DirectoryMode=0750
Accept=no

[Install]
WantedBy=sockets.target
```

```ini
# /etc/systemd/system/vbxw-fastcgi.service
[Unit]
Description=VBXW FastCGI-Responder
Requires=vbxw-fastcgi.socket
After=network.target vbxw-fastcgi.socket

[Service]
Type=simple
User=vbxw
SupplementaryGroups=www-data
ExecStart=/usr/local/bin/vbxw -config /etc/vbxw/config.json -mode fastcgi
StandardInput=socket
Restart=on-failure
RestartSec=5s

[Install]
WantedBy=multi-user.target
```

Aktivierung:

```bash
systemctl daemon-reload
systemctl enable --now vbxw-fastcgi.socket
```

Der Dienst wird bei der ersten Verbindung gestartet; der Webserver benötigt
Zugriff auf die Gruppe `www-data`. Ohne Socket-Aktivierung legt VBXW den
Socket selbst an (`network: "unix"`, `address: "/run/vbxw/fastcgi.sock"`,
`socket_mode: "0660"`); dann müssen Gruppen/ACL passend konfiguriert sein.

TCP an Loopback (`127.0.0.1:9000` oder `[::1]:9000`) ist nur eine Alternative,
wenn kein Unix-Socket möglich ist. Der Port darf nicht in einer Firewall nach
außen freigegeben werden.

### Windows

- Standard und Empfehlung ist `fastcgi.network: "tcp"` mit `127.0.0.1:9000`
  (oder `[::1]:9000`), da Unix-Sockets unter Windows je nach Webserver-Build
  und Dateisystem-ACL unterschiedlich unterstützt werden.
- Der Port wird nicht in der Windows-Firewall freigegeben und nicht über
  Port-Forwarding veröffentlicht.
- Apaches und nginx' FastCGI-Anbindung laufen als Dienst; VBXW läuft unter
  einem eigenen, minimal berechtigten Konto.
- Unix-Sockets unter Windows nur mit ausdrücklich geprüfter
  Webserver-Unterstützung und geprüften ACLs verwenden.
- Als Windows-Dienst wird der FastCGI-Betrieb mit
  `vbxw install -config <datei> -mode fastcgi` registriert; die
  Dienstkommandozeile enthält dann `-config <datei> -mode fastcgi`.
  `vbxw-fcgi` ist als Vordergrundprogramm vorgesehen.

### Docker

- Den FastCGI-Endpunkt **nicht** über `ports:` veröffentlichen und nicht an
  eine externe Adresse binden.
- **Empfohlen:** getrennter nginx-Container mit gemeinsamem Docker-Volume für
  das Socket-Verzeichnis (z. B. `/run/vbxw`). Beide Container brauchen
  passende `uid`/`gid` oder eine gemeinsame Gruppe sowie
  `VBXW_FASTCGI_SOCKET_MODE=0660`. Das Socket-Verzeichnis liegt nicht im
  Web-Volume.
- Alternativ können nginx und VBXW im selben Container-/Pod-Netzwerk über
  Loopback-TCP (`127.0.0.1:9000`) kommunizieren. Getrennte
  Compose-Container erreichen sich nicht über Loopback; dort ist die
  Socket-Variante nötig.
- Das Image enthält `vbxw` und `vbxw-fcgi`. Der Standard-Entrypoint ist der
  Standalone-Server. Für FastCGI den Start ausdrücklich umstellen:
  `command: ["/usr/local/bin/vbxw", "-mode", "fastcgi"]` oder
  `entrypoint: ["/usr/local/bin/vbxw-fcgi"]`.
- Das Image bringt die Standard-Website unter `/var/html/vbxw/www` und die
  Standard-Fehlerseiten unter `/var/html/vbxw/errors` mit. Bei eigenen
  Webinhalten wird `VBXW_WEBROOT` auf `/var/html/vbxw/www` gesetzt und das
  Webroot dorthin eingebunden; die Fehlerseiten bleiben als
  Geschwisterverzeichnis verfügbar.
- Der Container läuft unprivilegiert. Ein `read_only`-Container benötigt für
  das Socket-Verzeichnis ein beschreibbares Volume.

Relevante Umgebungsvariablen (nur bei `VBXW_CONTAINER=1`):
`VBXW_FASTCGI_NETWORK`, `VBXW_FASTCGI_ADDRESS`, `VBXW_FASTCGI_SOCKET_MODE`.
Allgemeine Container-Konfiguration, alle Variablen, Volumes und Healthcheck
stehen in [`VBXW-Docker.md`](VBXW-Docker.md).

## 4. FastCGI-Parameter und Zuordnung

VBXW übersetzt FastCGI-Anfragen mit den Go-Standardmitteln
(`net/http/fcgi` und `net/http/cgi.RequestFromMap`) in Anfragedaten. Die
wichtigsten Zuordnungen:

| FastCGI-Parameter | Pflicht? | Zuordnung / Verhalten |
|---|---|---|
| `REQUEST_METHOD` | ja | HTTP-Methode; fehlt sie → `500` |
| `SERVER_PROTOCOL` | ja | Protokollversion (`HTTP/1.1` usw.); fehlt oder ungültig → `500` |
| `REQUEST_URI` | empfohlen | Pfad und Query-String; hat Vorrang vor `SCRIPT_NAME`/`PATH_INFO`/`QUERY_STRING` |
| `SCRIPT_NAME`, `PATH_INFO`, `QUERY_STRING` | Fallback | nur ausgewertet, wenn `REQUEST_URI` fehlt oder leer ist |
| `CONTENT_TYPE` | optional | Anfrage-Header `Content-Type` |
| `CONTENT_LENGTH` | optional | Anfrage-Header `Content-Length` und Body-Begrenzung; ungültig → `500` |
| Body (`FCGI_STDIN`) | optional | Anfragetext; beim Lesen durch `request.max_body` begrenzt, Überschreitung → `413` |
| `HTTP_HOST` | empfohlen | `Host`; fehlt er, bleibt der Host leer |
| `HTTP_*` | optional | Anfrage-Header ohne `HTTP_`; Unterstriche werden zu Bindestrichen (`HTTP_X_TEST` → `X-Test`) |
| `HTTP_COOKIE` | optional | Anfrage-Cookies |
| `REMOTE_ADDR` | optional | IP des Aufrufers (`RemoteIP`) |
| `REMOTE_PORT` | optional | Port des Aufrufers |
| `HTTPS` | optional | nur exakt `on`, `ON` oder `1` bedeutet HTTPS |

- Fehlende optionale Parameter führen zu sicheren Standardwerten
  (`Secure=false`, leerer Host/Remote/Body usw.).
- `SCRIPT_FILENAME`, `SERVER_NAME` und `SERVER_PORT` werden nicht für die
  Dateiauflösung verwendet. VBXW löst Dateien selbst anhand von `server.root`
  und dem angefragten Pfad auf.
- FastCGI-Parameter werden in einer Map gespeichert; werden Schlüssel doppelt
  gesendet, gewinnt der zuletzt gelesene Wert. Webserver sollten jeden
  Schlüssel genau einmal senden.
- Der Parameter `HTTPS` ist nur so vertrauenswürdig wie der Endpunkt.

## 5. Shutdown und laufende Anfragen

Beim Beenden (`SIGINT`, `SIGTERM`, Windows-Dienst-Stopp oder Abbruch des
Kontexts) gilt:

1. Der Listener wird geschlossen; es werden keine neuen Verbindungen mehr
   angenommen. Neue Anfragen auf bereits bestehenden Verbindungen werden mit
   `503 Service Unavailable` beantwortet.
2. Laufende Anfragen dürfen bis `shutdown.timeout` abschließen.
3. Läuft die Frist ab, während noch Anfragen laufen, werden alle Verbindungen
   geschlossen; der Prozess endet mit Fehlerstatus.
4. Sobald keine Anfragen mehr laufen, werden verbliebene Leerlauf- und
   Keep-Alive-Verbindungen nach einem kurzen Auslaufintervall (100 ms)
   geschlossen. Die letzte Antwort einschließlich `END_REQUEST` wird noch
   vollständig übertragen. Der Prozess endet regulär.
5. Selbst angelegte Unix-Sockets werden entfernt.

Ein Verbindungsabbruch des Webservers beendet nur die betroffene Verbindung;
laufende Anfragen werden nicht abgebrochen. Panikschutz und das
Zugriffsprotokoll (`access.log`) gelten auch im FastCGI-Betrieb.

## 6. Sichere Konfigurationsbeispiele

Die Beispiele gehen von `/var/www/vbxw` als Dokumentenverzeichnis aus und
leiten ausschließlich `.html`- und `.htm`-Anfragen an VBXW weiter. Alle
übrigen Dateien liefert der Webserver statisch aus. Socket-Pfad und Rechte
müssen zur `config.json` und den Benutzern/Gruppen passen.

Fertige, direkt nutzbare Beispieldateien für lokale Tests (Apache- und
nginx-Konfiguration, `config.json` mit Loopback-TCP und Unix-Socket-Variante,
Beispielseiten sowie ein Docker-Compose-Beispiel mit nginx) liegen in
[`../beispiele/vbxw-fastcgi/`](../beispiele/vbxw-fastcgi/README.md).

### Apache (2.4.26 oder neuer)

Benötigte Module: `mod_ssl` (für TLS), `mod_proxy` und `mod_proxy_fcgi`.
`mod_proxy_fcgi` benötigt zwingend `mod_proxy`.

```apache
# /etc/apache2/sites-available/vbxw.conf
# Servername, Zertifikatspfade, Benutzer/Gruppen und Socket-Pfad anpassen.

<VirtualHost *:443>
    ServerName example.test
    DocumentRoot /var/www/vbxw

    SSLEngine on
    SSLCertificateFile    /etc/ssl/vbxw/fullchain.pem
    SSLCertificateKeyFile /etc/ssl/vbxw/privkey.pem

    # Vertrauenswürdige HTTPS-Übergabe: nur der TLS-Vhost setzt HTTPS=on.
    ProxyFCGISetEnvIf true HTTPS "on"

    <Directory /var/www/vbxw>
        Options -Indexes -ExecCGI
        AllowOverride None
        Require all granted
        DirectoryIndex index.html
    </Directory>

    # Dynamische Seiten an VBXW (Unix-Socket, bevorzugt).
    <FilesMatch "(?i)\.html?$">
        SetHandler "proxy:unix:/run/vbxw/fastcgi.sock|fcgi://localhost/"
    </FilesMatch>
</VirtualHost>

<VirtualHost *:80>
    ServerName example.test
    DocumentRoot /var/www/vbxw

    # Im Klartext darf kein HTTPS=on ankommen.
    ProxyFCGISetEnvIf true !HTTPS

    <Directory /var/www/vbxw>
        Options -Indexes -ExecCGI
        AllowOverride None
        Require all granted
        DirectoryIndex index.html
    </Directory>

    <FilesMatch "(?i)\.html?$">
        SetHandler "proxy:unix:/run/vbxw/fastcgi.sock|fcgi://localhost/"
    </FilesMatch>
</VirtualHost>
```

Hinweise:

- `ProxyFCGISetEnvIf` erfordert Apache 2.4.26 oder neuer. Die Bedingung `true`
  ist eine reine Serverbedingung und wertet keine Client-Header aus.
- `SetHandler "proxy:unix:/run/vbxw/fastcgi.sock|fcgi://localhost/"` übergibt
  `REQUEST_URI` einschließlich Query-String.
- TCP-Variante statt Unix-Socket (nur Loopback):
  `SetHandler "proxy:fcgi://127.0.0.1:9000/"` in beiden `FilesMatch`-Blöcken.
- Der Socket liegt außerhalb des `DocumentRoot`; Rechte über
  `socket_mode: "0600"` oder `"0660"` mit gemeinsamer Gruppe regeln.
- `ProxyPass`/`ProxyPassMatch` werden nicht benötigt; die `FilesMatch`-Lösung
  verhindert, dass statische Dateien durch den Proxy laufen.

### nginx

```nginx
# /etc/nginx/conf.d/vbxw.conf
server {
    listen 443 ssl;
    server_name example.test;

    ssl_certificate     /etc/ssl/vbxw/fullchain.pem;
    ssl_certificate_key /etc/ssl/vbxw/privkey.pem;

    root  /var/www/vbxw;
    index index.html;

    # Statische Dateien und Verzeichnisse (Indexauflösung intern auf /index.html).
    location / {
        try_files $uri $uri/ =404;
    }

    # Dynamische HTML-/HTM-Seiten an VBXW.
    location ~* \.(html|htm)$ {
        include fastcgi_params;
        fastcgi_param SCRIPT_FILENAME $document_root$fastcgi_script_name;

        # Nur TLS-Verbindungen liefern HTTPS=on; bei HTTP wird der Parameter
        # weggelassen.
        fastcgi_param HTTPS $https if_not_empty;

        # Bevorzugt: Unix-Socket. Alternativ: fastcgi_pass 127.0.0.1:9000;
        fastcgi_pass unix:/run/vbxw/fastcgi.sock;
    }
}

server {
    listen 80;
    server_name example.test;

    root  /var/www/vbxw;
    index index.html;

    location / {
        try_files $uri $uri/ =404;
    }

    location ~* \.(html|htm)$ {
        include fastcgi_params;
        fastcgi_param SCRIPT_FILENAME $document_root$fastcgi_script_name;

        # Bei HTTP ist $https leer; if_not_empty lässt den Parameter weg.
        fastcgi_param HTTPS $https if_not_empty;

        fastcgi_pass unix:/run/vbxw/fastcgi.sock; # oder 127.0.0.1:9000
    }
}
```

Hinweise:

- `location /` liefert alle übrigen Dateien direkt durch nginx aus. Die
  Regex-Location hat Vorrang und leitet `.html`/`.htm` immer an VBXW weiter.
- `index index.html` bewirkt bei `/` und Verzeichnissen eine interne
  Weiterleitung auf `/index.html`, die von der Regex-Location erfasst wird.
- `include fastcgi_params` liefert die CGI-Standardparameter; Client-Header
  werden automatisch als `HTTP_*` übertragen. Die Datei darf `HTTPS` nicht aus
  Client-Headern ableiten; die obige Zeile setzt es ausschließlich aus
  `$https`.
- `fastcgi_keep_conn` ist standardmäßig aus. Bei `on` werden
  Keep-Alive-Verbindungen beim Shutdown nach Abschluss der Anfragen sauber
  geschlossen.
- Der Socket liegt außerhalb des Webroots; Zugriff über `socket_mode` und
  Gruppe/ACL regeln.

## 7. Betriebshinweise und Grenzen

- **Sessions sind prozesslokal:** Sie liegen im Arbeitsspeicher eines
  VBXW-Prozesses. Mehrere VBXW-Prozesse hinter demselben Webserver teilen
  keine Sessions. Zulässig ist daher ein Prozess oder ein Betrieb mit
  klebenden Verbindungen (Sticky Sessions) je Prozess.
- **Parallelität:** Die VBX-Ausführung läuft bis zur Grenze
  `request.max_concurrent` parallel. Eine langsame Anfrage blockiert andere
  Anfragen nicht, belegt aber bis zu ihrem Ende einen Platz.
- **Body-Größe:** `request.max_body` begrenzt den gelesenen Anfragetext und
  führt bei Überschreitung zu `413`. Sehr große Uploads zusätzlich am
  Webserver begrenzen.
- **Kein TLS im FastCGI-Transport:** TLS endet am Webserver. Der FastCGI-
  Endpunkt muss lokal und zugriffsgeschützt sein.
- **Plattform:** Der JIT und damit die VBX-Ausführung sind auf `amd64`
  beschränkt. Gebaut werden Windows und Linux (amd64).
- **Dokumentation der Beispiele:** Hinweise zur Einrichtung der mitgelieferten
  Konfigurationen stehen in
  [`../beispiele/vbxw-fastcgi/README.md`](../beispiele/vbxw-fastcgi/README.md).

# VBXW – FastCGI: Sicherheits- und Betriebskonzept

Dieses Dokument schließt die offenen Sicherheits- und Betriebsfragen aus
**Auftrag 5a** und ist die verbindliche Vorgabe für die FastCGI-Implementierung
aus **Auftrag 6**. Die Architekturgrundsätze des Masterauftrags bleiben
unverändert: ein gemeinsamer Core mit `Site.Handle` als einzigem dynamischen
Ausführungspfad, keine zweite Seitenverarbeitung, keine native
Webserver-Integration, keine eigenständige Parallelisierungsinfrastruktur
(die Parallelität der Seitenanfragen liegt im gemeinsamen Core über
`request.max_concurrent`) und keine zusätzliche Bibliothek. Der Umsetzungsstand
von Auftrag 6 ist in Abschnitt 8 dokumentiert.

## 1. Vertrauenswürdige HTTPS-Erkennung

### 1.1 Verbindliche Regel

`web.Request.Secure` — und damit `web.Context.Secure`, das `Secure`-Flag von
Session-Cookies und die TLS-Kennzeichnung im Zugriffsprotokoll — ist im
FastCGI-Betrieb **nur dann `true`**, wenn der vorgeschaltete Webserver den
FastCGI-Parameter

```text
HTTPS=on   (oder exakt HTTPS=ON bzw. HTTPS=1)
```

setzt. Jeder andere Wert und ein fehlender Parameter bedeuten `Secure=false`.

Die Regel entspricht exakt dem Verhalten von Go `net/http/fcgi`, das die
Parameter über `net/http/cgi.RequestFromMap` in einen `http.Request` übersetzt
und nur bei `on`, `ON` oder `1` ein `r.TLS` setzt. `vbxw/vbxhtml` übernimmt
davon unverändert `req.Secure = r.TLS != nil`.

Nicht als HTTPS-Nachweis verwendet werden:

- `HTTP_X_FORWARDED_PROTO` oder andere `X-Forwarded-*`-Header,
- `HTTP_HTTPS` (ein Client-Header `HTTPS: on` wird zu `HTTP_HTTPS`, nicht zu
  `HTTPS`),
- `REQUEST_SCHEME` (wird von nginx gesendet, von Go aber nicht ausgewertet),
- `SERVER_PORT`, `HTTP_HOST` oder sonstige Header und Parameter,
- `Forwarded` oder `X-Forwarded-SSL`.

Clientseitig manipulierbare HTTP-Header dürfen also grundsätzlich nicht als
HTTPS-Nachweis dienen. Ein vorgeschalteter Proxy darf `X-Forwarded-Proto` nur
für seine eigenen Zwecke verwenden; VBXW vertraut ausschließlich dem
FastCGI-Parameter `HTTPS`, den der kontrollierte Webserver setzt.

Der Standalone-Betrieb bleibt unverändert: Dort setzt weiterhin der
`net/http`-Server `r.TLS` anhand der tatsächlichen TLS-Verbindung.

### 1.2 Apache

`mod_ssl` setzt in TLS-VirtualHosts `HTTPS=on` in `r->subprocess_env`;
`mod_proxy_fcgi` überträgt diesen Wert als FastCGI-Parameter. Zur Absicherung
wird der Wert im TLS-VirtualHost ausdrücklich erzwungen und im
Klartext-VirtualHost entfernt. Dafür wird `ProxyFCGISetEnvIf` benötigt
(Apache 2.4.26 oder neuer):

```apache
# TLS-VirtualHost
ProxyFCGISetEnvIf true HTTPS "on"

# Klartext-VirtualHost
ProxyFCGISetEnvIf true !HTTPS
```

Die Bedingung `true` ist eine reine Serverbedingung; sie wertet keine
Client-Header aus. Niemals darf `HTTPS` per `SetEnvIf` aus einem Client-Header
wie `X-Forwarded-Proto` abgeleitet werden.

### 1.3 nginx

nginx setzt `$https` nur bei einer TLS-Verbindung auf `on`; bei HTTP ist der
Wert leer. Der Parameter wird ausschließlich aus dieser Servervariable
gesetzt:

```nginx
fastcgi_param HTTPS $https if_not_empty;
```

`if_not_empty` sorgt dafür, dass bei HTTP gar kein `HTTPS`-Parameter gesendet
wird. Die mitgelieferte `fastcgi_params` enthält diese Zeile in aktuellen
nginx-Versionen bereits; sie wird im Beispiel ausdrücklich gesetzt, damit die
Konfiguration nicht von der Distribution abhängt. Client-Header werden von
nginx automatisch als `HTTP_*` übertragen und berühren den Parameter `HTTPS`
nicht.

### 1.4 Auswirkungen auf Cookies und Sessions

- Bei `Secure=true` erhalten neue Session-Cookies (`VBXSID`) und per
  `web.SetCookie(..., {"secure": true})` gesetzte Cookies das Flag `Secure`.
- Bei `Secure=false` werden keine `Secure`-Flags gesetzt.
- Sessions selbst bleiben prozesslokal (In-Memory, wie im Standalone-Betrieb);
  siehe Abschnitt 6 zu Mehrprozessbetrieb.
- Ein falsch konfigurierter Webserver, der `HTTPS=on` auch für Klartext setzt,
  führt zu `Secure`-Cookies über HTTP. Das ist ein Konfigurationsfehler des
  Webservers; die Beispiele in Abschnitt 5 schließen das aus.

## 2. Schutz des FastCGI-Endpunkts

FastCGI Version 1 bietet keine native Authentifizierung und keine
Transportverschlüsselung. Jeder Prozess, der den Endpunkt erreichen kann, kann
beliebige FastCGI-Parameter senden — einschließlich `HTTPS`, `REMOTE_ADDR`,
`HTTP_*` und Request-Bodies. Der Endpunktschutz ist deshalb zwingend Aufgabe
des Betriebssystems beziehungsweise der Container-/Netzwerkkonfiguration.

### 2.1 Vergleich der Betriebswege

| Betriebsweg | Schutz | Bewertung |
|---|---|---|
| Unix Domain Socket | Dateisystemrechte, Eigentümer/Gruppe; keine Netzwerkfreigabe | **Bevorzugt** auf Linux, macOS und (mit Einschränkungen) Windows |
| TCP an Loopback (`127.0.0.1`/`::1`) | Nur lokale Prozesse; kein Netzwerkzugriff von außen | Zulässig, wenn Unix-Socket nicht verfügbar oder nicht praktikabel ist; Standard auf Windows |
| TCP an externe Schnittstelle | Keine Authentifizierung, keine Verschlüsselung | **Nicht zulässig**; wird von VBXW abgelehnt |

Festlegungen:

1. **Unix Domain Socket ist der bevorzugte Betriebsweg**, sofern das
   Betriebssystem ihn unterstützt.
2. **TCP wird ausschließlich an Loopback gebunden** (`127.0.0.0/8` oder `::1`).
   Hostnamen wie `localhost` werden nicht akzeptiert, weil ihre Auflösung von
   der lokalen Hosts-Datei abhängt.
3. **Ein öffentlich erreichbarer FastCGI-Endpunkt ist nicht vorgesehen.**
   `vbxw` lehnt jede nicht-lokale TCP-Bind-Adresse bei der
   Konfigurationsprüfung ab; es gibt keinen Schalter, der dies ohne
   ausdrückliche Sicherheitsentscheidung umgeht. Eine spätere externe Freigabe
   wäre eine eigene Sicherheitsentscheidung (mTLS-Proxy, Unix-Socket-Weiterleitung
   o. Ä.) und nicht Teil dieser Implementierung.
4. Auch ein Loopback- oder Unix-Endpunkt ist nur so sicher wie seine
   Zugriffsrechte: Jeder lokale Prozess mit Zugriff auf Socket oder Port kann
   Anfragen stellen. VBXW muss deshalb unter einem eigenen Benutzer laufen;
   nicht benötigte lokale Benutzer dürfen keinen Zugriff erhalten.

### 2.2 Konfiguration des Endpunkts

In der `config.json` steuert ein optionaler Bereich `fastcgi` den Listener:

```json
{
  "fastcgi": {
    "network": "unix",
    "address": "/run/vbxw/fastcgi.sock",
    "socket_mode": "0600"
  }
}
```

| Feld | Bedeutung | Standard |
|---|---|---|
| `fastcgi.network` | `unix`, `tcp` oder `inherit` | Linux/macOS: `unix`; Windows: `tcp` |
| `fastcgi.address` | Socket-Pfad (relativ zur `config.json` möglich) bzw. `host:port`; bei `inherit` leer | Unix: `vbxw-fcgi.sock`; Windows: `127.0.0.1:9000` |
| `fastcgi.socket_mode` | Dateirechte eines selbst angelegten Unix-Sockets (Oktalwert) | `0600` |

Regeln:

- `unix`: Der Socket wird mit `socket_mode` angelegt. Zulässig sind
  Oktalwerte, die dem Eigentümer Lesen und Schreiben erlauben, keine
  Ausführungsrechte und keine Rechte für „andere“ (`o`) enthalten; üblich sind
  `0600` und `0660`. Standard `0600` erlaubt nur dem VBXW-Benutzer Zugriff.
  Für einen Webserver unter anderem Benutzer muss der Betreiber bewusst eine
  gemeinsame Gruppe konfigurieren und `0660` (oder eine passende ACL) setzen
  (siehe unten).
- `tcp`: Die Adresse muss eine Loopback-IP mit Port `1` bis `65535` sein.
  `0.0.0.0`, `::`, LAN-Adressen usw. werden abgelehnt.
- `inherit`: VBXW übernimmt einen bereits geöffneten Listener von `stdin`
  (`net.FileListener(os.Stdin)`) — für Apache `fcgistarter` und
  systemd-Socket-Aktivierung mit `StandardInput=socket`. In diesem Fall legt
  der übergebende Dienst die Rechte fest. `vbxw-fcgi` verwendet `inherit`
  außerdem weiterhin dann, wenn eine alte Konfigurationsdatei noch keinen
  Bereich `fastcgi` enthält; ein vorhandener Bereich hat Vorrang.
- Eine bereits belegte Adresse führt zu einem Startfehler mit klarer Meldung.
- Der SSRF-Schutz `security.ssrf` gilt auch im FastCGI-Betrieb unverändert:
  Standalone und FastCGI verwenden dieselbe VBXW-Instanz (`Site`) und
  Konfiguration. Die Startprüfung der Allowlist wird beim Start protokolliert;
  blockierte Zugriffe liefern `403`, Verbindungsfehler `502` und Timeouts
  `504`.
- Die Begrenzung ausgehender HTTP-Antworten (`security.net.max_response_size`
  und `security.net.max_download_size`) gilt im FastCGI-Betrieb ebenso, weil
  Antworten über dieselbe `Site` und denselben Ausführungskontext verarbeitet
  werden.
  Ein vorhandener Socket-Pfad wird nur dann als verwaister Socket entfernt,
  wenn er tatsächlich ein Socket ist und keine Verbindung annimmt; eine
  vorhandene Datei eines anderen Typs wird nicht gelöscht.
- Beim Beenden wird ein selbst angelegter Unix-Socket entfernt.

### 2.3 Linux

- Empfohlen: eigener Systembenutzer `vbxw`, eigener Socket unter
  `/run/vbxw/` (z. B. `/run/vbxw/fastcgi.sock`), `socket_mode: "0600"` und der
  Webserver läuft im selben Benutzerkontext (ungebräuchlich) **oder**
  gemeinsame Gruppe.
- Gemeinsame Gruppe: Benutzer `vbxw` und Webserver-Benutzer (z. B.
  `www-data` oder `nginx`) in eine gemeinsame Gruppe aufnehmen, das
  Socket-Verzeichnis darf nicht für andere beschreibbar sein, und
  `socket_mode: "0660"` setzen. Der Socket selbst muss dann der gemeinsamen
  Gruppe gehören (z. B. über eine passende primäre Gruppe des Dienstbenutzers
  oder eine ACL). Alternativ kann der Betreiber den Socket nach dem Start per
  ACL (`setfacl`) freigeben.
- Socket-Verzeichnis und Socket dürfen nicht im Dokumentenverzeichnis liegen.
- systemd-Option: Socket-Aktivierung mit `SocketMode=0660`,
  `SocketGroup=www-data`, `Accept=no` und einem einzelnen `ListenStream` im
  `.socket`; der Dienst nutzt `StandardInput=socket` und in der `config.json`
  `fastcgi.network: "inherit"` (mit leerem `address`). Dann verwaltet systemd
  Socket-Rechte und Lebensdauer. Beispiel für gemeinsame Gruppe `www-data`
  (Benutzer-/Gruppennamen an die Distribution anpassen):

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

  Aktivierung: `systemctl daemon-reload` und
  `systemctl enable --now vbxw-fastcgi.socket`. Der Dienst wird bei der ersten
  Verbindung über den Socket gestartet; der Webserver benötigt Zugriff auf die
  Gruppe `www-data`. Ohne Socket-Aktivierung kann VBXW den Socket selbst
  anlegen (`network: "unix"`, `address: "/run/vbxw/fastcgi.sock"`,
  `socket_mode: "0660"`); dann muss die Gruppe des Sockets über die primäre
  Gruppe des Dienstbenutzers, ein setgid-Verzeichnis oder eine ACL passen.
- TCP nur, falls kein Unix-Socket möglich ist: `127.0.0.1:9000` oder
  `[::1]:9000`. Firewall-Regeln dürfen diesen Port nicht nach außen
  freigeben.

### 2.4 Windows

- Standard und Empfehlung: `fastcgi.network: "tcp"` mit
  `127.0.0.1:9000` (oder `[::1]:9000`), da Unix-Sockets unter Windows zwar von
  Go unterstützt werden, die Rechte-/ACL-Behandlung und die Webserver-Unterstützung
  aber je nach Apache-/nginx-Build eingeschränkt oder unterschiedlich sind.
- Apache und nginx laufen als Dienste; der FastCGI-Dienst läuft unter einem
  eigenen, möglichst minimal berechtigten Konto. Der Port wird nicht in der
  Windows-Firewall freigegeben und nicht per Port-Forwarding/Reverse-Proxy
  veröffentlicht.
- Unix-Socket unter Windows ist nur mit ausdrücklich geprüfter
  Webserver-Unterstützung und geprüften Dateisystem-ACLs zu verwenden.
- Der FastCGI-Betrieb kann über `vbxw -config <datei> -mode fastcgi` bzw.
  `vbxw-fcgi -config <datei>` gestartet werden. Als Windows-Dienst wird er mit
  `vbxw install -config <datei> -mode fastcgi` registriert; die
  Dienstkommandozeile enthält dann `-config <datei> -mode fastcgi` und der
  Prozess meldet den Dienstlebenszyklus an den SCM. Alternativ kann die
  Dienstdefinition mit `sc.exe create` und denselben Argumenten angelegt
  werden. `vbxw-fcgi` ist als Vordergrundprogramm vorgesehen. Der Dienst läuft
  unter einem eigenen, minimal berechtigten Konto; der Loopback-Port wird
  nicht in der Windows-Firewall freigegeben.

### 2.5 Docker

- **Kein Veröffentlichen des FastCGI-Ports** über `ports:`; keine `0.0.0.0`-
  Bindung. Der Endpunkt bleibt im Container-Namensraum.
- Variante 1 (empfohlen, getrennter nginx-Container): gemeinsames
  Docker-Volume für ein Socket-Verzeichnis, z. B.
  `/run/vbxw/fastcgi.sock`. Beide Container benötigen passende `uid`/`gid`
  bzw. eine gemeinsame Gruppe und `socket_mode: "0660"`. Der Socket liegt
  nicht im Web-Volume. `VBXW_FASTCGI_NETWORK=unix`,
  `VBXW_FASTCGI_ADDRESS=/run/vbxw/fastcgi.sock`.
- Variante 2 (nginx und VBXW im selben Container/Pod-Netzwerk): TCP an
  Loopback ist innerhalb desselben Netzwerk-Namensraums erreichbar;
  `127.0.0.1:9000` ist dann zulässig. In getrennten Compose-Containern ist
  Loopback **nicht** erreichbar; dort ist die Socket-Variante zu verwenden.
- Container-Umgebungsvariablen: `VBXW_FASTCGI_NETWORK`,
  `VBXW_FASTCGI_ADDRESS`, `VBXW_FASTCGI_SOCKET_MODE`. Sie werden nur bei
  `VBXW_CONTAINER=1` ausgewertet.
- Der Containerprozess läuft weiterhin unprivilegiert; das Image enthält
  `vbxw` und `vbxw-fcgi`. Der Standard-Entrypoint bleibt der
  Standalone-Server `vbxw`; für FastCGI wird der Start ausdrücklich umgestellt,
  z. B. `command: ["/usr/local/bin/vbxw", "-mode", "fastcgi"]` oder
  `entrypoint: ["/usr/local/bin/vbxw-fcgi"]`. Das vorhandene
  Standalone-Compose bleibt unverändert.
- Der Container-Standardsocket `/var/lib/vbxw/fastcgi.sock` liegt im
  beschreibbaren Daten-Volume `/var/lib/vbxw`. Für ein gemeinsames
  Socket-Volume mit nginx empfiehlt sich ein eigener Pfad wie
  `/run/vbxw/fastcgi.sock`; das Image legt `/run/vbxw` bereits mit dem
  Eigentümer `vbxw` an. Das Verzeichnis wird in beiden Containern gemountet,
  dazu `VBXW_FASTCGI_ADDRESS=/run/vbxw/fastcgi.sock`,
  `VBXW_FASTCGI_SOCKET_MODE=0660` und passende `uid`/`gid` beziehungsweise
  eine gemeinsame Gruppe. Ein `read_only`-Container benötigt für dieses
  Verzeichnis ein beschreibbares Volume.

## 3. Shutdown und laufende Requests

`fcgi.Serve` bietet keine eigene Shutdown-API. `vbxw/fastcgi.Serve` kapselt den
Listener deshalb in einer verwalteten Hülle (`trackedListener`/`trackedConn`).

Ablauf beim Beenden (Signal `SIGINT`/`SIGTERM` oder Abbruch des Kontexts):

1. **Annahme stoppen:** Der Listener wird geschlossen. Es werden keine neuen
   Verbindungen mehr angenommen. Bereits bestehende Verbindungen lehnen neue
   Anfragen mit `503 Service Unavailable` ab.
2. **Laufende Anfragen erfassen:** Jeder Handler-Aufruf wird gezählt. Laufende
   Anfragen dürfen innerhalb der konfigurierten Frist `shutdown.timeout`
   abschließen.
3. **Fristablauf:** Läuft nach Ablauf der Frist noch eine Anfrage, werden alle
   Verbindungen geschlossen und `Serve` liefert `context.DeadlineExceeded`
   (Exit-Code 1). Die Parallelität der VM-Ausführung über
   `request.max_concurrent` bleibt unverändert; durch das Schließen werden
   keine neuen Handler gestartet.
4. **Keine aktiven Anfragen mehr:** Sobald alle Handler beendet sind, werden
   verbliebene Leerlauf-/Keep-Alive-Verbindungen nach einem kurzen
   Auslaufintervall von 100 ms geschlossen und `Serve` liefert `nil`
   (Exit-Code 0). Das Auslaufintervall stellt sicher, dass die letzte
   FastCGI-Antwort samt `END_REQUEST` noch vollständig übertragen werden kann.
   Keep-Alive-Verbindungen des Webservers (z. B. `fastcgi_keep_conn on` bei
   nginx oder wiederverwendete Verbindungen bei Apache) führen damit nicht mehr
   zu einem künstlichen Timeout.
5. **Ressourcen:** Listener und selbst angelegte Unix-Sockets werden
   freigegeben. Ein Fehler von `fcgi.Serve` beim Schließen des Listeners nach
   Beginn des Shutdowns gilt nicht als Fehler.

Ein Verbindungsabbruch des Webservers beendet nur die betroffene Verbindung;
bereits laufende Handler werden nicht abgebrochen und laufen bis zu ihrem
Ende oder bis zum Shutdown-Timeout weiter. Ein Panikschutz (`vbxw.Recover`)
und das Zugriffsprotokoll (`vbxw.LogRequests`) umschließen auch im
FastCGI-Pfad den Handler, wie im Standalone-Betrieb.

## 4. FastCGI-Parameter und Zuordnung zu `web.Request`

Die Übersetzung erfolgt unverändert durch Go `net/http/fcgi` und
`net/http/cgi.RequestFromMap`; `vbxw/vbxhtml` übernimmt den
`http.Request` wie im Standalone-Betrieb. Die tatsächlich geltende Zuordnung:

| FastCGI-Parameter | Pflicht? | Zuordnung in `web.Request` / Verhalten |
|---|---|---|
| `REQUEST_METHOD` | ja | `Method`. Fehlt er, liefert `RequestFromMap` einen Fehler; `net/http/fcgi` antwortet mit `500` und schreibt die Ursache nach STDERR. |
| `SERVER_PROTOCOL` | ja | `Proto`. Muss ein gültiger HTTP-Versionsstring sein (`HTTP/1.0`, `HTTP/1.1`, `HTTP/2.0` usw.); fehlt oder ungültig → `500`. |
| `REQUEST_URI` | empfohlen | Bevorzugte Quelle für Pfad und Query (`Path`, `RawQuery`). Der Webserver muss hier den vollständigen Pfad **einschließlich Query-String** senden. |
| `SCRIPT_NAME`, `PATH_INFO`, `QUERY_STRING` | Fallback | Werden nur ausgewertet, wenn `REQUEST_URI` fehlt oder leer ist: Pfad = `SCRIPT_NAME` + `PATH_INFO`, Query = `QUERY_STRING`. Widersprüchliche Angaben zu `REQUEST_URI` werden ignoriert; `REQUEST_URI` hat Vorrang. |
| `SCRIPT_FILENAME` | optional | Wird nicht in `web.Request` übernommen; VBXW löst den Pfad anhand von `server.root` und `Path` selbst auf. |
| `CONTENT_TYPE` | optional | Header `Content-Type`. Fehlt er, bleibt der Header leer. |
| `CONTENT_LENGTH` | optional | `Content-Length` des Requests und Begrenzung des Bodys; ein ungültiger Wert führt zu `500`. Der Body wird über STDIN gelesen. |
| Body (`FCGI_STDIN`) | optional | `web.Request.Body`. Das Limit `request.max_body` wird bereits beim Lesen eingehalten; Überschreitung ergibt `413` (`Anfragetext zu groß`). |
| `HTTP_HOST` | empfohlen | `Host`; wird außerdem zur Bildung der Request-URL verwendet. Fehlt er, bleibt `Host` leer. |
| `HTTP_*` | optional | Header ohne `HTTP_`-Präfix, Unterstriche werden zu Bindestrichen (`HTTP_X_TEST` → `X-Test`). `HTTP_HOST` wird gesondert behandelt. Clients können nur Header setzen, keine vertrauenswürdigen Parameter. |
| `HTTP_COOKIE` | optional | Header `Cookie`; die Cookies werden in `web.Request.Cookies` geparst. |
| `REMOTE_ADDR` | optional | Zusammen mit `REMOTE_PORT` zu `RemoteAddr`; `RemoteIP` ist die Adresse ohne Port. Fehlt `REMOTE_ADDR`, bleibt `RemoteIP` leer. |
| `REMOTE_PORT` | optional | Portteil von `RemoteAddr`; fehlt oder ungültig → `0`. |
| `HTTPS` | optional | Nur exakt `on`, `ON` oder `1` setzt `Secure=true`; alles andere oder fehlend bedeutet `Secure=false`. |
| `SERVER_NAME`, `SERVER_PORT` | optional | Werden nicht in `web.Request` übernommen. |

Regeln für fehlende, ungültige und doppelte Angaben:

- Fehlende optionale Parameter führen zu sicheren Standardwerten (`Secure=false`,
  leerer Host/Remote/Body usw.).
- Fehlende Pflichtparameter (`REQUEST_METHOD`, `SERVER_PROTOCOL`) oder
  ungültige `CONTENT_LENGTH`/URL-Angaben führen zu `500` durch die
  Standardbibliothek; der Prozess bleibt für weitere Anfragen verfügbar.
- `REQUEST_URI` hat Vorrang vor `SCRIPT_NAME`/`PATH_INFO`/`QUERY_STRING`.
- `HTTP_HOST` hat Vorrang vor `SERVER_NAME` für den Host; `SERVER_NAME` und
  `SERVER_PORT` werden nicht als Ersatz verwendet.
- `HTTP_*`-Header werden niemals in vertrauenswürdige Parameter zurückgeführt.
  Insbesondere `HTTPS` ist ausschließlich der FastCGI-Parameter; `HTTP_HTTPS`,
  `HTTP_X_FORWARDED_PROTO` und `REQUEST_SCHEME` bleiben wirkungslos.
- FastCGI-Parameter werden von Go in einer Map gespeichert; bei doppelt
  gesendeten Schlüsseln gewinnt der zuletzt gelesene Wert. Webserver sollten
  jeden Schlüssel genau einmal senden.
- Die Parameter `HTTPS`, `REMOTE_ADDR` usw. sind nur so vertrauenswürdig wie der
  Endpunkt (Abschnitt 2).

## 5. Sichere Konfigurationsbeispiele

Die Beispiele gehen von einem gemeinsamen Dokumentenverzeichnis
`/var/www/vbxw` aus und leiten ausschließlich `.html`- und `.htm`-Anfragen an
VBXW weiter; alle übrigen Dateien liefern die Webserver statisch aus. Der
VBXW-Prozess verwendet dieselbe `server.root`. Unix-Socket-Pfad und Rechte
müssen zur `config.json` und den Benutzern/Gruppen passen.

Fertige, direkt nutzbare Beispieldateien für lokale Tests (Apache- und
nginx-Konfiguration, `config.json` mit Loopback-TCP und Unix-Socket-Variante,
Beispielseiten sowie ein Docker-Compose-Beispiel mit nginx) liegen im
Verzeichnis `beispiele/vbxw-fastcgi/`.

### 5.1 Apache (2.4.26 oder neuer)

Benötigte Module: `mod_ssl` (für TLS), `mod_proxy` und `mod_proxy_fcgi`.
`mod_proxy_fcgi` benötigt zwingend `mod_proxy`.

```apache
# Beispielpfad: /etc/apache2/sites-available/vbxw.conf
# Ersetzen: Servername, Zertifikatspfade, Benutzer/Gruppen, Socket-Pfad.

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

- Apache setzt mit `mod_ssl` bereits `HTTPS=on` im TLS-Vhost; die explizite
  Zeile schützt zusätzlich vor Fehlkonfigurationen. `ProxyFCGISetEnvIf`
  erfordert Apache 2.4.26 oder neuer.
- `SetHandler` mit `proxy:unix:...|fcgi://localhost/` übergibt `REQUEST_URI`
  einschließlich Query-String; VBXW benötigt keine Anpassung von
  `SCRIPT_FILENAME`.
- TCP-Variante statt Unix-Socket (nur Loopback):
  `SetHandler "proxy:fcgi://127.0.0.1:9000/"` in beiden `FilesMatch`-Blöcken.
- Der Socket liegt außerhalb des `DocumentRoot` und erhält `socket_mode: "0600"`
  oder `"0660"` mit gemeinsamer Gruppe. Ein Socket im Webroot ist unzulässig.
- `ProxyPass`/`ProxyPassMatch` werden nicht benötigt; die `FilesMatch`-Lösung
  verhindert, dass statische Dateien durch den Proxy laufen.

### 5.2 nginx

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
- `include fastcgi_params` liefert die CGI-Standardparameter
  (`REQUEST_METHOD`, `QUERY_STRING`, `REQUEST_URI`, `SCRIPT_NAME`,
  `SERVER_PROTOCOL`, `CONTENT_TYPE`, `CONTENT_LENGTH` usw.). Client-Header
  werden von nginx automatisch als `HTTP_*` übertragen. Die Datei darf
  `HTTPS` nicht aus Client-Headern ableiten; die obige Zeile setzt es
  ausschließlich aus `$https`.
- `fastcgi_keep_conn` bleibt standardmäßig aus; bei `on` werden
  Keep-Alive-Verbindungen beim Shutdown nach Abschluss der Anfragen sauber
  geschlossen (Abschnitt 3).
- Wie bei Apache liegt der Socket außerhalb des Webroots; Zugriff über
  `socket_mode` und Gruppe/ACL regeln.

## 6. Verbleibende Einschränkungen und Betriebshinweise

- **Sessions sind prozesslokal.** Mehrere VBXW-Prozesse hinter demselben
  Webserver teilen keine Sessions. Zulässig ist daher ein Prozess (wie in den
  Beispielen) oder ein Betrieb mit klebenden Verbindungen (Sticky Sessions)
  je Prozess. Eine Änderung des Session-Stores ist nicht Bestandteil dieser
  Ausbaustufe.
- **Parallelität:** Die VBX-Ausführung läuft bis zur Grenze
  `request.max_concurrent` parallel; parallele FastCGI-Verbindungen und
  Multiplexing führen nicht zusätzlich zu serialisierter Ausführung.
- **Keine FastCGI-Authentifizierung:** Der Schutz beruht vollständig auf
  Endpunktrechten (Unix-Socket-Rechte, Loopback, Container-Isolation).
- **Body-Größe:** `request.max_body` begrenzt den gelesenen Body und führt zu
  `413`; Go `net/http/fcgi` verwirft zusätzlich überschüssige STDIN-Daten bis
  zu 100 MiB, um Verbindungsabbrüche zu vermeiden. Sehr große Uploads sollten
  am Webserver begrenzt werden.
- **Kein TLS im FastCGI-Transport:** TLS endet am Webserver; die Übergabe
  zwischen Webserver und VBXW muss über den geschützten lokalen Endpunkt
  erfolgen.
- **Plattform:** FastCGI setzt die amd64-JIT-Unterstützung von VBX voraus;
  Windows/Linux werden gebaut, macOS bleibt wie beim Standalone-Betrieb durch
  die fehlenden `darwin`-Implementierungen in `stdlib` eingeschränkt.

## 7. Umsetzungsvorgaben für Auftrag 6

Aus diesem Konzept folgen für die Implementierung:

1. **Transport:** `vbxw/fastcgi.Serve(ctx, listener, handler, grace)` auf Basis
   von `net/http/fcgi` mit `FCGI_RESPONDER`; Request-/Response-Übersetzung
   ausschließlich über `Site.ServeHTTP`/`Site.Handle`.
2. **Middleware:** FastCGI-Handler mit `vbxw.Recover` und
   `vbxw.LogRequests` umschließen, wie im Standalone-Betrieb.
3. **Listener:** `vbxw/fastcgi.Listen` für `unix`/`tcp`/`inherit`,
   Loopback-Prüfung, `socket_mode`, saubere Fehler bei belegten Adressen,
   Entfernen verwaister Sockets und Aufräumen beim Beenden.
4. **Konfiguration:** Bereich `fastcgi` in `configfile` mit den oben
   festgelegten Feldern, sicheren Standardwerten, relativer Pfadauflösung für
   Unix-Sockets und Container-Umgebungsvariablen.
5. **CLI:** `vbxw -mode fastcgi` als zusätzlicher Betriebsmodus; das
   bestehende `vbxw-fcgi` bleibt als eigenständiges Startprogramm erhalten und
   nutzt dieselbe gemeinsame Startlogik. Ohne `-mode` bleibt der
   Standalone-Betrieb unverändert.
6. **Shutdown:** Modell aus Abschnitt 3 (Annahme stoppen, laufende Anfragen
   bis `shutdown.timeout`, Leerlaufverbindungen schließen, danach
   `DeadlineExceeded`).
7. **Tests:** HTTPS-Vertrauensregel, Parameterzuordnung/Fallback, Body-Limit,
   ungültige Requests, Status/Header/Cookies, HEAD/leere Antworten,
   Folgeanfragen, parallele Verbindungen, Multiplexing, Shutdown inkl.
   Keep-Alive, Listener-Fehler/Rechte, Konfigurations- und CLI-Prüfungen,
   Middleware/Recover im FastCGI-Pfad.
8. **Dokumentation:** Diese Konzeptdatei, ein FastCGI-Abschnitt in
   `docs/VBXW.md` sowie aktualisierte Kommandozeilen-, Konfigurations- und
   Testbeschreibungen.

## 8. Stand der Umsetzung (Auftrag 6)

Umgesetzt am 2026-12-21:

- **Transport:** `vbxw/fastcgi` nutzt `net/http/fcgi.Serve`
  (`FCGI_RESPONDER`). Der HTTP-Transporthandler delegiert unverändert an
  `Site.ServeHTTP` und damit an `Site.Handle`; es gibt keine zweite
  Seitenverarbeitung. (Seit 2026-12-23 läuft die VBX-Ausführung im gemeinsamen
  Core parallel bis `request.max_concurrent`; siehe `docs/VBXW.md`.)
- **Request/Response:** Die Übersetzung erfolgt über Go `net/http/fcgi` und
  `cgi.RequestFromMap`; Status, Header, mehrere `Set-Cookie`-Werte,
  Content-Type, Body, leere Antworten, `HEAD` und Fehlerantworten entsprechen
  dem Standalone-Verhalten. Body-Limits greifen beim Lesen (`413`).
- **Listener/Prozess:** `vbxw/fastcgi.Listen` unterstützt `unix` und `tcp`
  (nur Loopback), `Inherited` übernimmt `stdin` für `inherit`. Unsichere
  Socket-Rechte, fremde Dateien und belegte Adressen werden abgelehnt;
  verwaiste Sockets werden entfernt, selbst angelegte Sockets beim Beenden
  aufgeräumt.
- **Konfiguration:** `vbxw/configfile` ergänzt den optionalen Bereich
  `fastcgi` (`network`, `address`, `socket_mode`) mit sicheren
  plattformabhängigen Standards und relativer Pfadauflösung. Im
  Containerbetrieb kommen `VBXW_FASTCGI_NETWORK`,
  `VBXW_FASTCGI_ADDRESS` und `VBXW_FASTCGI_SOCKET_MODE` hinzu.
- **CLI:** `vbxw -mode fastcgi` ist ein zusätzlicher Startmodus; ohne `-mode`
  bleibt der Standalone-Betrieb unverändert. `vbxw install -mode fastcgi`
  registriert den FastCGI-Dienst nativ unter Windows und Linux (ExecStart
  `<vbxw> -config <pfad> -mode fastcgi`). `vbxw-fcgi` nutzt dieselbe
  gemeinsame Startlogik und übernimmt bei alten nativen Konfigurationen ohne
  `fastcgi`-Bereich weiterhin `stdin` (`inherit`).
- **Middleware/Shutdown:** `vbxwapp.FastCGIHandler` umschließt den Handler mit
  `vbxw.Recover` und `vbxw.LogRequests`. `fastcgi.Serve` stoppt die Annahme,
  beantwortet neue Anfragen auf bestehenden Verbindungen mit `503`, lässt
  laufende Handler bis `shutdown.timeout` abschließen, schließt danach
  Keep-Alive-/Leerlaufverbindungen nach einem Auslaufintervall von 100 ms und
  liefert `nil`; bei Fristablauf werden die Verbindungen geschlossen und
  `context.DeadlineExceeded` geliefert.
- **Tests:** Neue Tests decken HTTPS-Vertrauensregel inklusive wirkungsloser
  Client-Header, Parameterzuordnung, `REQUEST_URI`-Vorrang und Fallback,
  ungültige Requests, Body-Limit, Seitenattribute, Multipart, `HEAD`,
  Status/Header/Cookies, Folgeanfragen, parallele Verbindungen, Multiplexing,
  Listener-Fehler/Rechte, `inherit`, `Recover`/Logging, Unix-Socket-Ende-zu-Ende
  sowie Shutdown inklusive Keep-Alive und `503` ab. Die vollständige Go-Suite,
  `go vet` und Linux-amd64-Cross-Builds von `vbxw` und `vbxw-fcgi` sind grün.
- **Dokumentation:** `docs/VBXW.md` beschreibt FastCGI-Betrieb, CLI,
  Konfiguration, Apache-/nginx-Kernkonfiguration, Windows/Linux/Docker,
  Sessions, Tests und offene Punkte; `Dockerfile` baut nun `vbxw` und
  `vbxw-fcgi`.

Praxisprüfung am 2026-12-22 (Windows, Loopback-TCP): Die Beispiele in
`beispiele/vbxw-fastcgi/` wurden mit echtem nginx 1.28.3 und Apache 2.4.72
(Apache Lounge, Win64) getestet. Aufrufe von `/index.html?name=Ada`, `/`
(Indexauflösung), `/ohne-vbx.html`, statischem `/style.css`, einer fehlenden
Seite (`404`) und `HEAD` lieferten jeweils die erwartete Antwort; VBXW hat die
`.html`-Seiten verarbeitet und die VBX-Ausgabe geliefert, während der Webserver
das Stylesheet direkt auslieferte.

Voraussetzungen und offene Punkte für den produktiven Einsatz:

- Ein automatisierter Integrationstest mit realem Apache/nginx sowie ein
  Docker-Praxistest mit getrenntem Socket-Volume stehen aus; die vorhandenen
  Tests prüfen den FastCGI-Transport mit Go-Mitteln. Unter Linux sind der
  Unix-Socket-Betrieb und TLS mit realen Webservern noch nicht praktisch
  geprüft.
- `vbxw install` ohne `-mode` richtet weiterhin den Standalone-Betrieb ein;
  FastCGI-Dienste werden mit `vbxw install -mode fastcgi` registriert (unter
  Linux z. B. zusätzlich mit den systemd-Socket-Beispielen oben).
- Sessions bleiben prozesslokal; Mehrprozessbetrieb erfordert Sticky Sessions
  oder einen späteren gemeinsamen Session-Store.
- Es gibt keine FastCGI-Authentifizierung und keinen öffentlichen Endpunkt;
  der Schutz muss über Unix-Socket-Rechte, Loopback und Container-Isolation
  sichergestellt werden.
- Die VM-Ausführung läuft parallel bis `request.max_concurrent` (amd64-JIT);
  macOS ist weiterhin durch die fehlenden `darwin`-Implementierungen in
  `stdlib` eingeschränkt.
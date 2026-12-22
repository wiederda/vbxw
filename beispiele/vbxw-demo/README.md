# VBXW-Demo: HTML-Seiten mit eingebettetem VBX-Code

Kleines, vollständiges Beispiel für den eigenständigen Webserver `vbxw`. Die
Seiten liegen als normale HTML-Dateien im Dokumentenverzeichnis und enthalten
`<vbx>`-Blöcke, die serverseitig ausgeführt werden.

Grundlage:

- [`docs/VBXW.md`](../../docs/VBXW.md) – Aufbau, Betrieb und Konfiguration
- [`md/web.md`](../../md/web.md) – Referenz der `web.*`-Funktionen

## Dateien

| Datei | Zweck |
|---|---|
| `config.json` | Serverkonfiguration: lokaler Port `9080`, Dokumentenverzeichnis `./www` |
| `www/index.html` | Startseite mit Query-Parameter, Formularelement und Serverzeit |
| `www/besuch.html` | Besuchszähler in einer Session |
| `www/fragment.html` | Teilaktualisierung eines markierten Bereichs per JavaScript |
| `www/kontakt.html` | Formular mit CSRF-Schutz, Validierung, Fehlermeldungen und Redirect |
| `www/danke.html` | Bestätigungsseite, liest den Namen aus der Session |
| `www/partials/header.html` | gemeinsamer Seitenkopf, per `vbx:include` eingebunden |
| `www/partials/footer.html` | gemeinsame Fußzeile |
| `www/css/style.css` | statisch ausgeliefertes Stylesheet |

## Starten

Aus dem Repository-Stamm:

```bash
go run ./cmd/vbxw -config beispiele/vbxw-demo/config.json
```

Danach im Browser öffnen:

```text
http://127.0.0.1:9080/
```

Alternativ vorher bauen:

```bash
go build -o vbxw.exe ./cmd/vbxw
vbxw.exe -config beispiele\vbxw-demo\config.json
```

Ein kompiliertes `.vbb`-Programm ist für VBXW nicht erforderlich. Seiten werden
beim ersten Zugriff übersetzt, zwischengespeichert und bei einer Änderung der
Seite oder eines eingebundenen Partials neu übersetzt. Ein Serverneustart nach
dem Bearbeiten einer Seite ist deshalb nicht nötig.

## Was das Beispiel zeigt

- **HTML und VBX gemischt:** Das HTML außerhalb der Blöcke bleibt unverändert;
  nur die Ausgabe der `<vbx>`-Blöcke ersetzt den jeweiligen Block.
- **Gemeinsame Variablen:** `index.html` liest den Query-Parameter einmal ein
  und verwendet ihn in mehreren Blöcken.
- **Formularelemente:** `web.TextBox`, `web.Input` und `web.TextArea` erzeugen
  die Eingabefelder und übernehmen nach einem POST automatisch die
  eingegebenen Werte.
- **Validierung:** `web.Validate` prüft Pflichtfelder, Mindestlängen und
  E-Mail-Adressen. Fehlermeldungen werden escaped ausgegeben.
- **Sessions:** `besuch.html` zählt Besuche in einer Session;
  `kontakt.html` speichert den Namen für `danke.html`.
- **CSRF-Schutz:** `kontakt.html` bindet mit `web.CSRFField()` ein
  sessiongebundenes Token ein. Bei aktiviertem `request.csrf` lehnt VBXW
  POST-Anfragen ohne gültiges Token zentral mit `403` ab.
- **Weiterleitung:** Nach erfolgreichem POST leitet `web.Redirect` mit Status
  `303` auf die Bestätigungsseite um.
- **Partials:** Seitenkopf und Fußzeile liegen in `www/partials/` und werden
  mit `<!-- vbx:include partials/header.html -->` eingebunden.
- **Fragmente und AJAX:** `fragment.html` lädt nur den Bereich `zeit` über
  `?vbx-fragment=zeit` neu.
- **Statische Dateien:** CSS wird unverändert ausgeliefert.

## CSRF-Schutz

Die Demo hat `request.csrf` in `config.json` aktiviert. VBXW prüft bei `POST`,
`PUT`, `PATCH` und `DELETE` zentral vor der Ausführung der Seite einen
CSRF-Token. `GET`, `HEAD` und `OPTIONS` benötigen keinen Token.

- Das Token ist an die Session gebunden und wird serverseitig geprüft.
- Formulare geben es mit `web.Write(web.CSRFField())` als verstecktes Feld
  `_csrf` aus. Eine eigene Token-Verwaltung im VBX-Code ist nicht nötig.
- Für AJAX kann derselbe Token im Header `X-CSRF-Token` gesendet werden.
- Tokens werden nicht aus Query-Parametern akzeptiert.
- Fehlt der Token oder ist er ungültig, antwortet VBXW mit `403`; die Seite
  wird nicht ausgeführt und Session-Daten bleiben unverändert.
- Ohne `web.CSRFField()` im Formular wird der POST abgelehnt. Das GET-Formular
  auf `index.html` benötigt keinen Token.

```html
<form method="post" action="/kontakt.html">
    <vbx>web.Write(web.CSRFField())</vbx>
    ...
</form>
```

`request.csrf` in `config.json`: `true` aktiviert den Schutz, `false`
deaktiviert ihn und stellt das bisherige Verhalten wieder her.

## Anpassen

- **Port oder Bind-Adresse:** in `config.json` unter `server.port` und
  `server.address` ändern. Für Zugriff aus dem Netz `0.0.0.0` verwenden; für
  TLS `server.tls` aktivieren.
- **Dokumentenverzeichnis:** `server.root` ist relativ zur
  `config.json` angegeben und kann auf ein anderes Verzeichnis zeigen.
- **Eigene Seiten:** weitere `.html`- oder `.htm`-Dateien in `www/` anlegen.
  Das Modul `web` steht immer bereit; weitere Module werden mit `#use`
  eingebunden, zum Beispiel `#use date` oder `#use math`.
- **Sicherheit:** Der VBX-Code einer Seite läuft mit den Rechten des
  Serverprozesses und darf die Standardmodule (etwa `file.*`) verwenden.
  Seiten sind deshalb vertrauenswürdiger Anwendungscode, kein fremder Inhalt.

## Kurzer Funktionstest

```bash
# 1. Formular laden, Session-Cookie und CSRF-Token speichern
curl -sS -c cookies.txt http://127.0.0.1:9080/kontakt.html -o kontakt.html
TOKEN=$(grep -o 'name="_csrf" value="[0-9a-f]*"' kontakt.html | sed 's/.*value="//; s/"$//')

# 2. POST mit Cookie und gültigem Token
curl -i -b cookies.txt -X POST http://127.0.0.1:9080/kontakt.html \
  --data-urlencode "_csrf=$TOKEN" \
  --data-urlencode "name=Ada" \
  --data-urlencode "email=ada@example.org" \
  --data-urlencode "text=Hallo aus dem Beispiel."

# 3. POST mit Cookie, aber ohne Token: muss 403 liefern
curl -i -b cookies.txt -X POST http://127.0.0.1:9080/kontakt.html \
  --data-urlencode "name=Ada" \
  --data-urlencode "email=ada@example.org" \
  --data-urlencode "text=Hallo aus dem Beispiel."
```

Der gültige POST antwortet mit `303` und `Location: /danke.html`. Der POST ohne
Token antwortet mit `403`; die Seite und die Formularvalidierung werden dabei
nicht ausgeführt.

# VBXW-Testskripte

Kleine HTML-Seiten zum Ausprobieren von VBXW und dem `<vbx>`-Seitenmodell.
Die Seiten zeigen Anfragewerte, HTML-Escaping, Formularvalidierung,
CSRF-Schutz und Sessions.

## Start

Aus dem Repository-Stamm:

```bash
go run ./cmd/vbxw -config beispiele/vbxw-testskripte/config.json
```

Danach `http://127.0.0.1:9082/` öffnen. Die Seiten werden beim ersten Zugriff
übersetzt und bei Dateiänderungen automatisch neu geladen.

## Seiten

- `www/index.html`: Query-Parameter, `web.Html`, HTTP-Methode und Serverzeit.
- `www/formular.html`: POST, CSRF-Feld, Pflichtfeld-/E-Mail-Prüfung und
  Session-Speicherung.
- `www/session.html`: einfacher Besuchszähler pro Session.
- `www/style.css`: Layout für die Beispielseiten.

Die Konfiguration aktiviert CSRF. Das Formularbeispiel gibt deshalb
`web.CSRFField()` aus; `GET`-Anfragen benötigen keinen CSRF-Token.

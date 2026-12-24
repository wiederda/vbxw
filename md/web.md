# 🌐 `web.*` – Webserver-Modul

Das Modul `web` stellt Funktionen für Anfrage, Antwort, Formulare,
Validierung, Sessions, Anmeldung, CSRF-Schutz, Uploads und HTML-Ausgabe
bereit. Es gehört ausschließlich zu VBXW, wird in jeder Seite automatisch
eingebunden und arbeitet auf der laufenden Anfrage. Außerhalb von VBXW
liefern die Funktionen einen Fehlerwert.

```vbx
<!-- kein #use nötig -->
```

## Ablauf

VBXW liefert HTML- und HTM-Seiten aus einem Dokumentenverzeichnis sowie
statische Dateien aus. In Seiten dürfen beliebig viele `<vbx>`-Codeblöcke
stehen; jeder Block wird bei jeder Anfrage serverseitig ausgeführt und seine
Ausgabe ersetzt den Block.

```html
<h1>Hallo</h1>
<vbx>
    web.Write("<p>" & web.Html(web.Query("name", "Welt")) & "</p>")
</vbx>
```

- Variablen und Prozeduren gelten innerhalb einer Seite über alle Blöcke
  hinweg und werden bei jeder Anfrage neu angelegt.
- `web.Write` hängt Text an die HTTP-Antwort an. `Print` schreibt dagegen auf
  die Serverausgabe (Konsole/Protokoll) und ist nicht für Seiteninhalte
  gedacht.
- Jede Anfrage läuft in einer eigenen VM. Bis zur Grenze
  `request.max_concurrent` werden Anfragen parallel ausgeführt; ein langsamer
  Netzaufruf blockiert andere Anfragen nicht.
- Benannte Bereiche einer Seite lassen sich als Fragment anfordern:

```html
<!-- vbx:fragment liste -->
<ul>...</ul>
<!-- /vbx:fragment -->
```

`?vbx-fragment=liste` oder der Header `X-VBX-Fragment: liste` liefert nur
diesen Bereich. Einzelheiten stehen in [`docs/VBXW.md`](../docs/VBXW.md).

## Anfragedaten

### web.Method()
Liefert die HTTP-Methode der laufenden Anfrage, z. B. `"GET"` oder `"POST"`.

### web.Path()
Liefert den angefragten Pfad ohne Query-String.

### web.Url()
Liefert Pfad und Query-String.

### web.Query(name [, default])
Liefert den ersten Wert eines Query-Parameters. `default` wird verwendet, wenn
der Parameter fehlt oder leer ist.

### web.QueryAll()
Liefert alle Query-Parameter als Map (je Name der erste Wert).

### web.Header(name [, default])
Liefert den ersten Wert eines Anfrage-Headers. Der Name wird unabhängig von
der Schreibweise gefunden.

### web.Headers()
Liefert alle Anfrage-Header als Map (je Name der erste Wert).

### web.Body()
Liefert den Anfragetext. Die Größe ist durch `request.max_body` begrenzt
(Standard 1 MiB); größere Anfragen werden mit `413` abgewiesen.

### web.Cookie(name [, default])
Liefert den Wert eines Anfrage-Cookies.

### web.RemoteIP()
Liefert die Adresse des Aufrufers ohne Port.

## Formulardaten

### web.Form(name [, default])
Liefert den ersten Wert eines Formularfelds. Ausgewertet werden Bodies vom
Typ `application/x-www-form-urlencoded`, `multipart/form-data` und bei
GET-Formularen der Query-String. Werte aus dem Anfragetext haben Vorrang.

### web.FormAll()
Liefert alle Formular- und Query-Werte als Map (je Name der erste Wert).

### web.FormValues(name)
Liefert alle Werte eines Formularfelds als Array. Das ist für
Mehrfachauswahlen und Gruppen von Checkboxen erforderlich. Bei GET-Formularen
werden die Query-Parameter ausgewertet; bei POST-Formularen der Body. Der Body
hat Vorrang.

### web.FormAllValues()
Liefert alle Formular- und Query-Werte als Map mit je einem Array aller Werte
eines Felds.

### web.FormBool(name)
Liefert `true`, wenn das Feld einen wahren Wert enthält (`true`, `1`, `yes`,
`on`, `wahr`). Geeignet für Checkboxen.

## Ereignisse und AJAX

### web.Event()
Liefert das angeforderte Ereignis aus dem Header `X-VBX-Event` oder dem
Formular-/Query-Feld `event`. Ohne Ereignis leer.

### web.IsEvent(name)
Prüft, ob das angeforderte Ereignis dem Namen entspricht (unabhängig von der
Schreibweise).

### web.IsAjax()
Meldet eine Hintergrundanfrage. Erkannt werden `X-Requested-With:
XMLHttpRequest`, `X-VBX-Ajax: 1` und `ajax=1`.

## Antwort

### web.SetStatus(code)
Setzt den HTTP-Statuscode der Antwort (100 bis 599). Liefert `true` oder einen
Fehlerwert.

### web.SetHeader(name, value)
Setzt einen Antwort-Header (Name nicht leer). Liefert `true` oder einen
Fehlerwert.

### web.SetContentType(contentType)
Setzt den `Content-Type`-Header. Ohne Aufruf gilt `text/html; charset=utf-8`.

### web.Write(text)
Hängt Text unverändert an den Antwortinhalt an. Der Text wird **nicht**
escaped; dynamische Inhalte über `web.Html` oder `web.Render` ausgeben.
Rückgabe: Anzahl der geschriebenen Bytes.

### web.Redirect(url [, code])
Setzt Statuscode und `Location`-Header. Erlaubt sind `301`, `302` (Standard),
`303`, `307` und `308`; andere Werte werden auf `302` abgebildet. Liefert
`true` oder einen Fehlerwert bei leerem Ziel.

### web.SetCookie(name, value [, options])
Setzt einen Antwort-Cookie. Alle Optionen sind optional; ohne Angabe gelten
die Go-Standardwerte (kein `Path`/`Domain`, `MaxAge=0`, `HttpOnly=false`,
`Secure=false`, kein `SameSite`). `options` ist eine Map mit:

- `path` – Pfad
- `domain` – Domain
- `maxAge` – Lebensdauer in Sekunden (negative Werte löschen den Cookie)
- `httpOnly` – nur für HTTP
- `secure` – setzt das `Secure`-Flag
- `sameSite` – `"lax"`, `"strict"` oder `"none"`

Liefert `true` oder einen Fehlerwert bei ungültigem Namen oder Wert.

### web.DeleteCookie(name [, path])
Setzt einen bereits abgelaufenen Cookie, damit der Browser ihn löscht. `path`
ist standardmäßig `/`. Liefert `true` oder einen Fehlerwert bei ungültigem
Namen.

### web.Html(text)
Ersetzt HTML-Sonderzeichen und Umlaute durch Entities und eignet sich für
dynamische Werte in selbst geschriebenem HTML.

## Formularelemente

Die Elementfunktionen erzeugen fertige HTML-Elemente. Darstellung und
Positionierung bleiben Aufgabe von HTML und CSS; die Elemente können frei in
ein vorhandenes `<form>` eingesetzt werden. Attribute und Werte werden
HTML-escaped.

`options` ist eine Map mit zusätzlichen Attributen. Ein boolescher Wert `true`
erzeugt ein Attribut ohne Wert (etwa `required`), `false` lässt es weg.
`name`, `value`, `type`, `checked` und `selected` werden von den Funktionen
gesetzt. Ungültige Attributnamen und Ereignisattribute wie `onclick` führen zu
einem Fehlerwert.

Ohne `value`, `checked` oder `selected` übernehmen die Funktionen den aktuellen
Formularwert der Anfrage. Nach einem POST zeigt ein Formular daher
automatisch die eingegebenen Werte und Auswahlen erneut an.

### web.TextBox(name [, value [, options]])
Erzeugt ein einzeiliges Eingabefeld (`<input type="text">`).

### web.TextArea(name [, value [, options]])
Erzeugt ein mehrzeiliges Eingabefeld (`<textarea>`). Der Inhalt wird escaped.

### web.Hidden(name [, value [, options]])
Erzeugt ein verstecktes Eingabefeld (`<input type="hidden">`).

### web.Input(type, name [, value [, options]])
Erzeugt ein Eingabefeld eines beliebigen HTML-Typs, etwa `password`, `email`,
`number`, `date`, `file` oder `search`. Der Typ darf nur aus Buchstaben,
Ziffern und Bindestrichen bestehen.

### web.CheckBox(name [, value [, checked [, options]]])
Erzeugt eine Checkbox. Ohne `value` wird `on` verwendet. Ohne `checked` prüft
die Funktion, ob der aktuelle Formularwert dem Wert entspricht.

### web.RadioButton(name, value [, checked [, options]])
Erzeugt einen Radiobutton einer Gruppe. Mehrere Aufrufe mit demselben `name`
bilden die Gruppe.

### web.Button(text [, options])
Erzeugt einen `<button>`. `type` ist standardmäßig `submit` und kann über
`options` geändert werden (`button`, `reset`).

### web.Label(forID, text [, options])
Erzeugt eine Beschriftung, die über `for` auf die `id` eines Elements verweist.

### web.ListBox(name, choices [, selected [, options]])
Erzeugt eine Auswahlliste mit Mehrfachauswahl. Standardmäßig werden `multiple`
und `size="4"` gesetzt; `options` mit `multiple=false` schaltet die
Mehrfachauswahl ab. Die Option `empty` fügt am Anfang einen leeren Eintrag mit
dem angegebenen Text ein.

### web.ComboBox(name, choices [, selected [, options]])
Erzeugt eine Auswahlliste mit einfacher Auswahl.

`choices` ist ein Array aus Strings oder Maps mit `value`, `label` und optional
`disabled`. Wird eine Map übergeben, sind die Schlüssel die Werte und die
Map-Werte die Beschriftungen. `selected` ist ein String oder ein Array; ohne
Angabe werden die aktuellen Formularwerte übernommen.

```vbx
#use array
Dim farben = array.Create()
array.Push(farben, "rot")
array.Push(farben, "blau")
web.Write(web.ListBox("farbe", farben))
```

## Validierung

### web.Validate(name, rules [, label])
Prüft einen Formularwert gegen eine Regelkette und liefert eine Fehlermeldung
oder einen leeren String. Mehrere Regeln werden durch Kommas getrennt.
`label` ist der Anzeigename in der Meldung; ohne Angabe wird der Feldname
verwendet.

Regeln:

- `required` – Feld muss ausgefüllt sein
- `checked` – Feld muss einen wahren Wert haben
- `min=n`, `max=n` – Zahlenbereich
- `minlen=n`, `maxlen=n`, `len=n` – Textlänge in Zeichen
- `email`, `url`, `number`, `integer` – Formatprüfung
- `pattern=regex` – regulärer Ausdruck
- `oneof=a|b|c` – einer der angegebenen Werte
- `same=feld` – muss mit dem anderen Feld übereinstimmen

Optionale leere Felder bestehen Wertprüfungen; mit `required` bzw. `checked`
lässt sich eine Pflichtangabe erzwingen. Bei Mehrfachwerten werden alle nicht
leeren Werte geprüft. Rückgabe: `StrVal` (leer bei gültigem Wert) oder
Fehlerwert bei ungültiger Regel.

### web.ValidateAll(rules [, labels])
Prüft mehrere Felder. `rules` ist eine Map von Feldname zu Regelkette,
`labels` optional eine Map von Feldname zu Anzeigename. Rückgabe ist eine Map
mit einer Meldung je ungültigem Feld; gültige Felder fehlen.

```vbx
#use map
Dim regeln = map.Create()
map.Set(regeln, "email", "required,email")
map.Set(regeln, "name", "required,minlen=2")
Dim fehler = web.ValidateAll(regeln)
If map.Count(fehler) > 0 Then
    web.Write("<p>" & web.Html(map.Get(fehler, "email")) & "</p>")
End If
```

## Sessions

### web.SessionStart()
Startet eine Session, falls noch keine besteht, und setzt das Session-Cookie
(`VBXSID`, `HttpOnly`, `SameSite=Lax`). Liefert die Session-ID.

### web.SessionID()
Liefert die ID der laufenden Session, ohne eine neue anzulegen. Ohne Session
leer.

### web.SessionGet(key [, default])
Liefert einen Session-Wert. Ohne Session oder ohne gespeicherten Wert gilt
`default`.

### web.SessionSet(key, value)
Speichert einen Session-Wert. Startet bei Bedarf eine Session und setzt das
Cookie. Liefert `true` oder einen Fehlerwert.

### web.SessionDelete(key)
Entfernt einen Session-Wert. Liefert `true`.

### web.SessionClear()
Entfernt alle Werte der Session, behält aber die ID. Liefert `true`.

### web.SessionDestroy()
Verwirft die Session serverseitig und löscht das Cookie im Browser. Liefert
`true`.

### web.SessionRegenerate()
Vergibt eine neue Session-ID und behält die bisherigen Werte. Das schützt vor
Session-Fixation. Liefert die neue ID oder einen Fehlerwert.

### Sessions im Betrieb

Sessions liegen nur im Arbeitsspeicher des Prozesses und werden nicht auf die
Festplatte geschrieben. Die Lebensdauer beträgt standardmäßig 30 Minuten
(`session.timeout`) und verlängert sich bei jedem Zugriff. Es werden höchstens
4096 Sessions gehalten; ist die Grenze erreicht, wird die am längsten
unbenutzte Session verdrängt. Ohne Session-Nutzung entstehen keine Cookies.
Mehrere VBXW-Prozesse teilen keine Sessions.

## Anmeldung

Die Anmeldehelfer verwalten eine Benutzerkennzeichnung in der Session und eine
sichere Session-ID. Berechtigungen und Passwortprüfung bleiben Aufgabe der
Seite.

### web.Login(user)
Meldet `user` an, startet bei Bedarf eine Session und erneuert die Session-ID
(Session-Fixation-Schutz). Der Name darf nicht leer sein. Liefert `true` oder
einen Fehlerwert.

### web.Logout()
Verwirft die Session und löscht das Session-Cookie im Browser. Liefert `true`.

### web.User()
Liefert den angemeldeten Benutzer oder einen leeren String.

### web.IsLoggedIn()
Liefert `true`, wenn über `web.Login` eine Anmeldung vorliegt.

```vbx
If web.IsLoggedIn() Then
    web.Write("<p>Angemeldet als " & web.Html(web.User()) & "</p>")
End If
```

Die Passwortprüfung erfolgt über das Modul `password`:

```vbx
#use password

Dim hash = password.Hash("geheimnis")
If password.Verify("geheimnis", hash) Then
    web.Login("ada")
End If
```

## CSRF-Schutz

`request.csrf` in `config.json` aktiviert die zentrale Prüfung (Standard
`true`). `GET`, `HEAD` und `OPTIONS` sind ausgenommen; `POST`, `PUT`, `PATCH`
und `DELETE` benötigen einen gültigen Token. Der Token ist an die Session
gebunden. Fehlt er oder ist er ungültig, lehnt VBXW die Anfrage vor der
Ausführung der Seite mit `403` ab; Session-Daten werden nicht verändert.
Tokens aus Query-Parametern werden nicht akzeptiert.

### web.CSRFToken()
Liefert das CSRF-Token der laufenden Session. Bei Bedarf wird eine Session
samt Cookie angelegt.

### web.CSRFField()
Liefert ein verstecktes Formularfeld mit dem CSRF-Token. Das Feld heißt
`_csrf` und wird direkt in ein `<form>` eingefügt:

```vbx
web.Write(web.CSRFField())
```

### web.CSRFValid()
Prüft den CSRF-Token der laufenden Anfrage gegen die Session. Der Token wird
aus dem Formularfeld `_csrf` oder dem Header `X-CSRF-Token` gelesen. Für
eigene Sonderfälle; die zentrale Prüfung übernimmt VBXW bei aktiviertem
`request.csrf`. Liefert `true` oder `false`.

## Uploads

### web.Upload(name)
Liefert die erste hochgeladene Datei des Feldes `name` als Map mit:

- `name` – Feldname
- `filename` – bereinigter Dateiname (ohne Pfadanteile und Steuerzeichen)
- `contentType` – Content-Type der Datei
- `size` – Größe in Bytes
- `data` – Dateiinhalt als String

Ohne Datei im Feld liefert die Funktion `null`.

### web.UploadSave(name, dir [, filename])
Speichert die hochgeladene Datei im Verzeichnis `dir` und liefert den
tatsächlich verwendeten Dateinamen. Ohne `filename` wird der bereinigte Name
des Uploads verwendet. Vorhandene Dateien werden nie überschrieben; bei einem
Namenskonflikt wird ein Zähler angehängt (`name-1.ext`). Das Verzeichnis wird
bei Bedarf angelegt. Relative Pfade beziehen sich auf das Arbeitsverzeichnis
des Prozesses, nicht auf `server.root`. Liefert einen Fehlerwert, wenn keine
Datei vorhanden ist oder der Name ungültig ist.

Multipart-Anfragen sind auf 1000 Teile begrenzt. Die Größe eines Feldes oder
einer Datei wird durch `request.max_body` begrenzt (Standard 1 MiB); für
größere Uploads `request.max_body` erhöhen und den Webserver/Reverse-Proxy
entsprechend konfigurieren. Dateinamen werden bereinigt; Inhalte sollten vor
der weiteren Verwendung geprüft werden.

## Templates

### web.Render(templateText, data)
Rendert ein HTML-Template mit `html/template`. Dynamische Werte werden
kontextabhängig escaped. `data` kann eine Map, ein Array oder ein Objekt sein.
Liefert gerendertes HTML oder einen Fehlerwert bei ungültigem Template.

### web.RenderFile(path, data)
Lädt ein HTML-Template aus einer Datei und rendert es mit `data`. Relative
Pfade werden wie bei `file.*` aufgelöst.

## Sicherheit

- `web.Write` gibt Text unverändert aus. Dynamische Inhalte immer über
  `web.Html` oder `web.Render` einsetzen.
- `web.Render` und `web.RenderFile` nutzen `html/template` mit automatischem
  Escaping; die allgemeinen `template.*`-Funktionen bleiben unverändert.
- Formularelemente escapen Attributwerte und Inhalte. Ereignisattribute wie
  `onclick` werden abgelehnt.
- Sessions sind zufällige 128-Bit-IDs aus `crypto/rand`. Über TLS erhält das
  Session-Cookie das Flag `Secure`.
- CSRF-Schutz ist standardmäßig aktiv und über `request.csrf: false`
  abschaltbar.
- Die Bind-Adresse steht in `server.address` (Standard `0.0.0.0`). Für rein
  lokalen Betrieb `127.0.0.1` setzen und TLS über `server.tls` aktivieren.
  `X-Forwarded-*`-Header werden nicht automatisch vertraut.
- Dateien werden nur aus `server.root` ausgeliefert; Dotfiles und
  Pfadausbrüche sind ausgeschlossen.
- Ein Fehler im VBX-Code führt zu `500` ohne interne Details im Antworttext;
  Einzelheiten stehen im Serverprotokoll.
- Passwörter und andere vertrauliche Werte mit [`Secure Dim`](../docs/VBXW-Namespaces.md)
  schützen und niemals in Antworten, Protokolle oder Fehlermeldungen schreiben.

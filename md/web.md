# 🌐 web.* – Webserver-Modul

Dient der Entwicklung dynamischer Webanwendungen in VBX. Das Modul ist
unabhängig von VBXD und wird von einem eigenständigen Webserver betrieben
(`vbxw`). Die Funktionen arbeiten auf der laufenden Anfrage; ohne Webserver
liefern sie einen Fehlerwert.

```vbx
#use web
```

Die Anfrage- und Antwortdaten sind von der Serverimplementierung getrennt: Die
neutralen Typen liegen in `vbxw/web`, die VBX-Funktionen und ihre Registrierung
in `vbxw/namespaces/web`, die Anbindung an Go-`net/http` nur im Server
(`vbxw`). Der Namespace `web` gehört ausschließlich zu VBXW; VBXC und VBXR
registrieren ihn nicht. `api` bleibt ausschließlich für die VBXD-HTTP-API
reserviert.

---

## Ablauf

`vbxw` liefert HTML-/HTM-Seiten aus einem Dokumentenverzeichnis aus. In den
Seiten dürfen VBX-Codeblöcke stehen; jeder Block wird serverseitig ausgeführt
und seine Ausgabe ersetzt den Block.

```html
<h1>Hallo</h1>
<vbx>
    web.Write("<p>" & web.Html(web.Query("name", "Welt")) & "</p>")
</vbx>
```

Das Modul `web` steht in jedem Block immer bereit; weitere Module werden mit
`#use` im Block eingebunden. Variablen gelten innerhalb einer Seite über alle
Blöcke hinweg und werden bei jeder Anfrage neu angelegt.

Seitenausgabe erfolgt über `web.Write`. `Print` schreibt auf die
Serverausgabe (Konsole/Protokoll) und nicht in die HTTP-Antwort.

Benannte Bereiche einer Seite lassen sich als Fragment anfordern:

```html
<!-- vbx:fragment liste -->
<ul>...</ul>
<!-- /vbx:fragment -->
```

`?vbx-fragment=liste` oder der Header `X-VBX-Fragment: liste` liefert nur
diesen Bereich. Fragmente sind eigenständig und eignen sich für AJAX-
Teilaktualisierungen; Einzelheiten stehen in `docs/VBXW.md`.

Jede Anfrage führt den VBX-Code in einer eigenen VM aus; bis zur Grenze
`request.max_concurrent` laufen Anfragen parallel. Ein langsamer Netzaufruf
blockiert andere Seitenanfragen nicht.

---

## web.Method()
- **Konkret:**
  Liefert die HTTP-Methode der laufenden Anfrage.
- **Rückgabe:**
  `StrVal`, z. B. `"GET"` oder `"POST"`.

---

## web.Path()
- **Konkret:**
  Liefert den angefragten Pfad ohne Query-String.
- **Rückgabe:**
  `StrVal`

---

## web.Url()
- **Konkret:**
  Liefert Pfad und Query-String.
- **Rückgabe:**
  `StrVal`

---

## web.Query(name [, default])
- **Konkret:**
  Liefert den ersten Wert eines Query-Parameters.
- **Parameter:**
  - `name`: Parametername.
  - `default`: Optional. Wert, wenn der Parameter fehlt oder leer ist.
- **Rückgabe:**
  `StrVal`

---

## web.QueryAll()
- **Konkret:**
  Liefert alle Query-Parameter als Map (je Name der erste Wert).
- **Rückgabe:**
  `KindMap`

---

## web.Header(name [, default])
- **Konkret:**
  Liefert den ersten Wert eines Anfrage-Headers. Der Name wird unabhängig von
  der Schreibweise gefunden.
- **Rückgabe:**
  `StrVal`

---

## web.Headers()
- **Konkret:**
  Liefert alle Anfrage-Header als Map (je Name der erste Wert).
- **Rückgabe:**
  `KindMap`

---

## web.Body()
- **Konkret:**
  Liefert den Anfragetext. Die Größe ist durch `-max-body` begrenzt (Standard
  1 MiB); größere Anfragen werden mit `413` abgewiesen.
- **Rückgabe:**
  `StrVal`

---

## web.Form(name [, default])
- **Konkret:**
  Liefert den ersten Wert eines Formularfelds. Ausgewertet werden Bodies vom
  Typ `application/x-www-form-urlencoded` und bei GET-Formularen der
  Query-String. Werte aus dem Anfragetext haben Vorrang.
- **Rückgabe:**
  `StrVal`

---

## web.FormAll()
- **Konkret:**
  Liefert alle Formular- und Query-Werte als Map (je Name der erste Wert).
- **Rückgabe:**
  `KindMap`

---

## web.FormValues(name)
- **Konkret:**
  Liefert alle Werte eines Formularfelds als Array. Das ist für
  Mehrfachauswahlen und Gruppen von Checkboxen erforderlich.
- **Rückgabe:**
  `KindArr` mit `StrVal`-Einträgen.
n- Bei GET-Formularen werden die Werte aus dem Query-String gelesen; bei POST-Formularen aus dem Body. Der Body hat Vorrang.

---

## web.FormAllValues()
- **Konkret:**
  Liefert alle Formular- und Query-Werte als Map. Jeder Eintrag ist ein Array
  aller Werte eines Felds.
- **Rückgabe:**
  `KindMap` mit `KindArr`-Werten.

---

## web.FormBool(name)
- **Konkret:**
  Liefert `true`, wenn das Feld einen wahren Wert enthält (`true`, `1`, `yes`,
  `on`, `wahr`). Geeignet für Checkboxen.
- **Rückgabe:**
  `BoolVal`

---

## web.Cookie(name [, default])
- **Konkret:**
  Liefert den Wert eines Anfrage-Cookies.
- **Rückgabe:**
  `StrVal`

---

## web.RemoteIP()
- **Konkret:**
  Liefert die Adresse des Aufrufers ohne Port.
- **Rückgabe:**
  `StrVal`

---

## web.Event()
- **Konkret:**
  Liefert das angeforderte Ereignis. Es wird aus dem Header `X-VBX-Event`
  oder dem Formular-/Query-Feld `event` gelesen.
- **Rückgabe:**
  `StrVal`, ohne Ereignis leer.

---

## web.IsEvent(name)
- **Konkret:**
  Prüft, ob das angeforderte Ereignis dem Namen entspricht (unabhängig von
  der Schreibweise).
- **Rückgabe:**
  `BoolVal`

---

## web.IsAjax()
- **Konkret:**
  Meldet eine Hintergrundanfrage. Erkannt werden `X-Requested-With:
  XMLHttpRequest`, `X-VBX-Ajax: 1` und `ajax=1`.
- **Rückgabe:**
  `BoolVal`

---

## web.SetStatus(code)
- **Konkret:**
  Setzt den HTTP-Statuscode der Antwort.
- **Parameter:**
  - `code`: Zahl zwischen 100 und 599.
- **Rückgabe:**
  `BoolVal` oder Fehlerwert bei ungültigem Code.

---

## web.SetHeader(name, value)
- **Konkret:**
  Setzt einen Antwort-Header. Der Name darf nicht leer sein.
- **Rückgabe:**
  `BoolVal` oder Fehlerwert.

---

## web.SetContentType(contentType)
- **Konkret:**
  Setzt den `Content-Type`-Header. Ohne Aufruf gilt
  `text/html; charset=utf-8`.
- **Rückgabe:**
  `BoolVal` oder Fehlerwert.

---

## web.Write(text)
- **Konkret:**
  Hängt Text an den Antwortinhalt an. Der Text wird **nicht** escaped; für
  dynamische Inhalte `web.Html` oder `web.Render` verwenden.
- **Rückgabe:**
  `NumVal` – Anzahl der geschriebenen Bytes.

---

## web.Redirect(url [, code])
- **Konkret:**
  Setzt Statuscode und `Location`-Header.
- **Parameter:**
  - `url`: Zieladresse.
  - `code`: Optional. `301`, `302` (Standard), `303`, `307` oder `308`;
    andere Werte werden auf `302` abgebildet.
- **Rückgabe:**
  `BoolVal` oder Fehlerwert bei leerem Ziel.

---

## web.SetCookie(name, value [, options])
- **Konkret:**
  Setzt einen Antwort-Cookie.
- **Parameter:**
  - `name`: Cookiename (RFC-6265-Token).
  - `value`: Cookiewert.
  - `options`: Optional. Map mit `path`, `domain`, `maxAge` (Sekunden),
    `httpOnly`, `secure` und `sameSite` (`"lax"`, `"strict"`, `"none"`).
- **Rückgabe:**
  `BoolVal` oder Fehlerwert bei ungültigem Namen oder Wert.

---

## web.DeleteCookie(name [, path])
- **Konkret:**
  Setzt einen bereits abgelaufenen Cookie, damit der Browser ihn löscht.
- **Parameter:**
  - `name`: Cookiename.
  - `path`: Optional. Standard `/`.
- **Rückgabe:**
  `BoolVal`

---

## web.Html(text)
- **Konkret:**
  Ersetzt HTML-Sonderzeichen und Umlaute durch Entities. Entspricht
  `net.Html` und eignet sich für dynamische Werte in selbst geschriebenem
  HTML.
- **Rückgabe:**
  `StrVal`

---

## Formularelemente

Die Elementfunktionen erzeugen fertige HTML-Elemente. Darstellung und
Positionierung bleiben Aufgabe von HTML und CSS; die Elemente können deshalb
frei in ein vorhandenes `<form>` eingesetzt werden. Attribute und Werte werden
HTML-escaped.

`options` ist eine Map mit zusätzlichen Attributen. Ein boolescher Wert `true`
erzeugt ein Attribut ohne Wert (etwa `required`), `false` lässt es weg.
`name`, `value`, `type`, `checked` und `selected` werden von den Funktionen
gesetzt. Ungültige Attributnamen und Ereignisattribute wie `onclick` führen zu
einem Fehlerwert.

Ohne `value`, `checked` oder `selected` übernehmen die Funktionen den aktuellen
Formularwert der Anfrage. Dadurch zeigt ein Formular nach einem POST
automatisch die eingegebenen Werte und Auswahlen erneut an.

### web.TextBox(name [, value [, options]])
- **Konkret:**
  Erzeugt ein einzeiliges Eingabefeld (`<input type="text">`).
- **Rückgabe:**
  `StrVal` oder Fehlerwert.

### web.TextArea(name [, value [, options]])
- **Konkret:**
  Erzeugt ein mehrzeiliges Eingabefeld (`<textarea>`). Der Inhalt wird escaped.

### web.Hidden(name [, value [, options]])
- **Konkret:**
  Erzeugt ein verstecktes Eingabefeld (`<input type="hidden">`).

### web.Input(type, name [, value [, options]])
- **Konkret:**
  Erzeugt ein Eingabefeld eines beliebigen HTML-Typs, etwa `password`,
  `email`, `number`, `date`, `file` oder `search`. Der Typ darf nur aus
  Buchstaben, Ziffern und Bindestrichen bestehen.

### web.CheckBox(name [, value [, checked [, options]]])
- **Konkret:**
  Erzeugt eine Checkbox. Ohne `value` wird `on` verwendet. Ohne `checked`
  prüft die Funktion, ob der aktuelle Formularwert dem Wert entspricht.

### web.RadioButton(name, value [, checked [, options]])
- **Konkret:**
  Erzeugt einen Radiobutton einer Gruppe. Mehrere Aufrufe mit demselben `name`
  bilden die Gruppe.

### web.Button(text [, options])
- **Konkret:**
  Erzeugt einen `<button>`. `type` ist standardmäßig `submit` und kann über
  `options` geändert werden (`button`, `reset`).

### web.Label(forID, text [, options])
- **Konkret:**
  Erzeugt eine Beschriftung, die über `for` auf die `id` eines Elements
  verweist.

### web.ListBox(name, choices [, selected [, options]])
- **Konkret:**
  Erzeugt eine Auswahlliste mit Mehrfachauswahl. Standardmäßig werden
  `multiple` und `size="4"` gesetzt; `options` mit `multiple=false` schaltet
  die Mehrfachauswahl ab. Die Sonderoption `empty` fügt am Anfang einen leeren
  Eintrag mit dem angegebenen Text ein.

### web.ComboBox(name, choices [, selected [, options]])
- **Konkret:**
  Erzeugt eine Auswahlliste mit einfacher Auswahl.

`choices` ist ein Array aus Strings oder Maps mit `value`, `label` und
optional `disabled`. Wird eine Map übergeben, sind die Schlüssel die Werte und
die Map-Werte die Beschriftungen. `selected` ist ein String oder ein Array;
ohne Angabe werden die aktuellen Formularwerte übernommen.

```vbx
#use array
Dim farben = array.Create()
array.Push(farben, "rot")
array.Push(farben, "blau")
web.Write(web.ListBox("farbe", farben))
```

---

## web.Validate(name, rules [, label])
- **Konkret:**
  Prüft einen Formularwert gegen eine Regelkette und liefert eine
  Fehlermeldung oder einen leeren String. Regeln werden durch Kommas getrennt.
  `label` ist der Anzeigename in der Meldung; ohne Angabe wird der Feldname
  verwendet.
- **Regeln:**
  - `required` – Feld muss ausgefüllt sein
  - `checked` – Feld muss einen wahren Wert haben
  - `min=n`, `max=n` – Zahlenbereich
  - `minlen=n`, `maxlen=n`, `len=n` – Textlänge in Zeichen
  - `email`, `url`, `number`, `integer` – Formatprüfung
  - `pattern=regex` – regulärer Ausdruck
  - `oneof=a|b|c` – einer der angegebenen Werte
  - `same=feld` – muss mit dem anderen Feld übereinstimmen
- **Rückgabe:**
  `StrVal` (leer bei gültigem Wert) oder Fehlerwert bei ungültiger Regel.

Optionale leere Felder bestehen Wertprüfungen; mit `required` beziehungsweise
`checked` lässt sich eine Pflichtangabe erzwingen. Bei Mehrfachwerten werden
alle nicht leeren Werte geprüft.

---

## web.ValidateAll(rules [, labels])
- **Konkret:**
  Prüft mehrere Felder. `rules` ist eine Map von Feldname zu Regelkette,
  `labels` optional eine Map von Feldname zu Anzeigename.
- **Rückgabe:**
  `KindMap` mit einer Meldung je ungültigem Feld. Gültige Felder fehlen in der
  Map.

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

---

## web.SessionStart()
- **Konkret:**
  Startet eine Session, falls noch keine besteht, und setzt das Session-Cookie
  (`VBXSID`, `HttpOnly`, `SameSite=Lax`).
- **Rückgabe:**
  `StrVal` – Session-ID.

---

## web.SessionID()
- **Konkret:**
  Liefert die ID der laufenden Session, ohne eine neue anzulegen.
- **Rückgabe:**
  `StrVal`, leer ohne Session.

---

## web.SessionGet(key [, default])
- **Konkret:**
  Liefert einen Session-Wert.
- **Rückgabe:**
  `StrVal`, ohne Session den Standardwert.

---

## web.SessionSet(key, value)
- **Konkret:**
  Speichert einen Session-Wert. Startet bei Bedarf eine Session und setzt das
  Cookie.
- **Rückgabe:**
  `BoolVal` oder Fehlerwert.

---

## web.SessionDelete(key)
- **Konkret:**
  Entfernt einen Session-Wert.
- **Rückgabe:**
  `BoolVal`

---

## web.SessionClear()
- **Konkret:**
  Entfernt alle Werte der Session, behält aber die ID.
- **Rückgabe:**
  `BoolVal`

---

## web.SessionDestroy()
- **Konkret:**
  Verwirft die Session serverseitig und löscht das Cookie im Browser.
- **Rückgabe:**
  `BoolVal`

---

## web.Render(templateText, data)
- **Konkret:**
  Rendert ein HTML-Template mit `html/template`. Dynamische Werte werden
  kontextabhängig escaped, sodass Nutzereingaben keinen Code einschleusen.
  Daten können eine Map, ein Array oder ein Objekt sein.
- **Rückgabe:**
  `StrVal` oder Fehlerwert bei ungültigem Template.

---

## web.RenderFile(path, data)
- **Konkret:**
  Lädt ein HTML-Template aus einer Datei und rendert es mit `data`.
  Relative Pfade werden wie bei `file.*` aufgelöst.
- **Rückgabe:**
  `StrVal` oder Fehlerwert.

---

## Sessions

Sessions liegen im Arbeitsspeicher des Servers und werden nie auf die
Festplatte geschrieben. Die Lebensdauer beträgt standardmäßig 30 Minuten und
verlängert sich bei jedem Zugriff (sliding expiration); `-session-timeout`
ändert sie beim Start. Es werden höchstens 4096 Sessions gehalten; ist die
Grenze erreicht, wird die am längsten unbenutzte Session verdrängt.

Ohne Session-Verwaltung durch den Anwendungscode entstehen keine Cookies.

---

## CSRF-Schutz

VBXW kann verändernde Anfragen zentral gegen CSRF schützen. Die Option
`request.csrf` in `config.json` aktiviert die Prüfung. `GET`, `HEAD` und
`OPTIONS` sind ausgenommen; `POST`, `PUT`, `PATCH` und `DELETE` benötigen einen
gültigen Token.

Der Token ist an die Session gebunden und wird aus einem prozessweiten
Geheimnis abgeleitet. Fehlt der Token oder ist er ungültig, lehnt VBXW die
Anfrage vor der Ausführung der Seite mit `403` ab; Session-Daten werden nicht
verändert. Tokens aus Query-Parametern werden nicht akzeptiert.

## web.CSRFToken()
- **Konkret:**
  Liefert das CSRF-Token der laufenden Session. Bei Bedarf wird eine Session
  samt Cookie angelegt.
- **Rückgabe:**
  `StrVal`

## web.CSRFField()
- **Konkret:**
  Liefert ein verstecktes Formularfeld mit dem CSRF-Token. Das Feld heißt
  `_csrf` und wird direkt in ein `<form>` eingefügt.
- **Rückgabe:**
  `StrVal`
- **Beispiel:**
  ```vbx
  web.Write(web.CSRFField())
  ```

## web.CSRFValid()
- **Konkret:**
  Prüft den CSRF-Token der laufenden Anfrage gegen die Session. Der Token wird
  aus dem Formularfeld `_csrf` oder dem Header `X-CSRF-Token` gelesen. Für
  eigene Sonderfälle; die zentrale Prüfung übernimmt VBXW bei aktiviertem
  `request.csrf`.
- **Rückgabe:**
  `BoolVal`

---

## Sicherheit

- `web.Write` gibt Text unverändert aus. Dynamische Inhalte immer über
  `web.Html` oder `web.Render` einsetzen.
- `web.Render`/`web.RenderFile` nutzen `html/template` mit automatischem
  Escaping; die allgemeinen `template.*`-Funktionen bleiben unverändert.
- Formularelemente escapen Attributwerte und Inhalte. Ereignisattribute wie
  `onclick` werden abgelehnt.
- Sessions sind zufällige 128-Bit-IDs aus `crypto/rand`. Ein `Secure`-Flag
  erhält das Session-Cookie bei TLS-Verbindungen.
- CSRF-Schutz ist über `request.csrf` aktivierbar. Formulare geben den
  sessiongebundenen Token mit `web.CSRFField()` aus; für AJAX ist der Header
  `X-CSRF-Token` vorgesehen. Tokens aus Query-Parametern werden abgelehnt.
- Die Bind-Adresse steht in `server.address` der `config.json`; Standard ist
  `0.0.0.0`. Für rein lokalen Betrieb `127.0.0.1` setzen und TLS über
  `server.tls` aktivieren. `server.tls.pqc: true` bietet zusätzlich den
  hybriden PQC-Schlüsselaustausch `X25519MLKEM768` an; `false` beschränkt sich
  auf klassische Verfahren. `X-Forwarded-*`-Header werden nicht automatisch
  vertraut.
- Dateien werden nur aus dem in `server.root` freigegebenen
  Dokumentenverzeichnis ausgeliefert; Dotfiles und Pfadausbrüche sind
  ausgeschlossen.
- Ein Fehler im VBX-Code einer Seite führt zu `500` ohne interne Details im
  Antworttext; Einzelheiten stehen im Serverprotokoll.

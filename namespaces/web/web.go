// VBX-Modul "web": Funktionen für dynamische Webseiten.
//
// Das Modul ist unabhängig von VBXD. Es arbeitet auf dem Context, den ein
// Hostprogramm (cmd/vbxw) für die laufende Anfrage bereitstellt; ohne
// Webserver liefern die Funktionen einen Fehlerwert. Die neutralen Datentypen
// liegen in vbxw/web. Die Registrierung erfolgt ausschließlich über
// VBXW; VBXC und VBXR importieren dieses Paket nicht.

package web

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/wiederda/pathutils"

	"vbx-core/stdlib"
	valpkg "vbx-core/value"
	webpkg "vbxw/web"
)

// webContext liefert den Context der laufenden Anfrage oder einen Fehlerwert.
func webContext(execCtx any) (*webpkg.Context, valpkg.Value) {
	ctx, _ := execCtx.(*webpkg.Context)
	if ctx == nil {
		return nil, valpkg.ErrorVal("web: Funktion nur im Webserver verfügbar (Start über vbxw mit #use web)")
	}
	return ctx, valpkg.Value{}
}

// webArg liefert das Argument an Position i als Zeichenkette oder einen
// Standardwert.
func webArg(args []valpkg.Value, i int, def string) string {
	if i >= len(args) {
		return def
	}
	if args[i].Kind == valpkg.KindNil || args[i].Kind == valpkg.KindNone {
		return def
	}
	return valpkg.ToString(args[i])
}

// webValuesMap wandelt url.Values in eine VBX-Map mit dem jeweils ersten Wert
// um. Mehrfachwerte sind über die Map nicht abgebildet.
func webValuesMap(values url.Values) valpkg.Value {
	m := make(map[string]valpkg.Value, len(values))
	for k, v := range values {
		if len(v) > 0 {
			m[k] = valpkg.StrVal(v[0])
		}
	}
	return valpkg.Value{Kind: valpkg.KindMap, Map: m}
}

// webCookie baut einen Antwort-Cookie aus Name, Wert und optionalen Angaben.
func webCookie(name, value string, opts valpkg.Value) (webpkg.Cookie, error) {
	c := webpkg.Cookie{Name: name, Value: value}
	if opts.Kind == valpkg.KindMap && opts.Map != nil {
		if v, ok := opts.Map["path"]; ok {
			c.Path = valpkg.ToString(v)
		}
		if v, ok := opts.Map["domain"]; ok {
			c.Domain = valpkg.ToString(v)
		}
		if v, ok := opts.Map["maxAge"]; ok {
			c.MaxAge = int(valpkg.ToNum(v))
		} else if v, ok := opts.Map["max_age"]; ok {
			c.MaxAge = int(valpkg.ToNum(v))
		}
		if v, ok := opts.Map["httpOnly"]; ok {
			c.HttpOnly = valpkg.ToBool(v)
		} else if v, ok := opts.Map["httponly"]; ok {
			c.HttpOnly = valpkg.ToBool(v)
		}
		if v, ok := opts.Map["secure"]; ok {
			c.Secure = valpkg.ToBool(v)
		}
		if v, ok := opts.Map["sameSite"]; ok {
			c.SameSite = strings.ToLower(valpkg.ToString(v))
		} else if v, ok := opts.Map["samesite"]; ok {
			c.SameSite = strings.ToLower(valpkg.ToString(v))
		}
	}
	if !c.Valid() {
		return c, fmt.Errorf("ungültiger Cookiename %q", name)
	}
	return c, nil
}

// absPathVal löst einen Pfad wie die übrigen Namensräume gegen das
// VBX-Basisverzeichnis auf.
func absPathVal(raw string) (string, *valpkg.Value) {
	absolute, err := pathutils.AbsPath(raw)
	if err != nil {
		v := valpkg.ErrorVal("Systemfehler: Pfad konnte nicht aufgelöst werden: " + err.Error())
		return "", &v
	}
	return absolute, nil
}

func initWebFunctions() {
	ns := "web"

	// ---------------------------------------------------------------
	// Anfrage
	// ---------------------------------------------------------------

	stdlib.RegisterScoped(ns+".Method", "web", "", "Liefert die HTTP-Methode der laufenden Anfrage (z. B. GET oder POST).", func(execCtx any, args []valpkg.Value) valpkg.Value {
		ctx, errVal := webContext(execCtx)
		if ctx == nil {
			return errVal
		}
		return valpkg.StrVal(ctx.Request.Method)
	})

	stdlib.RegisterScoped(ns+".Path", "web", "", "Liefert den angefragten Pfad ohne Query-String.", func(execCtx any, args []valpkg.Value) valpkg.Value {
		ctx, errVal := webContext(execCtx)
		if ctx == nil {
			return errVal
		}
		return valpkg.StrVal(ctx.Request.Path)
	})

	stdlib.RegisterScoped(ns+".Url", "web", "", "Liefert Pfad und Query-String der laufenden Anfrage.", func(execCtx any, args []valpkg.Value) valpkg.Value {
		ctx, errVal := webContext(execCtx)
		if ctx == nil {
			return errVal
		}
		return valpkg.StrVal(ctx.Request.URL())
	})

	stdlib.RegisterScoped(ns+".Query", "web", "name, [default]", "Liefert den ersten Wert eines Query-Parameters.", func(execCtx any, args []valpkg.Value) valpkg.Value {
		if len(args) < 1 {
			return valpkg.ErrorVal("web.Query: Name benötigt")
		}
		ctx, errVal := webContext(execCtx)
		if ctx == nil {
			return errVal
		}
		if v := ctx.Request.QueryValue(valpkg.ToString(args[0])); v != "" {
			return valpkg.StrVal(v)
		}
		return valpkg.StrVal(webArg(args, 1, ""))
	})

	stdlib.RegisterScoped(ns+".QueryAll", "web", "", "Liefert alle Query-Parameter als Map (je Name der erste Wert).", func(execCtx any, args []valpkg.Value) valpkg.Value {
		ctx, errVal := webContext(execCtx)
		if ctx == nil {
			return errVal
		}
		return webValuesMap(ctx.Request.Query)
	})

	stdlib.RegisterScoped(ns+".Header", "web", "name, [default]", "Liefert den ersten Wert eines Anfrage-Headers.", func(execCtx any, args []valpkg.Value) valpkg.Value {
		if len(args) < 1 {
			return valpkg.ErrorVal("web.Header: Name benötigt")
		}
		ctx, errVal := webContext(execCtx)
		if ctx == nil {
			return errVal
		}
		if v := ctx.Request.Header(valpkg.ToString(args[0])); v != "" {
			return valpkg.StrVal(v)
		}
		return valpkg.StrVal(webArg(args, 1, ""))
	})

	stdlib.RegisterScoped(ns+".Headers", "web", "", "Liefert alle Anfrage-Header als Map (je Name der erste Wert).", func(execCtx any, args []valpkg.Value) valpkg.Value {
		ctx, errVal := webContext(execCtx)
		if ctx == nil {
			return errVal
		}
		m := make(map[string]valpkg.Value, len(ctx.Request.Headers))
		for k, v := range ctx.Request.Headers {
			if len(v) > 0 {
				m[k] = valpkg.StrVal(v[0])
			}
		}
		return valpkg.Value{Kind: valpkg.KindMap, Map: m}
	})

	stdlib.RegisterScoped(ns+".Body", "web", "", "Liefert den Anfragetext als Zeichenkette.", func(execCtx any, args []valpkg.Value) valpkg.Value {
		ctx, errVal := webContext(execCtx)
		if ctx == nil {
			return errVal
		}
		return valpkg.StrVal(string(ctx.Request.Body))
	})

	stdlib.RegisterScoped(ns+".Form", "web", "name, [default]", "Liefert den ersten Wert eines Formularfelds (Body oder Query bei GET-Formularen).", func(execCtx any, args []valpkg.Value) valpkg.Value {
		if len(args) < 1 {
			return valpkg.ErrorVal("web.Form: Name benötigt")
		}
		ctx, errVal := webContext(execCtx)
		if ctx == nil {
			return errVal
		}
		if v := ctx.Request.FieldValue(valpkg.ToString(args[0])); v != "" {
			return valpkg.StrVal(v)
		}
		return valpkg.StrVal(webArg(args, 1, ""))
	})

	stdlib.RegisterScoped(ns+".FormAll", "web", "", "Liefert alle Formular- und Query-Werte als Map (je Name der erste Wert; Body hat Vorrang).", func(execCtx any, args []valpkg.Value) valpkg.Value {
		ctx, errVal := webContext(execCtx)
		if ctx == nil {
			return errVal
		}
		return webValuesMap(ctx.Request.AllFieldValues())
	})

	stdlib.RegisterScoped(ns+".Cookie", "web", "name, [default]", "Liefert den Wert eines Anfrage-Cookies.", func(execCtx any, args []valpkg.Value) valpkg.Value {
		if len(args) < 1 {
			return valpkg.ErrorVal("web.Cookie: Name benötigt")
		}
		ctx, errVal := webContext(execCtx)
		if ctx == nil {
			return errVal
		}
		if v := ctx.Request.Cookie(valpkg.ToString(args[0])); v != "" {
			return valpkg.StrVal(v)
		}
		return valpkg.StrVal(webArg(args, 1, ""))
	})

	stdlib.RegisterScoped(ns+".RemoteIP", "web", "", "Liefert die Adresse des Aufrufers ohne Port.", func(execCtx any, args []valpkg.Value) valpkg.Value {
		ctx, errVal := webContext(execCtx)
		if ctx == nil {
			return errVal
		}
		return valpkg.StrVal(ctx.Request.RemoteIP)
	})

	stdlib.RegisterScoped(ns+".Event", "web", "", "Liefert das angeforderte Ereignis (Header X-VBX-Event oder Feld event).", func(execCtx any, args []valpkg.Value) valpkg.Value {
		ctx, errVal := webContext(execCtx)
		if ctx == nil {
			return errVal
		}
		return valpkg.StrVal(ctx.Request.Event())
	})

	stdlib.RegisterScoped(ns+".IsEvent", "web", "name", "Prüft, ob das angeforderte Ereignis dem Namen entspricht.", func(execCtx any, args []valpkg.Value) valpkg.Value {
		if len(args) < 1 {
			return valpkg.ErrorVal("web.IsEvent: Name benötigt")
		}
		ctx, errVal := webContext(execCtx)
		if ctx == nil {
			return errVal
		}
		return valpkg.BoolVal(strings.EqualFold(ctx.Request.Event(), valpkg.ToString(args[0])))
	})

	stdlib.RegisterScoped(ns+".IsAjax", "web", "", "Meldet eine Hintergrundanfrage (X-Requested-With, X-VBX-Ajax oder ajax=1).", func(execCtx any, args []valpkg.Value) valpkg.Value {
		ctx, errVal := webContext(execCtx)
		if ctx == nil {
			return errVal
		}
		return valpkg.BoolVal(ctx.Request.IsAjax())
	})

	// ---------------------------------------------------------------
	// Sicherheit: CSRF, Anmeldung, Uploads
	// ---------------------------------------------------------------

	stdlib.RegisterScoped(ns+".CSRFToken", "web", "", "Liefert das CSRF-Token der laufenden Session.", func(execCtx any, args []valpkg.Value) valpkg.Value {
		ctx, errVal := webContext(execCtx)
		if ctx == nil {
			return errVal
		}
		return valpkg.StrVal(ctx.CSRFToken())
	})

	stdlib.RegisterScoped(ns+".CSRFField", "web", "", "Liefert ein verstecktes Formularfeld mit dem CSRF-Token.", func(execCtx any, args []valpkg.Value) valpkg.Value {
		ctx, errVal := webContext(execCtx)
		if ctx == nil {
			return errVal
		}
		return valpkg.StrVal(ctx.CSRFField())
	})

	stdlib.RegisterScoped(ns+".CSRFValid", "web", "", "Prüft den CSRF-Token der Anfrage gegen die Session.", func(execCtx any, args []valpkg.Value) valpkg.Value {
		ctx, errVal := webContext(execCtx)
		if ctx == nil {
			return errVal
		}
		return valpkg.BoolVal(ctx.CSRFValid())
	})

	stdlib.RegisterScoped(ns+".Login", "web", "user", "Meldet einen Benutzer an und erneuert die Session-ID.", func(execCtx any, args []valpkg.Value) valpkg.Value {
		if len(args) < 1 {
			return valpkg.ErrorVal("web.Login: Benutzer benötigt")
		}
		ctx, errVal := webContext(execCtx)
		if ctx == nil {
			return errVal
		}
		user := strings.TrimSpace(valpkg.ToString(args[0]))
		if user == "" {
			return valpkg.ErrorVal("web.Login: Benutzer darf nicht leer sein")
		}
		if err := ctx.Login(user); err != nil {
			return valpkg.ErrorVal("web.Login: " + err.Error())
		}
		return valpkg.BoolVal(true)
	})

	stdlib.RegisterScoped(ns+".Logout", "web", "", "Verwirft die Session und löscht das Cookie im Browser.", func(execCtx any, args []valpkg.Value) valpkg.Value {
		ctx, errVal := webContext(execCtx)
		if ctx == nil {
			return errVal
		}
		ctx.Logout()
		return valpkg.BoolVal(true)
	})

	stdlib.RegisterScoped(ns+".User", "web", "", "Liefert den angemeldeten Benutzer oder einen leeren String.", func(execCtx any, args []valpkg.Value) valpkg.Value {
		ctx, errVal := webContext(execCtx)
		if ctx == nil {
			return errVal
		}
		return valpkg.StrVal(ctx.User())
	})

	stdlib.RegisterScoped(ns+".IsLoggedIn", "web", "", "Meldet, ob eine Anmeldung über web.Login vorliegt.", func(execCtx any, args []valpkg.Value) valpkg.Value {
		ctx, errVal := webContext(execCtx)
		if ctx == nil {
			return errVal
		}
		return valpkg.BoolVal(ctx.IsLoggedIn())
	})

	stdlib.RegisterScoped(ns+".SessionRegenerate", "web", "", "Vergibt eine neue Session-ID und behält die Werte.", func(execCtx any, args []valpkg.Value) valpkg.Value {
		ctx, errVal := webContext(execCtx)
		if ctx == nil {
			return errVal
		}
		id, err := ctx.RegenerateSession()
		if err != nil {
			return valpkg.ErrorVal("web.SessionRegenerate: " + err.Error())
		}
		return valpkg.StrVal(id)
	})

	stdlib.RegisterScoped(ns+".Upload", "web", "name", "Liefert die erste hochgeladene Datei als Map (name, filename, contentType, size, data).", func(execCtx any, args []valpkg.Value) valpkg.Value {
		if len(args) < 1 {
			return valpkg.ErrorVal("web.Upload: Feldname benötigt")
		}
		ctx, errVal := webContext(execCtx)
		if ctx == nil {
			return errVal
		}
		up := ctx.Request.Upload(valpkg.ToString(args[0]))
		if up == nil {
			return valpkg.NullVal()
		}
		return valpkg.Value{Kind: valpkg.KindMap, Map: map[string]valpkg.Value{
			"name":        valpkg.StrVal(up.Field),
			"filename":    valpkg.StrVal(up.Filename),
			"contentType": valpkg.StrVal(up.ContentType),
			"size":        valpkg.NumVal(float64(up.Size)),
			"data":        valpkg.StrVal(string(up.Data)),
		}}
	})

	stdlib.RegisterScoped(ns+".UploadSave", "web", "name, dir [, filename]", "Speichert eine hochgeladene Datei und liefert den verwendeten Dateinamen.", func(execCtx any, args []valpkg.Value) valpkg.Value {
		if len(args) < 2 {
			return valpkg.ErrorVal("web.UploadSave: Feldname und Verzeichnis benötigt")
		}
		ctx, errVal := webContext(execCtx)
		if ctx == nil {
			return errVal
		}
		up := ctx.Request.Upload(valpkg.ToString(args[0]))
		if up == nil {
			return valpkg.ErrorVal("web.UploadSave: keine Datei im Feld " + valpkg.ToString(args[0]))
		}
		name, err := webpkg.SaveUpload(up, valpkg.ToString(args[1]), webArg(args, 2, ""))
		if err != nil {
			return valpkg.ErrorVal("web.UploadSave: " + err.Error())
		}
		return valpkg.StrVal(name)
	})

	// ---------------------------------------------------------------
	// Antwort
	// ---------------------------------------------------------------

	stdlib.RegisterScoped(ns+".SetStatus", "web", "code", "Setzt den HTTP-Statuscode der Antwort (100 bis 599).", func(execCtx any, args []valpkg.Value) valpkg.Value {
		ctx, errVal := webContext(execCtx)
		if ctx == nil {
			return errVal
		}
		code := int(valpkg.ToFloatSafe(args, 0))
		if !ctx.Response.SetStatus(code) {
			return valpkg.ErrorVal("web.SetStatus: Statuscode muss zwischen 100 und 599 liegen")
		}
		return valpkg.BoolVal(true)
	})

	stdlib.RegisterScoped(ns+".SetHeader", "web", "name, value", "Setzt einen Antwort-Header.", func(execCtx any, args []valpkg.Value) valpkg.Value {
		if len(args) < 2 {
			return valpkg.ErrorVal("web.SetHeader: Name und Wert benötigt")
		}
		ctx, errVal := webContext(execCtx)
		if ctx == nil {
			return errVal
		}
		if !ctx.Response.SetHeader(valpkg.ToString(args[0]), valpkg.ToString(args[1])) {
			return valpkg.ErrorVal("web.SetHeader: Name darf nicht leer sein")
		}
		return valpkg.BoolVal(true)
	})

	stdlib.RegisterScoped(ns+".SetContentType", "web", "contentType", "Setzt den Content-Type-Header der Antwort.", func(execCtx any, args []valpkg.Value) valpkg.Value {
		ctx, errVal := webContext(execCtx)
		if ctx == nil {
			return errVal
		}
		ct := strings.TrimSpace(webArg(args, 0, ""))
		if ct == "" {
			return valpkg.ErrorVal("web.SetContentType: Content-Type darf nicht leer sein")
		}
		ctx.Response.SetContentType(ct)
		return valpkg.BoolVal(true)
	})

	stdlib.RegisterScoped(ns+".Write", "web", "text", "Hängt Text an den Antwortinhalt an. Rückgabe: Anzahl der Bytes. Der Text wird nicht escaped.", func(execCtx any, args []valpkg.Value) valpkg.Value {
		ctx, errVal := webContext(execCtx)
		if ctx == nil {
			return errVal
		}
		n := ctx.Response.WriteString(webArg(args, 0, ""))
		return valpkg.NumVal(float64(n))
	})

	stdlib.RegisterScoped(ns+".Redirect", "web", "url, [code]", "Leitet auf eine andere Adresse um (Standard 302; erlaubt 301, 302, 303, 307, 308).", func(execCtx any, args []valpkg.Value) valpkg.Value {
		ctx, errVal := webContext(execCtx)
		if ctx == nil {
			return errVal
		}
		target := strings.TrimSpace(webArg(args, 0, ""))
		code := 302
		if len(args) >= 2 {
			code = int(valpkg.ToFloatSafe(args, 1))
		}
		if !ctx.Response.Redirect(target, code) {
			return valpkg.ErrorVal("web.Redirect: Ziel darf nicht leer sein")
		}
		return valpkg.BoolVal(true)
	})

	stdlib.RegisterScoped(ns+".SetCookie", "web", "name, value, [options]", "Setzt einen Antwort-Cookie. options: path, domain, maxAge, httpOnly, secure, sameSite.", func(execCtx any, args []valpkg.Value) valpkg.Value {
		if len(args) < 2 {
			return valpkg.ErrorVal("web.SetCookie: Name und Wert benötigt")
		}
		ctx, errVal := webContext(execCtx)
		if ctx == nil {
			return errVal
		}
		var opts valpkg.Value
		if len(args) >= 3 {
			opts = args[2]
		}
		c, err := webCookie(valpkg.ToString(args[0]), valpkg.ToString(args[1]), opts)
		if err != nil {
			return valpkg.ErrorVal("web.SetCookie: " + err.Error())
		}
		ctx.Response.AddCookie(c)
		return valpkg.BoolVal(true)
	})

	stdlib.RegisterScoped(ns+".DeleteCookie", "web", "name, [path]", "Löscht einen Cookie im Browser, indem ein bereits abgelaufener Cookie gesetzt wird.", func(execCtx any, args []valpkg.Value) valpkg.Value {
		if len(args) < 1 {
			return valpkg.ErrorVal("web.DeleteCookie: Name benötigt")
		}
		ctx, errVal := webContext(execCtx)
		if ctx == nil {
			return errVal
		}
		c := webpkg.ExpiredCookie(valpkg.ToString(args[0]), webArg(args, 1, "/"))
		if !ctx.Response.AddCookie(c) {
			return valpkg.ErrorVal("web.DeleteCookie: ungültiger Cookiename")
		}
		return valpkg.BoolVal(true)
	})

	stdlib.RegisterScoped(ns+".Html", "web", "text", "Ersetzt HTML-Sonderzeichen und Umlaute durch Entities (wie net.Html).", func(execCtx any, args []valpkg.Value) valpkg.Value {
		return valpkg.StrVal(stdlib.CustomHtmlEscape(webArg(args, 0, "")))
	})

	// ---------------------------------------------------------------
	// Sessions
	// ---------------------------------------------------------------

	stdlib.RegisterScoped(ns+".SessionStart", "web", "", "Startet eine Session, falls noch keine besteht, und liefert ihre ID.", func(execCtx any, args []valpkg.Value) valpkg.Value {
		ctx, errVal := webContext(execCtx)
		if ctx == nil {
			return errVal
		}
		id, err := ctx.EnsureSession()
		if err != nil {
			return valpkg.ErrorVal("web.SessionStart: " + err.Error())
		}
		return valpkg.StrVal(id)
	})

	stdlib.RegisterScoped(ns+".SessionID", "web", "", "Liefert die ID der laufenden Session oder einen leeren String.", func(execCtx any, args []valpkg.Value) valpkg.Value {
		ctx, errVal := webContext(execCtx)
		if ctx == nil {
			return errVal
		}
		return valpkg.StrVal(ctx.SessionID())
	})

	stdlib.RegisterScoped(ns+".SessionGet", "web", "key, [default]", "Liefert einen Session-Wert.", func(execCtx any, args []valpkg.Value) valpkg.Value {
		if len(args) < 1 {
			return valpkg.ErrorVal("web.SessionGet: Schlüssel benötigt")
		}
		ctx, errVal := webContext(execCtx)
		if ctx == nil {
			return errVal
		}
		if v, ok := webpkg.Sessions().Value(ctx.SessionID(), valpkg.ToString(args[0])); ok {
			return valpkg.StrVal(v)
		}
		return valpkg.StrVal(webArg(args, 1, ""))
	})

	stdlib.RegisterScoped(ns+".SessionSet", "web", "key, value", "Speichert einen Session-Wert. Startet bei Bedarf eine Session und setzt das Cookie.", func(execCtx any, args []valpkg.Value) valpkg.Value {
		if len(args) < 2 {
			return valpkg.ErrorVal("web.SessionSet: Schlüssel und Wert benötigt")
		}
		ctx, errVal := webContext(execCtx)
		if ctx == nil {
			return errVal
		}
		id, err := ctx.EnsureSession()
		if err != nil {
			return valpkg.ErrorVal("web.SessionSet: " + err.Error())
		}
		if !webpkg.Sessions().SetValue(id, valpkg.ToString(args[0]), valpkg.ToString(args[1])) {
			return valpkg.ErrorVal("web.SessionSet: Session ist abgelaufen")
		}
		return valpkg.BoolVal(true)
	})

	stdlib.RegisterScoped(ns+".SessionDelete", "web", "key", "Entfernt einen Session-Wert.", func(execCtx any, args []valpkg.Value) valpkg.Value {
		if len(args) < 1 {
			return valpkg.ErrorVal("web.SessionDelete: Schlüssel benötigt")
		}
		ctx, errVal := webContext(execCtx)
		if ctx == nil {
			return errVal
		}
		return valpkg.BoolVal(webpkg.Sessions().DeleteValue(ctx.SessionID(), valpkg.ToString(args[0])))
	})

	stdlib.RegisterScoped(ns+".SessionClear", "web", "", "Entfernt alle Werte der Session, behält aber die Session-ID.", func(execCtx any, args []valpkg.Value) valpkg.Value {
		ctx, errVal := webContext(execCtx)
		if ctx == nil {
			return errVal
		}
		return valpkg.BoolVal(webpkg.Sessions().Clear(ctx.SessionID()))
	})

	stdlib.RegisterScoped(ns+".SessionDestroy", "web", "", "Verwirft die Session und löscht das Cookie im Browser.", func(execCtx any, args []valpkg.Value) valpkg.Value {
		ctx, errVal := webContext(execCtx)
		if ctx == nil {
			return errVal
		}
		id := ctx.SessionID()
		if id == "" {
			return valpkg.BoolVal(false)
		}
		webpkg.Sessions().Destroy(id)
		ctx.Response.AddCookie(webpkg.Cookie{
			Name:     webpkg.SessionCookieName,
			Value:    "",
			Path:     "/",
			MaxAge:   -1,
			HttpOnly: true,
			Secure:   ctx.Secure,
			SameSite: webpkg.SameSiteLax,
		})
		return valpkg.BoolVal(true)
	})

	// ---------------------------------------------------------------
	// HTML und Templates
	// ---------------------------------------------------------------

	stdlib.RegisterScoped(ns+".Render", "web", "templateText, data", "Rendert ein HTML-Template mit html/template. Dynamische Werte werden automatisch escaped.", func(execCtx any, args []valpkg.Value) valpkg.Value {
		if len(args) < 2 {
			return valpkg.ErrorVal("web.Render: Template und Daten benötigt")
		}
		var data any
		if args[1].Kind == valpkg.KindMap || args[1].Kind == valpkg.KindArr || args[1].Kind == valpkg.KindObj {
			data = stdlib.ValToInterface(args[1])
		}
		out, err := webpkg.Render(valpkg.ToString(args[0]), data)
		if err != nil {
			return valpkg.ErrorVal("web.Render: " + err.Error())
		}
		return valpkg.StrVal(out)
	})

	stdlib.RegisterScoped(ns+".RenderFile", "web", "path, data", "Rendert ein HTML-Template aus einer Datei mit html/template.", func(execCtx any, args []valpkg.Value) valpkg.Value {
		if len(args) < 2 {
			return valpkg.ErrorVal("web.RenderFile: Pfad und Daten benötigt")
		}
		path, errVal := absPathVal(valpkg.ToString(args[0]))
		if errVal != nil {
			return *errVal
		}
		var data any
		if args[1].Kind == valpkg.KindMap || args[1].Kind == valpkg.KindArr || args[1].Kind == valpkg.KindObj {
			data = stdlib.ValToInterface(args[1])
		}
		out, err := webpkg.RenderFile(path, data)
		if err != nil {
			return valpkg.ErrorVal("web.RenderFile: " + err.Error())
		}
		return valpkg.StrVal(out)
	})
}

func init() { initWebFunctions() }

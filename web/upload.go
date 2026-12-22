package web

import (
	"bytes"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// DefaultMaxUpload begrenzt ein einzelnes Feld oder eine einzelne Datei aus
// einem Multipart-Anfragetext, wenn kein eigener Wert angegeben ist.
const DefaultMaxUpload int64 = 8 << 20

// MaxMultipartParts begrenzt die Zahl der Formularfelder und Dateien pro
// Anfrage, damit viele winzige Teile keinen übermäßigen Zuordnungsaufwand
// verursachen.
const MaxMultipartParts = 1000

// Upload ist eine hochgeladene Datei. Der Inhalt liegt im Arbeitsspeicher;
// die Größe ist durch die Grenze des Hostprogramms begrenzt.
type Upload struct {
	Field       string
	Filename    string
	ContentType string
	Size        int64
	Data        []byte
}

// ParseMultipart wertet einen Anfragetext vom Typ multipart/form-data aus.
// Formularfelder landen in Form, Dateien in Files. Andere Inhaltstypen
// bleiben unberücksichtigt. maxMemory begrenzt Feld- und Dateigröße.
func (r *Request) ParseMultipart(maxMemory int64) error {
	if r == nil {
		return nil
	}
	ct := r.Header("Content-Type")
	if !strings.HasPrefix(strings.ToLower(ct), "multipart/form-data") {
		return nil
	}
	mediaType, params, err := mime.ParseMediaType(ct)
	if err != nil {
		return err
	}
	if !strings.EqualFold(mediaType, "multipart/form-data") {
		return nil
	}
	boundary := params["boundary"]
	if boundary == "" {
		return fmt.Errorf("multipart: boundary fehlt")
	}
	if maxMemory <= 0 {
		maxMemory = DefaultMaxUpload
	}
	if r.Form == nil {
		r.Form = url.Values{}
	}
	if r.Files == nil {
		r.Files = map[string][]*Upload{}
	}

	reader := multipart.NewReader(bytes.NewReader(r.Body), boundary)
	parts := 0
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		parts++
		if parts > MaxMultipartParts {
			_ = part.Close()
			return fmt.Errorf("multipart: mehr als %d Teile", MaxMultipartParts)
		}
		name := part.FormName()
		if name == "" {
			_ = part.Close()
			continue
		}
		data, err := io.ReadAll(io.LimitReader(part, maxMemory+1))
		filename := part.FileName()
		contentType := part.Header.Get("Content-Type")
		_ = part.Close()
		if err != nil {
			return err
		}
		if int64(len(data)) > maxMemory {
			return fmt.Errorf("multipart: %q überschreitet die Grenze von %d Bytes", name, maxMemory)
		}
		if filename == "" {
			r.Form[name] = append(r.Form[name], string(data))
			continue
		}
		r.Files[name] = append(r.Files[name], &Upload{
			Field:       name,
			Filename:    CleanFilename(filename),
			ContentType: contentType,
			Size:        int64(len(data)),
			Data:        data,
		})
	}
	return nil
}

// Upload liefert die erste hochgeladene Datei eines Felds.
func (r *Request) Upload(name string) *Upload {
	if r == nil {
		return nil
	}
	if list := r.Files[name]; len(list) > 0 {
		return list[0]
	}
	return nil
}

// CleanFilename entfernt Pfadanteile, Steuerzeichen und führende Punkte aus
// einem vom Browser gelieferten Dateinamen. Ein leerer oder unbrauchbarer
// Name wird zu "upload".
func CleanFilename(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	name = filepath.Base(name)
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, name)
	name = strings.TrimSpace(name)
	name = strings.TrimLeft(name, ".")
	if runtime.GOOS == "windows" {
		// Windows ignoriert abschließende Punkte und Leerzeichen und ordnet
		// reservierte Gerätenamen unabhängig vom Verzeichnis zu.
		name = strings.TrimRight(name, " .")
		if name == "" || name == "/" {
			return "upload"
		}
		if windowsReservedName(name) {
			return "upload" + filepath.Ext(name)
		}
	}
	if name == "" || name == "/" {
		return "upload"
	}
	return name
}

// windowsReservedName meldet, ob name unter Windows einen Gerätenamen
// bezeichnet (auch mit Erweiterung oder angehängten Leerzeichen).
func windowsReservedName(name string) bool {
	name = strings.TrimRight(name, " .")
	if name == "" {
		return false
	}
	if i := strings.IndexByte(name, '.'); i >= 0 {
		name = name[:i]
	}
	name = strings.TrimRight(name, " ")
	switch strings.ToUpper(name) {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$", "CLOCK$",
		"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		return true
	}
	return false
}

// SaveUpload schreibt eine hochgeladene Datei in dir. Ohne filename wird der
// bereinigte Name des Uploads verwendet. Existiert der Name bereits, wird ein
// Zähler angehängt; eine vorhandene Datei wird nie überschrieben. Der
// Rückgabewert ist der tatsächlich verwendete Dateiname.
func SaveUpload(u *Upload, dir, filename string) (string, error) {
	if u == nil {
		return "", fmt.Errorf("upload: keine Datei übergeben")
	}
	if dir == "" {
		dir = "."
	}
	if filename == "" {
		filename = u.Filename
	}
	name := CleanFilename(filename)

	absDir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(absDir, 0o755); err != nil {
		return "", err
	}
	target, err := filepath.Abs(filepath.Join(absDir, name))
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(absDir, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("upload: ungültiger Dateiname %q", filename)
	}

	return writeExclusive(target, u.Data)
}

// writeExclusive legt die Datei atomar mit exklusivem Erzeugen an und wählt
// bei einem Namenskonflikt einen freien Zählernamen. Ein vorhandener Eintrag
// wird dadurch auch bei parallelen Uploads nie überschrieben.
func writeExclusive(target string, data []byte) (string, error) {
	ext := filepath.Ext(target)
	base := strings.TrimSuffix(target, ext)
	for i := 0; i < 10000; i++ {
		candidate := target
		if i > 0 {
			candidate = fmt.Sprintf("%s-%d%s", base, i, ext)
		}
		f, err := os.OpenFile(candidate, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			if os.IsExist(err) {
				continue
			}
			return "", err
		}
		_, writeErr := f.Write(data)
		closeErr := f.Close()
		if writeErr == nil {
			writeErr = closeErr
		}
		if writeErr != nil {
			_ = os.Remove(candidate)
			return "", writeErr
		}
		return filepath.Base(candidate), nil
	}
	return "", fmt.Errorf("upload: kein freier Dateiname für %q", filepath.Base(target))
}

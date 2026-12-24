package logging

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"
)

// AccessLogName ist der Dateiname des Zugriffsprotokolls einer VBXW-Instanz.
const AccessLogName = "access.log"

// NewAccessLogger öffnet die Access-Logdatei (Elternverzeichnisse werden
// angelegt) und liefert einen slog-Logger sowie den Closer zum Freigeben der
// Datei. Das Format entspricht dem Key-Value-Format der allgemeinen
// Protokollierung; Zeitstempel werden einheitlich in UTC ausgegeben. Die
// optionale Rotation ist unabhängig von der allgemeinen Logrotation.
func NewAccessLogger(path string, rotation *Rotation) (*slog.Logger, io.Closer, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, nil, errors.New("Access-Logdateipfad fehlt")
	}
	var copied *Rotation
	if rotation != nil {
		value := *rotation
		if err := value.Validate(); err != nil {
			return nil, nil, fmt.Errorf("Rotation: %w", err)
		}
		copied = &value
	}
	writer, err := openRotatingFile(path, copied)
	if err != nil {
		return nil, nil, err
	}
	options := &slog.HandlerOptions{
		Level:       slog.LevelInfo,
		ReplaceAttr: utcTimeAttr,
	}
	return slog.New(slog.NewTextHandler(writer, options)), writer, nil
}

// utcTimeAttr gibt Zeitstempel im Access-Log einheitlich in UTC aus.
func utcTimeAttr(groups []string, attr slog.Attr) slog.Attr {
	if len(groups) == 0 && attr.Key == slog.TimeKey {
		if t, ok := attr.Value.Any().(time.Time); ok {
			return slog.Time(slog.TimeKey, t.UTC())
		}
	}
	return attr
}

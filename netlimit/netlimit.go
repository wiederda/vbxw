// Package netlimit begrenzt die Größe ausgehender HTTP-Antworten
// ausschließlich für VBXW.
//
// Die Richtlinie wird über den Ausführungskontext an die gemeinsamen
// net-Funktionen von VBX-Core gereicht. Ohne VBXW-Kontext bleibt das
// Verhalten von VBX-Core unverändert.
package netlimit

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

const (
	// DefaultMaxResponseSize ist die Standardgrenze für in den Speicher
	// gelesene HTTP-Antworten (10 MiB).
	DefaultMaxResponseSize = "10mb"

	// DefaultMaxDownloadSize ist die Standardgrenze für die Dateigröße von
	// net.Download (10 MiB).
	DefaultMaxDownloadSize = "10mb"
)

// Config entspricht security.net in der config.json. Die Größen können als
// Byte-Wert (JSON-Zahl oder Dezimalstring) oder mit den Einheiten b, kb, mb
// und gb angegeben werden; Groß-/Kleinschreibung spielt keine Rolle.
type Config struct {
	MaxResponseSize string `json:"max_response_size"`
	MaxDownloadSize string `json:"max_download_size"`
}

// DefaultConfig liefert die sicheren Standardwerte.
func DefaultConfig() Config {
	return Config{
		MaxResponseSize: DefaultMaxResponseSize,
		MaxDownloadSize: DefaultMaxDownloadSize,
	}
}

// UnmarshalJSON akzeptiert für beide Größenfelder JSON-Zahlen und Strings und
// lehnt unbekannte Felder ab. Nicht angegebene Felder behalten ihren bisherigen
// Wert (beim Laden den Standardwert).
func (c *Config) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	dec := json.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(&raw); err != nil {
		return err
	}
	for key, value := range raw {
		parsed, err := parseJSONScalar(value)
		if err != nil {
			return fmt.Errorf("%s: %w", key, err)
		}
		switch key {
		case "max_response_size":
			c.MaxResponseSize = parsed
		case "max_download_size":
			c.MaxDownloadSize = parsed
		default:
			return fmt.Errorf("json: unknown field %q", key)
		}
	}
	return nil
}

func parseJSONScalar(raw json.RawMessage) (string, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return "", errors.New("Wert fehlt")
	}
	if trimmed[0] == '"' {
		var text string
		if err := json.Unmarshal(trimmed, &text); err != nil {
			return "", err
		}
		return text, nil
	}
	if len(trimmed) > 0 && (trimmed[0] == '-' || (trimmed[0] >= '0' && trimmed[0] <= '9')) {
		text := string(trimmed)
		if _, err := strconv.ParseInt(text, 10, 64); err != nil {
			return "", fmt.Errorf("ungültiger Größenwert %s", text)
		}
		return text, nil
	}
	return "", fmt.Errorf("erwartet Zahl oder Zeichenkette, erhalten %s", string(trimmed))
}

// ParseSize übersetzt einen Byte-Wert oder eine Angabe mit Einheit
// (b, kb, mb, gb) in Bytes. Der Wert muss positiv sein.
func ParseSize(text string) (int64, error) {
	raw := strings.TrimSpace(text)
	if raw == "" {
		return 0, errors.New("Größenangabe fehlt")
	}
	i := 0
	for i < len(raw) && raw[i] >= '0' && raw[i] <= '9' {
		i++
	}
	if i == 0 {
		return 0, fmt.Errorf("ungültige Größenangabe %q", text)
	}
	number := raw[:i]
	unit := strings.ToLower(strings.TrimSpace(raw[i:]))

	value, err := strconv.ParseUint(number, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("ungültige Größenangabe %q", text)
	}
	if value == 0 {
		return 0, errors.New("Größe muss größer als 0 sein")
	}

	var multiplier uint64
	switch unit {
	case "", "b":
		multiplier = 1
	case "kb":
		multiplier = 1024
	case "mb":
		multiplier = 1024 * 1024
	case "gb":
		multiplier = 1024 * 1024 * 1024
	default:
		return 0, fmt.Errorf("ungültige Einheit %q (erwartet: b, kb, mb oder gb)", unit)
	}
	if value > uint64(math.MaxInt64)/multiplier {
		return 0, fmt.Errorf("Größenangabe %q ist zu groß", text)
	}
	return int64(value * multiplier), nil
}

// Policy hält die geprüften Größengrenzen einer VBXW-Instanz.
type Policy struct {
	maxResponseSize int64
	maxDownloadSize int64
}

// NewPolicy validiert die Konfiguration und erzeugt die Richtlinie.
func NewPolicy(cfg Config) (*Policy, error) {
	response, err := ParseSize(cfg.MaxResponseSize)
	if err != nil {
		return nil, fmt.Errorf("max_response_size: %w", err)
	}
	download, err := ParseSize(cfg.MaxDownloadSize)
	if err != nil {
		return nil, fmt.Errorf("max_download_size: %w", err)
	}
	return &Policy{maxResponseSize: response, maxDownloadSize: download}, nil
}

// MaxResponseSize liefert die Grenze für in den Speicher gelesene
// HTTP-Antworten in Bytes.
func (p *Policy) MaxResponseSize() int64 {
	if p == nil {
		return 0
	}
	return p.maxResponseSize
}

// MaxDownloadSize liefert die Grenze für net.Download in Bytes.
func (p *Policy) MaxDownloadSize() int64 {
	if p == nil {
		return 0
	}
	return p.maxDownloadSize
}

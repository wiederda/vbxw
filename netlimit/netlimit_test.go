package netlimit

import (
	"encoding/json"
	"testing"
)

func TestParseSize(t *testing.T) {
	valid := map[string]int64{
		"1":      1,
		"1024":   1024,
		"1b":     1,
		"1024B":  1024,
		"1kb":    1024,
		"1 KB":   1024,
		"2Mb":    2 * 1024 * 1024,
		"10mb":   10 * 1024 * 1024,
		"1gb":    1024 * 1024 * 1024,
		" 2 gb ": 2 * 1024 * 1024 * 1024,
		"0010mb": 10 * 1024 * 1024,
	}
	for text, want := range valid {
		got, err := ParseSize(text)
		if err != nil {
			t.Errorf("ParseSize(%q): %v", text, err)
			continue
		}
		if got != want {
			t.Errorf("ParseSize(%q) = %d, want %d", text, got, want)
		}
	}

	invalid := []string{
		"", " ", "0", "0b", "0kb", "-1", "-1mb", "1.5mb", "+1kb",
		"1tb", "1kib", "mb", "1mbx", "abc", "9999999999999999999999gb",
		"9223372036854775808",
	}
	for _, text := range invalid {
		if got, err := ParseSize(text); err == nil {
			t.Errorf("ParseSize(%q) = %d wurde akzeptiert", text, got)
		}
	}
}

func TestConfigJSONAcceptsStringAndNumber(t *testing.T) {
	cfg := DefaultConfig()
	if err := json.Unmarshal([]byte(`{"max_response_size": 2048, "max_download_size": "3MB"}`), &cfg); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if cfg.MaxResponseSize != "2048" || cfg.MaxDownloadSize != "3MB" {
		t.Fatalf("Config = %+v", cfg)
	}

	partial := DefaultConfig()
	if err := json.Unmarshal([]byte(`{"max_response_size": "2kb"}`), &partial); err != nil {
		t.Fatalf("partielles Unmarshal: %v", err)
	}
	if partial.MaxResponseSize != "2kb" || partial.MaxDownloadSize != DefaultMaxDownloadSize {
		t.Fatalf("partielle Config = %+v", partial)
	}

	for _, raw := range []string{`{"unbekannt": "1kb"}`, `{"max_response_size": null}`, `{"max_response_size": true}`} {
		cfg := DefaultConfig()
		if err := json.Unmarshal([]byte(raw), &cfg); err == nil {
			t.Errorf("ungültige Konfiguration %s wurde akzeptiert: %+v", raw, cfg)
		}
	}
}

func TestPolicyDefaultsAndInvalidValues(t *testing.T) {
	p, err := NewPolicy(DefaultConfig())
	if err != nil {
		t.Fatalf("Default-Policy: %v", err)
	}
	if got := p.MaxResponseSize(); got != 10*1024*1024 {
		t.Errorf("MaxResponseSize = %d", got)
	}
	if got := p.MaxDownloadSize(); got != 10*1024*1024 {
		t.Errorf("MaxDownloadSize = %d", got)
	}

	for _, cfg := range []Config{
		{MaxResponseSize: "", MaxDownloadSize: "10mb"},
		{MaxResponseSize: "-1", MaxDownloadSize: "10mb"},
		{MaxResponseSize: "1mb", MaxDownloadSize: "0"},
		{MaxResponseSize: "1mb", MaxDownloadSize: "1tb"},
	} {
		if _, err := NewPolicy(cfg); err == nil {
			t.Errorf("ungültige Konfiguration %+v wurde akzeptiert", cfg)
		}
	}
}

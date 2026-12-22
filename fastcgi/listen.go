package fastcgi

import (
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
)

// DefaultSocketMode gilt für selbst angelegte Unix-Sockets, wenn keine
// abweichenden Rechte angegeben sind.
const DefaultSocketMode os.FileMode = 0o600

// ListenConfig beschreibt einen selbst anzulegenden FastCGI-Listener.
type ListenConfig struct {
	// Network ist "unix" oder "tcp". "inherit" wird vom Startprogramm über
	// Inherited bedient.
	Network string

	// Address ist der Socket-Pfad (unix) oder host:port (tcp).
	Address string

	// SocketMode legt die Dateirechte eines Unix-Sockets fest. Null bedeutet
	// 0600.
	SocketMode os.FileMode
}

// Listen öffnet einen FastCGI-Listener. TCP wird ausschließlich an
// Loopback-Adressen gebunden; Unix-Sockets erhalten die angegebenen Rechte.
// Ein vorhandener, nicht mehr aktiver Socket wird entfernt, eine belegte
// Adresse führt zu einem Fehler. Eine vorhandene Datei, die kein Socket ist,
// wird nicht verändert.
func Listen(cfg ListenConfig) (net.Listener, error) {
	switch strings.ToLower(strings.TrimSpace(cfg.Network)) {
	case "unix":
		return listenUnix(cfg.Address, cfg.SocketMode)
	case "tcp":
		return listenTCP(cfg.Address)
	default:
		return nil, fmt.Errorf("fastcgi: unbekanntes Netzwerk %q (erwartet: unix oder tcp)", cfg.Network)
	}
}

// Inherited übernimmt einen bereits geöffneten Listener aus einer Datei,
// üblicherweise os.Stdin bei Apache fcgistarter oder systemd.
func Inherited(file *os.File) (net.Listener, error) {
	if file == nil {
		return nil, errors.New("fastcgi: Datei für übergebenen Listener fehlt")
	}
	ln, err := net.FileListener(file)
	if err != nil {
		return nil, fmt.Errorf("fastcgi: Listener von stdin: %w", err)
	}
	return ln, nil
}

func listenUnix(address string, mode os.FileMode) (net.Listener, error) {
	address = strings.TrimSpace(address)
	if address == "" {
		return nil, errors.New("fastcgi: Unix-Socket-Pfad fehlt")
	}
	if mode == 0 {
		mode = DefaultSocketMode
	}
	if mode&0o600 != 0o600 || mode&0o111 != 0 || mode&0o007 != 0 {
		return nil, fmt.Errorf("fastcgi: ungültige Socket-Rechte %#o (erwartet z. B. 0600 oder 0660)", mode)
	}
	if err := clearStaleSocket(address); err != nil {
		return nil, err
	}
	ln, err := net.Listen("unix", address)
	if err != nil {
		return nil, fmt.Errorf("fastcgi: Unix-Socket %s: %w", address, err)
	}
	if err := os.Chmod(address, mode); err != nil {
		_ = ln.Close()
		return nil, fmt.Errorf("fastcgi: Rechte für Unix-Socket %s: %w", address, err)
	}
	return ln, nil
}

// clearStaleSocket prüft einen vorhandenen Socket-Pfad. Ein aktiver Socket
// gilt als belegt; ein verwaister Socket wird entfernt. Andere Dateitypen
// werden nicht angerührt.
func clearStaleSocket(address string) error {
	info, err := os.Lstat(address)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("fastcgi: Socket-Pfad %s prüfen: %w", address, err)
	}
	if info.Mode()&os.ModeSocket == 0 {
		return fmt.Errorf("fastcgi: %s existiert bereits und ist kein Socket", address)
	}
	conn, dialErr := net.DialTimeout("unix", address, 200*time.Millisecond)
	if dialErr == nil {
		_ = conn.Close()
		return fmt.Errorf("fastcgi: Unix-Socket %s ist bereits belegt", address)
	}
	if err := os.Remove(address); err != nil {
		return fmt.Errorf("fastcgi: verwaisten Unix-Socket %s entfernen: %w", address, err)
	}
	return nil
}

func listenTCP(address string) (net.Listener, error) {
	address = strings.TrimSpace(address)
	host, portText, err := net.SplitHostPort(address)
	if err != nil {
		return nil, fmt.Errorf("fastcgi: TCP-Adresse %q: %w", address, err)
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return nil, fmt.Errorf("fastcgi: TCP-Adresse %q muss an Loopback binden (127.0.0.0/8 oder ::1)", address)
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 0 || port > 65535 {
		return nil, fmt.Errorf("fastcgi: TCP-Adresse %q hat keine gültige Portnummer", address)
	}
	ln, err := net.Listen("tcp", address)
	if err != nil {
		return nil, fmt.Errorf("fastcgi: TCP %s: %w", address, err)
	}
	return ln, nil
}

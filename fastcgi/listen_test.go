package fastcgi

import (
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// shortSocketPath liefert einen kurzen Unix-Socket-Pfad, damit die
// Pfadlängenbegrenzung des Betriebssystems nicht erreicht wird.
func shortSocketPath(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "vfc")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return filepath.Join(dir, "s.sock")
}

func TestListenUnix(t *testing.T) {
	path := shortSocketPath(t)
	listener, err := Listen(ListenConfig{Network: "unix", Address: path})
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	defer listener.Close()

	if got := listener.Addr().Network(); got != "unix" {
		t.Errorf("Netzwerk = %q", got)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("Stat: %v", err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Errorf("Rechte = %#o, want 0600", info.Mode().Perm())
		}
	}
	conn, err := net.Dial("unix", path)
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	_ = conn.Close()

	if err := listener.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Errorf("Socket-Datei wurde nicht entfernt: %v", err)
	}
}

func TestListenUnixCustomMode(t *testing.T) {
	path := shortSocketPath(t)
	listener, err := Listen(ListenConfig{Network: "unix", Address: path, SocketMode: 0o660})
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	defer listener.Close()
	if runtime.GOOS == "windows" {
		return
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if info.Mode().Perm() != 0o660 {
		t.Errorf("Rechte = %#o, want 0660", info.Mode().Perm())
	}
}

func TestListenUnixRejectsUnsafeMode(t *testing.T) {
	for _, mode := range []os.FileMode{0o644, 0o601, 0o400, 0o666} {
		path := shortSocketPath(t)
		if _, err := Listen(ListenConfig{Network: "unix", Address: path, SocketMode: mode}); err == nil {
			t.Errorf("Modus %#o wurde akzeptiert", mode)
		}
	}
}

func TestListenUnixRejectsExistingFile(t *testing.T) {
	path := shortSocketPath(t)
	if err := os.WriteFile(path, []byte("behalten"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Listen(ListenConfig{Network: "unix", Address: path}); err == nil {
		t.Fatal("vorhandene Datei wurde als Socket akzeptiert")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("Datei wurde entfernt: %v", err)
	}
	if string(data) != "behalten" {
		t.Errorf("Inhalt = %q", data)
	}
}

func TestListenUnixRejectsBusySocket(t *testing.T) {
	path := shortSocketPath(t)
	first, err := Listen(ListenConfig{Network: "unix", Address: path})
	if err != nil {
		t.Fatalf("erstes Listen: %v", err)
	}
	defer first.Close()

	if _, err := Listen(ListenConfig{Network: "unix", Address: path}); err == nil {
		t.Fatal("belegter Socket wurde erneut gebunden")
	} else if !strings.Contains(err.Error(), "belegt") {
		t.Errorf("Fehlermeldung = %q", err)
	}
	conn, err := net.Dial("unix", path)
	if err != nil {
		t.Fatalf("erster Socket nicht mehr erreichbar: %v", err)
	}
	_ = conn.Close()
}

func TestListenUnixRemovesStaleSocket(t *testing.T) {
	path := shortSocketPath(t)
	old, err := net.Listen("unix", path)
	if err != nil {
		t.Fatalf("alten Socket anlegen: %v", err)
	}
	old.(*net.UnixListener).SetUnlinkOnClose(false)
	if err := old.Close(); err != nil {
		t.Fatalf("alten Socket schließen: %v", err)
	}
	if _, err := os.Lstat(path); err != nil {
		t.Fatalf("verwaister Socket fehlt: %v", err)
	}

	listener, err := Listen(ListenConfig{Network: "unix", Address: path})
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	defer listener.Close()
	conn, err := net.Dial("unix", path)
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	_ = conn.Close()
}

func TestListenTCPLoopback(t *testing.T) {
	listener, err := Listen(ListenConfig{Network: "tcp", Address: "127.0.0.1:0"})
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	defer listener.Close()
	conn, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	_ = conn.Close()
}

func TestListenTCPRejectsNonLoopback(t *testing.T) {
	for _, address := range []string{
		"0.0.0.0:9000",
		"[::]:9000",
		"192.168.1.10:9000",
		"localhost:9000",
		"127.0.0.1",
		"127.0.0.1:70000",
	} {
		if _, err := Listen(ListenConfig{Network: "tcp", Address: address}); err == nil {
			t.Errorf("Adresse %q wurde akzeptiert", address)
		}
	}
}

func TestListenTCPRejectsBusyPort(t *testing.T) {
	first, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	if _, err := Listen(ListenConfig{Network: "tcp", Address: first.Addr().String()}); err == nil {
		t.Fatal("belegter Port wurde erneut gebunden")
	}
}

func TestListenUnknownNetwork(t *testing.T) {
	if _, err := Listen(ListenConfig{Network: "udp", Address: "127.0.0.1:0"}); err == nil {
		t.Fatal("unbekanntes Netzwerk wurde akzeptiert")
	}
}

func TestInherited(t *testing.T) {
	if _, err := Inherited(nil); err == nil {
		t.Fatal("nil-Datei wurde akzeptiert")
	}
	tcpListener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer tcpListener.Close()
	file, err := tcpListener.(*net.TCPListener).File()
	if err != nil {
		t.Fatalf("File: %v", err)
	}
	defer file.Close()
	inherited, err := Inherited(file)
	if err != nil {
		t.Fatalf("Inherited: %v", err)
	}
	defer inherited.Close()
	if inherited.Addr().String() != tcpListener.Addr().String() {
		t.Errorf("Adresse = %q, want %q", inherited.Addr(), tcpListener.Addr())
	}
}

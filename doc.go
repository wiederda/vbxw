// Package vbxw ist die HTTP-Grundlage des VBX-Webframeworks.
//
// Das Paket stellt einen eigenständigen Webserver bereit: Konfiguration,
// Start und geordnetes Beenden, Routing, statische Dateien, Fehlerbehandlung
// und Middleware. Es ist unabhängig von VBXD und kennt dessen API-Modul
// nicht.
//
// Die Verarbeitung eingebetteten VBX-Codes liegt bewusst in einem eigenen
// Paket (vbxw/vbxhtml), damit der Serverkern ohne VM und ohne
// Standardbibliothek testbar bleibt. Der Befehl cmd/vbxw verbindet beide
// Teile.
package vbxw

// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

//go:build !windows

package plataforma

import "os"

// Fuera de Windows solo está lo que usa la herramienta de pruebas.

// Personal es la carpeta personal del usuario.
func Personal() string {
	p, _ := os.UserHomeDir()
	return p
}

// Dispositivo es el nombre con el que este equipo sale en la web.
func Dispositivo() string {
	n, _ := os.Hostname()
	return "Pruebas · " + n
}

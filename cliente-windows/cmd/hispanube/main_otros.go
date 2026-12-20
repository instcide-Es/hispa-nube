// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

//go:build !windows

// El cliente de bandeja es solo para Windows. Para probar el núcleo en Linux está hn-prueba.
package main

import "fmt"

func main() {
	fmt.Println("Este programa es solo para Windows. Para probar el protocolo, usa cmd/hn-prueba.")
}

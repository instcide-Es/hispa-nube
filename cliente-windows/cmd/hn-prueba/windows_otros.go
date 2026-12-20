// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

//go:build !windows

package main

import "fmt"

func autopruebaWindows(dir string) int {
	fmt.Println("La autoprueba de Windows solo se puede hacer en Windows (hn-prueba.exe … windows).")
	return 2
}

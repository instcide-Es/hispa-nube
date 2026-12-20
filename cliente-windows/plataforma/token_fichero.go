// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package plataforma

import (
	"errors"
	"os"
	"strings"

	"hispanube/cliente-windows/nucleo"
)

// AlmacenFichero guarda el token EN CLARO en un fichero solo legible por su dueño. Es solo para
// la herramienta de pruebas (hn-prueba), que corre en Linux donde no hay DPAPI. El cliente de
// Windows usa AlmacenDPAPI.
type AlmacenFichero struct {
	Ruta string
}

func (a AlmacenFichero) Leer() (string, error) {
	b, err := os.ReadFile(a.Ruta)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	return strings.TrimSpace(string(b)), err
}

func (a AlmacenFichero) Guardar(token string) error {
	return nucleo.EscribirAtomico(a.Ruta, []byte(token), 0o600)
}

func (a AlmacenFichero) Borrar() error {
	err := os.Remove(a.Ruta)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

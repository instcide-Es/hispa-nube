// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Paquete contrasenas: política de contraseñas, al estilo de ClicGest pero con LISTA LOCAL
// (nada se consulta a servicios de terceros; todo se queda en la Pi).
//
// Reglas:
//   - longitud mínima,
//   - no puede ser el propio nombre de acceso,
//   - no puede estar en la lista local de contraseñas filtradas/débiles.
package contrasenas

import (
	_ "embed"
	"errors"
	"strings"
)

// LargoMinimo es la longitud mínima exigida.
const LargoMinimo = 10

//go:embed lista_filtradas.txt
var listaBruta string

// filtradas es el conjunto de contraseñas prohibidas (en minúsculas), cargado una sola vez.
var filtradas = cargarLista()

func cargarLista() map[string]struct{} {
	m := make(map[string]struct{})
	for _, l := range strings.Split(listaBruta, "\n") {
		l = strings.TrimSpace(strings.ToLower(l))
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		m[l] = struct{}{}
	}
	return m
}

// EsFiltrada indica si la contraseña está en la lista local de filtradas/débiles.
func EsFiltrada(contrasena string) bool {
	_, hay := filtradas[strings.ToLower(strings.TrimSpace(contrasena))]
	return hay
}

// Validar aplica toda la política. Devuelve un error con un mensaje claro en español si no pasa.
func Validar(usuario, contrasena string) error {
	if len([]rune(contrasena)) < LargoMinimo {
		return errors.New("la contraseña es demasiado corta (mínimo " + itoa(LargoMinimo) + " caracteres)")
	}
	if strings.EqualFold(strings.TrimSpace(contrasena), strings.TrimSpace(usuario)) {
		return errors.New("la contraseña no puede ser igual que el nombre de acceso")
	}
	if EsFiltrada(contrasena) {
		return errors.New("esa contraseña es demasiado común o ha aparecido en filtraciones; elige otra")
	}
	return nil
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

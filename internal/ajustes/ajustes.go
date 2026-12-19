// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Paquete ajustes: lee y escribe los ajustes globales del servidor (tabla ajustes, clave/valor).
// Son cosas que el ADMINISTRADOR puede cambiar desde la web sin tocar el fichero de configuración:
// los días de la papelera, si se exige el segundo factor, cuántas versiones se guardan, etc.
package ajustes

import (
	"context"
	"database/sql"
	"strconv"
)

// Claves conocidas (para no escribirlas sueltas por el código).
const (
	PapeleraDias  = "papelera_dias"
	Exigir2FA     = "exigir_2fa"
	VersionesMax  = "versiones_max"
	VersionesDias = "versiones_dias"
)

// Entero devuelve el valor entero de un ajuste, o pordefecto si no está o no es un número.
func Entero(ctx context.Context, bd *sql.DB, clave string, pordefecto int) int {
	var v string
	err := bd.QueryRowContext(ctx, `SELECT valor FROM ajustes WHERE clave = ?`, clave).Scan(&v)
	if err != nil {
		return pordefecto
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return pordefecto
	}
	return n
}

// Bool devuelve true si el ajuste vale "1".
func Bool(ctx context.Context, bd *sql.DB, clave string) bool {
	return Entero(ctx, bd, clave, 0) == 1
}

// FijarEntero guarda (o crea) un ajuste entero.
func FijarEntero(ctx context.Context, bd *sql.DB, clave string, valor int) error {
	_, err := bd.ExecContext(ctx,
		`INSERT INTO ajustes (clave, valor) VALUES (?, ?)
		 ON CONFLICT(clave) DO UPDATE SET valor = excluded.valor`,
		clave, strconv.Itoa(valor))
	return err
}

// FijarBool guarda un ajuste booleano (1/0).
func FijarBool(ctx context.Context, bd *sql.DB, clave string, valor bool) error {
	n := 0
	if valor {
		n = 1
	}
	return FijarEntero(ctx, bd, clave, n)
}

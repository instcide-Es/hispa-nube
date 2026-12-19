// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Paquete grupos: grupos de usuarios y a quién contienen. Es la base para «compartir con un
// grupo» (fase posterior); de momento el panel de administración solo los crea, edita y asigna.
package grupos

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// Grupo es un grupo con su número de miembros.
type Grupo struct {
	ID          int64
	Nombre      string
	Creado      string
	NumMiembros int
}

// Miembro es un usuario visto desde un grupo (datos mínimos, sin depender del paquete usuarios).
type Miembro struct {
	ID      int64
	Usuario string
	Nombre  string
}

// Listar devuelve todos los grupos con su número de miembros (orden alfabético).
func Listar(ctx context.Context, bd *sql.DB) ([]Grupo, error) {
	filas, err := bd.QueryContext(ctx,
		`SELECT g.id, g.nombre, g.creado,
		        (SELECT COUNT(*) FROM grupo_usuarios gu WHERE gu.grupo_id = g.id)
		   FROM grupos g ORDER BY g.nombre COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer filas.Close()
	var out []Grupo
	for filas.Next() {
		var g Grupo
		if err := filas.Scan(&g.ID, &g.Nombre, &g.Creado, &g.NumMiembros); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, filas.Err()
}

// Crear da de alta un grupo. Devuelve su id.
func Crear(ctx context.Context, bd *sql.DB, nombre string) (int64, error) {
	nombre = strings.TrimSpace(nombre)
	if nombre == "" {
		return 0, errors.New("el nombre del grupo no puede estar vacío")
	}
	res, err := bd.ExecContext(ctx, `INSERT INTO grupos (nombre) VALUES (?)`, nombre)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return 0, errors.New("ya hay un grupo con ese nombre")
		}
		return 0, err
	}
	return res.LastInsertId()
}

// Renombrar cambia el nombre de un grupo.
func Renombrar(ctx context.Context, bd *sql.DB, id int64, nombre string) error {
	nombre = strings.TrimSpace(nombre)
	if nombre == "" {
		return errors.New("el nombre del grupo no puede estar vacío")
	}
	_, err := bd.ExecContext(ctx, `UPDATE grupos SET nombre = ? WHERE id = ?`, nombre, id)
	if err != nil && strings.Contains(strings.ToLower(err.Error()), "unique") {
		return errors.New("ya hay un grupo con ese nombre")
	}
	return err
}

// Borrar elimina un grupo (y sus asignaciones por la clave foránea en cascada).
func Borrar(ctx context.Context, bd *sql.DB, id int64) error {
	_, err := bd.ExecContext(ctx, `DELETE FROM grupos WHERE id = ?`, id)
	return err
}

// Miembros devuelve los usuarios del grupo (orden alfabético).
func Miembros(ctx context.Context, bd *sql.DB, grupoID int64) ([]Miembro, error) {
	return consultarMiembros(ctx, bd,
		`SELECT u.id, u.usuario, u.nombre
		   FROM grupo_usuarios gu JOIN usuarios u ON u.id = gu.usuario_id
		  WHERE gu.grupo_id = ? ORDER BY u.usuario COLLATE NOCASE`, grupoID)
}

// NoMiembros devuelve los usuarios que NO están en el grupo (para el desplegable de «añadir»).
func NoMiembros(ctx context.Context, bd *sql.DB, grupoID int64) ([]Miembro, error) {
	return consultarMiembros(ctx, bd,
		`SELECT u.id, u.usuario, u.nombre FROM usuarios u
		  WHERE u.id NOT IN (SELECT usuario_id FROM grupo_usuarios WHERE grupo_id = ?)
		  ORDER BY u.usuario COLLATE NOCASE`, grupoID)
}

// Asignar añade un usuario a un grupo (idempotente).
func Asignar(ctx context.Context, bd *sql.DB, grupoID, usuarioID int64) error {
	_, err := bd.ExecContext(ctx,
		`INSERT OR IGNORE INTO grupo_usuarios (grupo_id, usuario_id) VALUES (?, ?)`, grupoID, usuarioID)
	return err
}

// Quitar saca a un usuario de un grupo.
func Quitar(ctx context.Context, bd *sql.DB, grupoID, usuarioID int64) error {
	_, err := bd.ExecContext(ctx,
		`DELETE FROM grupo_usuarios WHERE grupo_id = ? AND usuario_id = ?`, grupoID, usuarioID)
	return err
}

func consultarMiembros(ctx context.Context, bd *sql.DB, consulta string, args ...any) ([]Miembro, error) {
	filas, err := bd.QueryContext(ctx, consulta, args...)
	if err != nil {
		return nil, fmt.Errorf("consultar miembros: %w", err)
	}
	defer filas.Close()
	var out []Miembro
	for filas.Next() {
		var m Miembro
		if err := filas.Scan(&m.ID, &m.Usuario, &m.Nombre); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, filas.Err()
}

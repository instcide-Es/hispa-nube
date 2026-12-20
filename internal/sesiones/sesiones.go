// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Paquete sesiones: sesiones de acceso guardadas en la base de datos. La cookie del navegador
// solo lleva un identificador aleatorio y opaco; no se puede falsificar ni leer nada de ella.
package sesiones

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"time"
)

// Duracion es cuánto vale una sesión sin usarse (se renueva en cada visita).
const Duracion = 30 * 24 * time.Hour // un mes

// Sesion es una sesión activa.
type Sesion struct {
	ID        string
	UsuarioID int64
}

// Resumen es una sesión para listarla en «Mis dispositivos» (sin exponer nada sensible salvo el
// propio identificador, que ya es del usuario y viaja por HTTPS).
type Resumen struct {
	ID     string
	Creada string
	Vista  string
}

// idAleatorio genera un identificador opaco de 256 bits (base64 url-safe).
func idAleatorio() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// Crear abre una sesión nueva para el usuario y devuelve su identificador.
func Crear(ctx context.Context, bd *sql.DB, usuarioID int64) (string, error) {
	id, err := idAleatorio()
	if err != nil {
		return "", fmt.Errorf("generar id de sesión: %w", err)
	}
	expira := time.Now().UTC().Add(Duracion).Format(time.RFC3339)
	_, err = bd.ExecContext(ctx,
		`INSERT INTO sesiones (id, usuario_id, expira) VALUES (?, ?, ?)`,
		id, usuarioID, expira)
	if err != nil {
		return "", fmt.Errorf("guardar sesión: %w", err)
	}
	return id, nil
}

// Obtener devuelve la sesión si existe y no ha caducado, y renueva su caducidad (sesión
// deslizante). Devuelve (nil, nil) si no vale.
func Obtener(ctx context.Context, bd *sql.DB, id string) (*Sesion, error) {
	if id == "" {
		return nil, nil
	}
	var s Sesion
	var expira string
	err := bd.QueryRowContext(ctx,
		`SELECT id, usuario_id, expira FROM sesiones WHERE id = ?`, id).
		Scan(&s.ID, &s.UsuarioID, &expira)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	t, err := time.Parse(time.RFC3339, expira)
	if err == nil && time.Now().After(t) {
		_ = Borrar(ctx, bd, id) // caducada: fuera
		return nil, nil
	}
	// Renovar (sesión deslizante). Si falla, no es grave: la sesión sigue valiendo.
	nueva := time.Now().UTC().Add(Duracion).Format(time.RFC3339)
	_, _ = bd.ExecContext(ctx,
		`UPDATE sesiones SET vista = strftime('%Y-%m-%dT%H:%M:%SZ','now'), expira = ? WHERE id = ?`,
		nueva, id)
	return &s, nil
}

// Borrar cierra (elimina) una sesión.
func Borrar(ctx context.Context, bd *sql.DB, id string) error {
	if id == "" {
		return nil
	}
	_, err := bd.ExecContext(ctx, `DELETE FROM sesiones WHERE id = ?`, id)
	return err
}

// ListarDeUsuario devuelve las sesiones vigentes del usuario (la más reciente primero), para la
// página «Mis dispositivos / sesiones».
func ListarDeUsuario(ctx context.Context, bd *sql.DB, usuarioID int64) ([]Resumen, error) {
	filas, err := bd.QueryContext(ctx,
		`SELECT id, creada, vista FROM sesiones WHERE usuario_id = ? ORDER BY vista DESC`, usuarioID)
	if err != nil {
		return nil, err
	}
	defer filas.Close()
	var out []Resumen
	for filas.Next() {
		var r Resumen
		if err := filas.Scan(&r.ID, &r.Creada, &r.Vista); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, filas.Err()
}

// BorrarDeUsuario cierra TODAS las sesiones de un usuario (al deshabilitar la cuenta, al cambiar
// la contraseña o al pulsar «cerrar todas las sesiones»).
func BorrarDeUsuario(ctx context.Context, bd *sql.DB, usuarioID int64) error {
	_, err := bd.ExecContext(ctx, `DELETE FROM sesiones WHERE usuario_id = ?`, usuarioID)
	return err
}

// BorrarDeUsuarioExcepto cierra todas las sesiones del usuario MENOS la indicada (la de este
// navegador): «cerrar las demás sesiones».
func BorrarDeUsuarioExcepto(ctx context.Context, bd *sql.DB, usuarioID int64, exceptoID string) error {
	_, err := bd.ExecContext(ctx,
		`DELETE FROM sesiones WHERE usuario_id = ? AND id <> ?`, usuarioID, exceptoID)
	return err
}

// BorrarUnaDeUsuario cierra una sesión concreta, comprobando que sea del propio usuario (que no se
// pueda cerrar la de otro teniendo su identificador por casualidad).
func BorrarUnaDeUsuario(ctx context.Context, bd *sql.DB, usuarioID int64, id string) error {
	_, err := bd.ExecContext(ctx,
		`DELETE FROM sesiones WHERE usuario_id = ? AND id = ?`, usuarioID, id)
	return err
}

// LimpiarCaducadas borra las sesiones que ya caducaron (mantenimiento periódico).
func LimpiarCaducadas(ctx context.Context, bd *sql.DB) error {
	_, err := bd.ExecContext(ctx,
		`DELETE FROM sesiones WHERE expira < ?`, time.Now().UTC().Format(time.RFC3339))
	return err
}

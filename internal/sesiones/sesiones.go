// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Paquete sesiones: sesiones de acceso guardadas en la base de datos. La cookie del navegador
// lleva un identificador aleatorio y opaco; en la base NO se guarda ese valor en claro, solo su
// sha256 (como las fichas de la app): quien lea la base no obtiene sesiones vivas (R-1). Para la
// pantalla «Mis dispositivos y sesiones» cada sesión tiene un IDENTIFICADOR PÚBLICO (un prefijo del
// hash) con el que se lista y se cierra, de modo que el valor de la cookie nunca aparece en el
// HTML, ni en una URL, ni en el registro.
package sesiones

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Duracion es cuánto vale una sesión sin usarse (se renueva en cada visita).
const Duracion = 30 * 24 * time.Hour // un mes

// largoPublico es cuántos caracteres hex del hash forman el identificador público de la sesión.
// 16 hex = 64 bits: único de sobra entre las pocas sesiones de una persona, y como es un trozo del
// HASH (no del valor de la cookie) no sirve para suplantar a nadie aunque se vea.
const largoPublico = 16

// Sesion es una sesión activa ya resuelta.
type Sesion struct {
	UsuarioID int64
}

// Resumen es una sesión para listarla en «Mis dispositivos». Publico es el identificador con el
// que el usuario la cierra; NUNCA es el valor de la cookie.
type Resumen struct {
	Publico string
	Creada  string
	Vista   string
}

// hashID devuelve el sha256 (hex) del valor de la cookie. Es lo único que viaja a la base.
func hashID(valorCookie string) string {
	suma := sha256.Sum256([]byte(valorCookie))
	return hex.EncodeToString(suma[:])
}

// publicoDe recorta el hash a su identificador público.
func publicoDe(hash string) string {
	if len(hash) >= largoPublico {
		return hash[:largoPublico]
	}
	return hash
}

// PublicoDeCookie da el identificador público de la sesión de una cookie (para marcar «este
// dispositivo» y para saber si la que se cierra es la actual), sin exponer la cookie.
func PublicoDeCookie(valorCookie string) string {
	if valorCookie == "" {
		return ""
	}
	return publicoDe(hashID(valorCookie))
}

// idAleatorio genera el valor OPACO de la cookie (256 bits, base64 url-safe).
func idAleatorio() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// Crear abre una sesión nueva para el usuario y devuelve el VALOR DE LA COOKIE (en claro, para
// ponerla en el navegador). En la base solo se guarda su sha256.
func Crear(ctx context.Context, bd *sql.DB, usuarioID int64) (string, error) {
	valor, err := idAleatorio()
	if err != nil {
		return "", fmt.Errorf("generar id de sesión: %w", err)
	}
	expira := time.Now().UTC().Add(Duracion).Format(time.RFC3339)
	_, err = bd.ExecContext(ctx,
		`INSERT INTO sesiones (id, usuario_id, expira) VALUES (?, ?, ?)`,
		hashID(valor), usuarioID, expira)
	if err != nil {
		return "", fmt.Errorf("guardar sesión: %w", err)
	}
	return valor, nil
}

// Obtener devuelve la sesión (buscando por el HASH de la cookie) si existe y no ha caducado, y
// renueva su caducidad (sesión deslizante). Devuelve (nil, nil) si no vale.
func Obtener(ctx context.Context, bd *sql.DB, valorCookie string) (*Sesion, error) {
	if valorCookie == "" {
		return nil, nil
	}
	h := hashID(valorCookie)
	var s Sesion
	var expira string
	err := bd.QueryRowContext(ctx,
		`SELECT usuario_id, expira FROM sesiones WHERE id = ?`, h).
		Scan(&s.UsuarioID, &expira)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	t, err := time.Parse(time.RFC3339, expira)
	if err == nil && time.Now().After(t) {
		_, _ = bd.ExecContext(ctx, `DELETE FROM sesiones WHERE id = ?`, h) // caducada: fuera
		return nil, nil
	}
	// Renovar (sesión deslizante). Si falla, no es grave: la sesión sigue valiendo.
	nueva := time.Now().UTC().Add(Duracion).Format(time.RFC3339)
	_, _ = bd.ExecContext(ctx,
		`UPDATE sesiones SET vista = strftime('%Y-%m-%dT%H:%M:%SZ','now'), expira = ? WHERE id = ?`,
		nueva, h)
	return &s, nil
}

// Borrar cierra (elimina) una sesión por el valor de su cookie.
func Borrar(ctx context.Context, bd *sql.DB, valorCookie string) error {
	if valorCookie == "" {
		return nil
	}
	_, err := bd.ExecContext(ctx, `DELETE FROM sesiones WHERE id = ?`, hashID(valorCookie))
	return err
}

// ListarDeUsuario devuelve las sesiones vigentes del usuario (la más reciente primero), con su
// identificador PÚBLICO (nunca el valor de la cookie), para la página «Mis dispositivos / sesiones».
func ListarDeUsuario(ctx context.Context, bd *sql.DB, usuarioID int64) ([]Resumen, error) {
	filas, err := bd.QueryContext(ctx,
		`SELECT substr(id,1,?), creada, vista FROM sesiones WHERE usuario_id = ? ORDER BY vista DESC`,
		largoPublico, usuarioID)
	if err != nil {
		return nil, err
	}
	defer filas.Close()
	var out []Resumen
	for filas.Next() {
		var r Resumen
		if err := filas.Scan(&r.Publico, &r.Creada, &r.Vista); err != nil {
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

// BorrarDeUsuarioExceptoActual cierra todas las sesiones del usuario MENOS la de este navegador
// (se pasa el valor de su cookie; solo se usa su hash): «cerrar las demás sesiones».
func BorrarDeUsuarioExceptoActual(ctx context.Context, bd *sql.DB, usuarioID int64, valorCookieActual string) error {
	_, err := bd.ExecContext(ctx,
		`DELETE FROM sesiones WHERE usuario_id = ? AND id <> ?`, usuarioID, hashID(valorCookieActual))
	return err
}

// BorrarUnaPublica cierra una sesión del usuario por su identificador PÚBLICO (el que se enseña en
// la web). Comprueba que sea del propio usuario. El público es hex; se ignora cualquier otra cosa.
func BorrarUnaPublica(ctx context.Context, bd *sql.DB, usuarioID int64, publico string) error {
	publico = strings.ToLower(strings.TrimSpace(publico))
	if !esHex(publico) || len(publico) == 0 || len(publico) > largoPublico {
		return nil
	}
	_, err := bd.ExecContext(ctx,
		`DELETE FROM sesiones WHERE usuario_id = ? AND substr(id,1,?) = ?`, usuarioID, len(publico), publico)
	return err
}

func esHex(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

// LimpiarCaducadas borra las sesiones que ya caducaron (mantenimiento periódico).
func LimpiarCaducadas(ctx context.Context, bd *sql.DB) error {
	_, err := bd.ExecContext(ctx,
		`DELETE FROM sesiones WHERE expira < ?`, time.Now().UTC().Format(time.RFC3339))
	return err
}

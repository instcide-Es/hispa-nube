// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Paquete contrasenasapp: contraseñas de aplicación para clientes que no saben hacer el segundo
// factor (CardDAV/CalDAV del iPhone, DAVx5…). Fase 5b.
//
// Una contraseña de aplicación es una contraseña LARGA y ALEATORIA (160 bits) ligada a una cuenta,
// con una etiqueta ("iPhone de Carlos") y REVOCABLE al instante. En la base SOLO se guarda su
// sha256 (nunca en claro), igual que los tokens de la app. Como es aleatoria y de alta entropía,
// el sha256 es seguro frente a fuerza bruta y, además, se comprueba rápido en cada petición DAV
// (los clientes sincronizan a menudo; un argon2 por petición ahogaría la Pi).
package contrasenasapp

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base32"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

// ContrasenaApp es una fila de la tabla (sin el hash; para listar en la web).
type ContrasenaApp struct {
	ID       int64
	Nombre   string
	Creado   string
	Visto    string
	Revocada bool
}

// alfabeto para enseñar la contraseña: base32 sin confusiones, en grupos legibles.
var cod = base32.NewEncoding("abcdefghijkmnpqrstuvwxyz23456789").WithPadding(base32.NoPadding)

// hashContrasena devuelve el sha256 (hex) de una contraseña de aplicación. Es lo único que viaja
// a la base. Se normaliza quitando espacios (la enseñamos en grupos separados por espacios).
func hashContrasena(c string) string {
	suma := sha256.Sum256([]byte(Normalizar(c)))
	return hex.EncodeToString(suma[:])
}

// Normalizar quita espacios y guiones para que dé igual cómo la copie el usuario.
func Normalizar(c string) string {
	c = strings.TrimSpace(c)
	c = strings.ReplaceAll(c, " ", "")
	c = strings.ReplaceAll(c, "-", "")
	return strings.ToLower(c)
}

// generar crea una contraseña aleatoria de 160 bits en grupos de 4 (p. ej. "abcd-efgh-ijkl-mnpq").
func generar() (string, error) {
	b := make([]byte, 20) // 160 bits
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generar contraseña de aplicación: %w", err)
	}
	s := cod.EncodeToString(b) // 32 caracteres
	// En grupos de 4 separados por espacio (fácil de teclear/leer; al comprobar se ignoran).
	var partes []string
	for i := 0; i < len(s); i += 4 {
		fin := i + 4
		if fin > len(s) {
			fin = len(s)
		}
		partes = append(partes, s[i:fin])
	}
	return strings.Join(partes, " "), nil
}

// Crear genera una contraseña de aplicación nueva para el usuario, guarda su hash y devuelve la
// contraseña EN CLARO una sola vez (para enseñarla; la base nunca la guarda así).
func Crear(ctx context.Context, bd *sql.DB, usuarioID int64, nombre string) (string, error) {
	nombre = strings.TrimSpace(nombre)
	if nombre == "" {
		nombre = "Dispositivo"
	}
	if len(nombre) > 60 {
		nombre = nombre[:60]
	}
	clara, err := generar()
	if err != nil {
		return "", err
	}
	_, err = bd.ExecContext(ctx,
		`INSERT INTO contrasenas_app (usuario_id, nombre, hash_contrasena) VALUES (?, ?, ?)`,
		usuarioID, nombre, hashContrasena(clara))
	if err != nil {
		return "", fmt.Errorf("guardar contraseña de aplicación: %w", err)
	}
	return clara, nil
}

// Verificar comprueba una contraseña de aplicación contra las SIN revocar del usuario (en tiempo
// constante). Si acierta, refresca «visto» y devuelve true.
func Verificar(ctx context.Context, bd *sql.DB, usuarioID int64, clara string) bool {
	h := hashContrasena(clara)
	var id int64
	err := bd.QueryRowContext(ctx,
		`SELECT id FROM contrasenas_app WHERE usuario_id = ? AND hash_contrasena = ? AND revocada = 0`,
		usuarioID, h).Scan(&id)
	if err != nil {
		// Comparación de relleno para no delatar por tiempo si el usuario tiene o no contraseñas.
		_ = subtle.ConstantTimeCompare([]byte(h), []byte(h))
		return false
	}
	_, _ = bd.ExecContext(ctx, `UPDATE contrasenas_app SET visto = ? WHERE id = ?`,
		time.Now().UTC().Format(time.RFC3339), id)
	return true
}

// Listar devuelve las contraseñas de aplicación del usuario (las vigentes primero).
func Listar(ctx context.Context, bd *sql.DB, usuarioID int64) ([]ContrasenaApp, error) {
	filas, err := bd.QueryContext(ctx,
		`SELECT id, nombre, creado, visto, revocada FROM contrasenas_app
		  WHERE usuario_id = ? ORDER BY revocada ASC, id DESC`, usuarioID)
	if err != nil {
		return nil, err
	}
	defer filas.Close()
	var out []ContrasenaApp
	for filas.Next() {
		var c ContrasenaApp
		var rev int
		if err := filas.Scan(&c.ID, &c.Nombre, &c.Creado, &c.Visto, &rev); err != nil {
			return nil, err
		}
		c.Revocada = rev != 0
		out = append(out, c)
	}
	return out, filas.Err()
}

// Revocar marca una contraseña de aplicación como revocada (solo si es del propio usuario).
func Revocar(ctx context.Context, bd *sql.DB, usuarioID, id int64) error {
	_, err := bd.ExecContext(ctx,
		`UPDATE contrasenas_app SET revocada = 1 WHERE id = ? AND usuario_id = ?`, id, usuarioID)
	return err
}

// RevocarDeUsuario revoca TODAS las contraseñas de aplicación de un usuario (al cambiarle la
// contraseña de la cuenta: los clientes DAV con una contraseña de aplicación vieja dejan de entrar).
func RevocarDeUsuario(ctx context.Context, bd *sql.DB, usuarioID int64) error {
	_, err := bd.ExecContext(ctx,
		`UPDATE contrasenas_app SET revocada = 1 WHERE usuario_id = ? AND revocada = 0`, usuarioID)
	return err
}

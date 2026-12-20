// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Paquete tokensapp: tokens de acceso para la app Android (fase 2).
//
// La app entra una vez con usuario+contraseña y recibe un token largo y aleatorio (160 bits)
// que guarda de forma segura en el móvil (ver el almacén cifrado de la app). A partir de ahí
// manda ese token en la cabecera «Authorization: Bearer <token>» en cada petición.
//
// En la base de datos SOLO se guarda el sha256 del token (nunca el token en claro), igual que
// las contraseñas: si alguien robara la base, no podría reconstruir ningún token. El token es
// REVOCABLE (cerrar sesión en la app lo marca revocado; el viejo deja de valer al instante).
package tokensapp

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

// Token es un token válido ya resuelto a su usuario.
type Token struct {
	ID        int64
	UsuarioID int64
}

// hashToken devuelve el sha256 (hex) de un token. Es lo único que viaja a la base.
func hashToken(token string) string {
	suma := sha256.Sum256([]byte(token))
	return hex.EncodeToString(suma[:])
}

// Crear genera un token nuevo (160 bits) para el usuario, guarda su hash y devuelve el token
// EN CLARO una sola vez (para dárselo a la app; la base nunca lo guarda así).
func Crear(ctx context.Context, bd *sql.DB, usuarioID int64, dispositivo string) (string, error) {
	b := make([]byte, 20) // 160 bits, como los enlaces públicos de ClicGest
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generar token: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(b)

	dispositivo = strings.TrimSpace(dispositivo)
	if len(dispositivo) > 80 {
		dispositivo = dispositivo[:80]
	}
	_, err := bd.ExecContext(ctx,
		`INSERT INTO tokens_app (usuario_id, hash_token, dispositivo) VALUES (?, ?, ?)`,
		usuarioID, hashToken(token), dispositivo)
	if err != nil {
		return "", fmt.Errorf("guardar token: %w", err)
	}
	return token, nil
}

// Resolver busca un token válido (no revocado) y devuelve su usuario. Devuelve (nil, nil) si no
// vale. De paso refresca «visto» (best-effort; si falla, el token sigue valiendo igual).
func Resolver(ctx context.Context, bd *sql.DB, token string) (*Token, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, nil
	}
	var t Token
	err := bd.QueryRowContext(ctx,
		`SELECT id, usuario_id FROM tokens_app WHERE hash_token = ? AND revocado = 0`,
		hashToken(token)).Scan(&t.ID, &t.UsuarioID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	_, _ = bd.ExecContext(ctx,
		`UPDATE tokens_app SET visto = ? WHERE id = ?`,
		time.Now().UTC().Format(time.RFC3339), t.ID)
	return &t, nil
}

// NombreDispositivo devuelve el nombre del móvil de una ficha («» si no tiene o no existe).
func NombreDispositivo(ctx context.Context, bd *sql.DB, id int64) string {
	var nombre string
	_ = bd.QueryRowContext(ctx, `SELECT dispositivo FROM tokens_app WHERE id = ?`, id).Scan(&nombre)
	return strings.TrimSpace(nombre)
}

// Revocar marca un token como revocado (cerrar sesión desde la app).
func Revocar(ctx context.Context, bd *sql.DB, id int64) error {
	_, err := bd.ExecContext(ctx, `UPDATE tokens_app SET revocado = 1 WHERE id = ?`, id)
	return err
}

// Dispositivo es una ficha de app (token) para listarla en «Mis dispositivos».
type Dispositivo struct {
	ID          int64
	Dispositivo string
	Creado      string
	Visto       string
	Revocado    bool
}

// ListarDeUsuario devuelve las fichas de app del usuario (las vigentes primero), para que pueda
// ver y revocar sus móviles.
func ListarDeUsuario(ctx context.Context, bd *sql.DB, usuarioID int64) ([]Dispositivo, error) {
	filas, err := bd.QueryContext(ctx,
		`SELECT id, dispositivo, creado, visto, revocado FROM tokens_app
		  WHERE usuario_id = ? ORDER BY revocado ASC, id DESC`, usuarioID)
	if err != nil {
		return nil, err
	}
	defer filas.Close()
	var out []Dispositivo
	for filas.Next() {
		var d Dispositivo
		var rev int
		if err := filas.Scan(&d.ID, &d.Dispositivo, &d.Creado, &d.Visto, &rev); err != nil {
			return nil, err
		}
		d.Revocado = rev != 0
		out = append(out, d)
	}
	return out, filas.Err()
}

// RevocarUnaDeUsuario revoca una ficha de app concreta, solo si es del propio usuario.
func RevocarUnaDeUsuario(ctx context.Context, bd *sql.DB, usuarioID, id int64) error {
	_, err := bd.ExecContext(ctx,
		`UPDATE tokens_app SET revocado = 1 WHERE id = ? AND usuario_id = ?`, id, usuarioID)
	return err
}

// RevocarDeUsuario revoca TODAS las fichas de app de un usuario (al deshabilitar la cuenta o
// cambiar la contraseña: los móviles dejan de entrar al instante).
func RevocarDeUsuario(ctx context.Context, bd *sql.DB, usuarioID int64) error {
	_, err := bd.ExecContext(ctx,
		`UPDATE tokens_app SET revocado = 1 WHERE usuario_id = ? AND revocado = 0`, usuarioID)
	return err
}

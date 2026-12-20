// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Paquete entradaweb: pases de UN SOLO USO para pasar de la app a la web sin volver a teclear la
// contraseña («Abrir la nube en el navegador»).
//
// La app ya está autenticada con su ficha (token). Pide un pase: un código aleatorio de 256 bits,
// de un solo uso y que caduca en un minuto, ligado a la cuenta y a la ficha que lo pidió. El
// navegador llega con ese código y la web lo canjea por una sesión normal. Así la ficha larga de
// la app NUNCA viaja en una dirección; solo el pase, que deja de valer al usarse o al minuto.
// En la base se guarda el sha256 del código (quien lea la base no obtiene pases vivos).
package entradaweb

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
)

// Duracion es cuánto vale un pase sin canjear (corto a propósito: lo justo para abrir el navegador).
const Duracion = 60 * time.Second

// MaxVivos es cuántos pases sin canjear puede tener una cuenta a la vez (nadie necesita más: es
// para que pulsar el botón muchas veces no llene la tabla).
const MaxVivos = 5

// largoMaxCodigo acota lo que se acepta como código (32 bytes en base64 url-safe son 43 caracteres).
const largoMaxCodigo = 128

// ErrDemasiados indica que la cuenta ya tiene demasiados pases vivos; que espere un minuto.
var ErrDemasiados = errors.New("demasiados pases sin usar")

func hashCodigo(codigo string) string {
	suma := sha256.Sum256([]byte(codigo))
	return hex.EncodeToString(suma[:])
}

func ahora() string { return time.Now().UTC().Format(time.RFC3339) }

// Crear genera un pase para el usuario, pedido con la ficha de app «tokenID», y devuelve el código
// EN CLARO una sola vez. De paso borra los pases caducados o ya usados (la tabla nunca crece).
func Crear(ctx context.Context, bd *sql.DB, usuarioID, tokenID int64) (string, error) {
	_ = LimpiarCaducadas(ctx, bd)
	var vivos int
	if err := bd.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM entradas_web WHERE usuario_id = ?`, usuarioID).Scan(&vivos); err != nil {
		return "", fmt.Errorf("contar pases: %w", err)
	}
	if vivos >= MaxVivos {
		return "", ErrDemasiados
	}
	b := make([]byte, 32) // 256 bits
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generar pase: %w", err)
	}
	codigo := base64.RawURLEncoding.EncodeToString(b)
	expira := time.Now().UTC().Add(Duracion).Format(time.RFC3339)
	if _, err := bd.ExecContext(ctx,
		`INSERT INTO entradas_web (hash_codigo, usuario_id, token_id, expira) VALUES (?, ?, ?, ?)`,
		hashCodigo(codigo), usuarioID, tokenID, expira); err != nil {
		return "", fmt.Errorf("guardar pase: %w", err)
	}
	return codigo, nil
}

// vigente es la condición de un pase que aún vale: sin usar, sin caducar y pedido con una ficha de
// app que sigue viva (si el móvil se revocó en ese minuto, el pase deja de valer con él).
const vigente = `hash_codigo = ? AND usado = 0 AND expira > ?
	AND EXISTS (SELECT 1 FROM tokens_app t WHERE t.id = entradas_web.token_id AND t.revocado = 0)`

// Consultar dice de qué usuario es un pase que aún vale, SIN consumirlo. Devuelve (0, false) si
// no existe, ya se usó, caducó o su ficha se revocó.
func Consultar(ctx context.Context, bd *sql.DB, codigo string) (int64, bool, error) {
	if codigo == "" || len(codigo) > largoMaxCodigo {
		return 0, false, nil
	}
	var usuarioID int64
	err := bd.QueryRowContext(ctx,
		`SELECT usuario_id FROM entradas_web WHERE `+vigente, hashCodigo(codigo), ahora()).Scan(&usuarioID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	return usuarioID, true, nil
}

// Canjear valida y consume un pase (UN SOLO USO). Devuelve el usuario al que pertenece y la ficha
// de app (móvil) con la que se pidió. Es atómico: lo marca como usado solo si seguía vigente; de
// dos canjes a la vez solo gana uno.
func Canjear(ctx context.Context, bd *sql.DB, codigo string) (usuarioID, tokenID int64, ok bool, err error) {
	if codigo == "" || len(codigo) > largoMaxCodigo {
		return 0, 0, false, nil
	}
	h := hashCodigo(codigo)
	res, err := bd.ExecContext(ctx, `UPDATE entradas_web SET usado = 1 WHERE `+vigente, h, ahora())
	if err != nil {
		return 0, 0, false, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return 0, 0, false, nil // no existe, ya usado, caducado o ficha revocada
	}
	if err := bd.QueryRowContext(ctx,
		`SELECT usuario_id, token_id FROM entradas_web WHERE hash_codigo = ?`, h).Scan(&usuarioID, &tokenID); err != nil {
		return 0, 0, false, err
	}
	// Ya canjeado: la fila no hace falta para nada más.
	_, _ = bd.ExecContext(ctx, `DELETE FROM entradas_web WHERE hash_codigo = ?`, h)
	return usuarioID, tokenID, true, nil
}

// LimpiarCaducadas borra los pases caducados o ya usados (al crear uno y en el mantenimiento).
func LimpiarCaducadas(ctx context.Context, bd *sql.DB) error {
	_, err := bd.ExecContext(ctx, `DELETE FROM entradas_web WHERE usado = 1 OR expira <= ?`, ahora())
	return err
}

// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Paquete emparejamiento: códigos de un solo uso para «Conectar un móvil» por QR.
//
// El usuario, con sesión en la web, genera un código aleatorio (160 bits), de un SOLO uso y corta
// caducidad, ligado a su cuenta. Ese código va en un QR. La app lo escanea y lo CANJEA por su
// token de app (que se crea al canjear). Así en el QR nunca viaja ni el token ni la contraseña.
package emparejamiento

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"fmt"
	"time"
)

// Crear genera un código de emparejamiento para el usuario, válido durante «duracion».
func Crear(ctx context.Context, bd *sql.DB, usuarioID int64, duracion time.Duration) (string, error) {
	b := make([]byte, 20) // 160 bits
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generar código: %w", err)
	}
	codigo := base64.RawURLEncoding.EncodeToString(b)
	expira := time.Now().UTC().Add(duracion).Format(time.RFC3339)
	if _, err := bd.ExecContext(ctx,
		`INSERT INTO emparejamientos (codigo, usuario_id, expira) VALUES (?, ?, ?)`,
		codigo, usuarioID, expira); err != nil {
		return "", fmt.Errorf("guardar código: %w", err)
	}
	return codigo, nil
}

// Canjear valida y consume un código (UN SOLO USO). Devuelve el usuario al que pertenece.
// Es atómico: marca el código como usado solo si estaba sin usar y no había caducado; si no,
// devuelve (0, false). Un código caducado o ya usado no sirve.
func Canjear(ctx context.Context, bd *sql.DB, codigo string) (int64, bool, error) {
	ahora := time.Now().UTC().Format(time.RFC3339)
	res, err := bd.ExecContext(ctx,
		`UPDATE emparejamientos SET usado = 1 WHERE codigo = ? AND usado = 0 AND expira > ?`,
		codigo, ahora)
	if err != nil {
		return 0, false, err
	}
	n, _ := res.RowsAffected()
	if n != 1 {
		return 0, false, nil // no existe, ya usado o caducado
	}
	var usuarioID int64
	if err := bd.QueryRowContext(ctx,
		`SELECT usuario_id FROM emparejamientos WHERE codigo = ?`, codigo).Scan(&usuarioID); err != nil {
		return 0, false, err
	}
	return usuarioID, true, nil
}

// LimpiarCaducados borra los códigos caducados o ya usados (mantenimiento).
func LimpiarCaducados(ctx context.Context, bd *sql.DB) error {
	_, err := bd.ExecContext(ctx,
		`DELETE FROM emparejamientos WHERE usado = 1 OR expira < ?`,
		time.Now().UTC().Format(time.RFC3339))
	return err
}

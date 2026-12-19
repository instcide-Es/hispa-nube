// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Uso de espacio por usuario (para las cuotas). Va aparte para no tocar el resto del paquete.
package fotos

import (
	"context"
	"database/sql"
)

// UsoBytes devuelve cuánto espacio ocupan (en bytes) los originales de un usuario.
func UsoBytes(ctx context.Context, bd *sql.DB, usuarioID int64) (int64, error) {
	var b int64
	err := bd.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(tamano),0) FROM fotos WHERE usuario_id = ?`, usuarioID).Scan(&b)
	return b, err
}

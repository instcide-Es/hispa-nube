// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package fotos

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"hispanube/internal/medios"
)

// claveHoraPared marca en «ajustes» que el arreglo de una sola vez ya se hizo.
const claveHoraPared = "tomada_hora_pared_v1"

// HoraDeParedHecha dice si el arreglo de una sola vez ya está aplicado en esta base.
func HoraDeParedHecha(ctx context.Context, bd *sql.DB) bool {
	var hecho string
	err := bd.QueryRowContext(ctx, `SELECT valor FROM ajustes WHERE clave = ?`, claveHoraPared).Scan(&hecho)
	return err == nil && hecho == "1"
}

// CorregirHoraDePared es un arreglo de UNA sola vez. Hasta la 0.8.0, las fotos y vídeos sin fecha
// en sus metadatos (tomada_origen = 'archivo': casi todo lo de WhatsApp, las capturas…) guardaban
// la fecha de respaldo en UTC, mientras que las que traen EXIF la guardan como hora de pared. Como
// la web enseña la hora tal cual, esas fotos salían una o dos horas antes (y las de pasada la
// medianoche, en el día anterior). Aquí se pasan todas a hora de pared de casa (la misma regla que
// ya aplica la ingesta a las nuevas). Va en una transacción junto con su marca, así que o se hace
// entero o no se hace, y nunca dos veces. Devuelve cuántas filas cambió.
func CorregirHoraDePared(ctx context.Context, bd *sql.DB) (int, error) {
	var hecho string
	err := bd.QueryRowContext(ctx, `SELECT valor FROM ajustes WHERE clave = ?`, claveHoraPared).Scan(&hecho)
	if err == nil && hecho == "1" {
		return 0, nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}

	tx, err := bd.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback() //nolint:errcheck // tras Commit no hace nada

	type cambio struct {
		id    int64
		nueva string
	}
	var cambios []cambio
	filas, err := tx.QueryContext(ctx, `SELECT id, tomada FROM fotos WHERE tomada_origen = 'archivo'`)
	if err != nil {
		return 0, err
	}
	for filas.Next() {
		var id int64
		var tomada string
		if err := filas.Scan(&id, &tomada); err != nil {
			filas.Close()
			return 0, err
		}
		t, err := time.Parse(time.RFC3339, tomada)
		if err != nil {
			continue // fecha ilegible: se deja como está
		}
		if nueva := medios.HoraDePared(t).Format(time.RFC3339); nueva != tomada {
			cambios = append(cambios, cambio{id, nueva})
		}
	}
	if err := filas.Err(); err != nil {
		filas.Close()
		return 0, err
	}
	filas.Close()

	for _, c := range cambios {
		if _, err := tx.ExecContext(ctx, `UPDATE fotos SET tomada = ? WHERE id = ?`, c.nueva, c.id); err != nil {
			return 0, err
		}
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO ajustes (clave, valor) VALUES (?, '1')
		 ON CONFLICT(clave) DO UPDATE SET valor = '1'`, claveHoraPared); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return len(cambios), nil
}

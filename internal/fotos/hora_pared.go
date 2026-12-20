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

// claveHoraVideos marca en «ajustes» que el arreglo de una sola vez de los vídeos ya se hizo.
const claveHoraVideos = "tomada_video_hora_pared_v1"

// LectorFechasVideo vuelve a leer un vídeo guardado y da su fecha con el criterio antiguo y con el
// actual (medios.FechasVideo; en las pruebas, uno de mentira).
type LectorFechasVideo func(ctx context.Context, ruta, nombreOriginal string) (antigua, actual time.Time, ok bool)

// CorregirHoraVideos es un arreglo de UNA sola vez. Hasta la 0.8.4, la fecha de los vídeos se
// tomaba del «creation_time» tal cual, que es un instante en UTC: salían una hora antes en
// invierno y dos en verano (y los de pasada la medianoche, en el día anterior). Aquí se vuelve a
// leer cada vídeo con fecha de sus metadatos y se le pone la que da el criterio actual
// (medios.fechaVideo), pero SOLO si lo guardado es exactamente lo que daba el criterio antiguo:
// así no se toca nada ya correcto ni se corrige dos veces. Los que no se pueden leer se dejan como
// están (y si no se puede leer ninguno, no se da por hecho y se reintenta en el próximo arranque).
// Los cambios y la marca van en una transacción. Devuelve cuántos cambió y cuántos no pudo
// leer.
func CorregirHoraVideos(ctx context.Context, bd *sql.DB, leer LectorFechasVideo) (cambiados, sinLeer int, err error) {
	var hecho string
	err = bd.QueryRowContext(ctx, `SELECT valor FROM ajustes WHERE clave = ?`, claveHoraVideos).Scan(&hecho)
	if err == nil && hecho == "1" {
		return 0, 0, nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, 0, err
	}

	type video struct {
		id                   int64
		tomada, ruta, nombre string
	}
	var videos []video
	filas, err := bd.QueryContext(ctx,
		`SELECT id, tomada, ruta, nombre_original FROM fotos WHERE tipo = 'video' AND tomada_origen = 'exif'`)
	if err != nil {
		return 0, 0, err
	}
	for filas.Next() {
		var v video
		if err := filas.Scan(&v.id, &v.tomada, &v.ruta, &v.nombre); err != nil {
			filas.Close()
			return 0, 0, err
		}
		videos = append(videos, v)
	}
	if err := filas.Err(); err != nil {
		filas.Close()
		return 0, 0, err
	}
	filas.Close()

	// La lectura de los ficheros (lenta) va fuera de la transacción.
	type cambio struct {
		id           int64
		vieja, nueva string
	}
	var cambios []cambio
	for _, v := range videos {
		antigua, actual, ok := leer(ctx, v.ruta, v.nombre)
		if !ok {
			sinLeer++
			continue
		}
		if v.tomada != antigua.Format(time.RFC3339) {
			continue // no la puso el criterio antiguo: no se toca
		}
		if nueva := actual.Format(time.RFC3339); nueva != v.tomada {
			cambios = append(cambios, cambio{v.id, v.tomada, nueva})
		}
	}

	if len(videos) > 0 && sinLeer == len(videos) {
		// No se ha podido leer NINGUNO (¿el disco de los originales sin montar?): no se da por
		// hecho, para volver a intentarlo en el próximo arranque.
		return 0, sinLeer, nil
	}

	tx, err := bd.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback() //nolint:errcheck // tras Commit no hace nada
	for _, c := range cambios {
		if _, err := tx.ExecContext(ctx,
			`UPDATE fotos SET tomada = ? WHERE id = ? AND tomada = ?`, c.nueva, c.id, c.vieja); err != nil {
			return 0, 0, err
		}
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO ajustes (clave, valor) VALUES (?, '1')
		 ON CONFLICT(clave) DO UPDATE SET valor = '1'`, claveHoraVideos); err != nil {
		return 0, 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, 0, err
	}
	return len(cambios), sinLeer, nil
}

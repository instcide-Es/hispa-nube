// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Acceso a una foto SIN filtrar por dueño. Va aparte y se usa SOLO desde el motor de compartir,
// y SIEMPRE después de comprobar el permiso (que la foto está en algo compartido con quien mira).
// Nunca se expone directamente a una ruta: el aislamiento normal (cada uno ve lo suyo) sigue
// pasando por fotos.Obtener, que sí filtra por usuario.
package fotos

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// ObtenerCualquiera devuelve una foto por su id, sin comprobar el dueño. Devuelve (nil, nil) si
// no existe. El permiso lo comprueba el motor de compartir ANTES de llamar aquí.
func ObtenerCualquiera(ctx context.Context, bd *sql.DB, id int64) (*Foto, error) {
	var f Foto
	var tomada string
	var borrado, favorito int
	err := bd.QueryRowContext(ctx,
		`SELECT id, usuario_id, hash, nombre_original, ruta, tipo, mime, tamano,
		        ancho, alto, orientacion, tomada, tomada_origen, duracion_s, mini_estado, borrado, favorito
		   FROM fotos WHERE id = ?`, id).
		Scan(&f.ID, &f.UsuarioID, &f.Hash, &f.NombreOriginal, &f.Ruta, &f.Tipo, &f.Mime, &f.Tamano,
			&f.Ancho, &f.Alto, &f.Orientacion, &tomada, &f.TomadaOrigen, &f.DuracionS, &f.MiniEstado,
			&borrado, &favorito)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	f.Borrado = borrado != 0
	f.Favorito = favorito != 0
	f.Tomada, _ = time.Parse(time.RFC3339, tomada)
	return &f, nil
}

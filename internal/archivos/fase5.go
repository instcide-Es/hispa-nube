// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Fase 5a de archivos: FAVORITOS, BUSCAR por nombre y BARRIDO automático de la papelera.
package archivos

import (
	"context"
	"errors"
	"strings"
	"time"
)

// AlternarFavorito marca/desmarca un fichero del usuario como favorito; devuelve el nuevo estado.
func (a Almacen) AlternarFavorito(ctx context.Context, usuarioID, id int64) (bool, error) {
	f, err := a.Obtener(ctx, id, usuarioID)
	if err != nil {
		return false, err
	}
	if f == nil {
		return false, errors.New("ese fichero no existe o no es tuyo")
	}
	nuevo := !f.Favorito
	v := 0
	cuando := ""
	if nuevo {
		v = 1
		cuando = ahora()
	}
	_, err = a.BD.ExecContext(ctx,
		`UPDATE archivos SET favorito = ?, favorito_en = ? WHERE id = ? AND usuario_id = ?`,
		v, cuando, id, usuarioID)
	return nuevo, err
}

// Favoritos devuelve los ficheros favoritos (activos) del usuario.
func (a Almacen) Favoritos(ctx context.Context, usuarioID int64) ([]Archivo, error) {
	filas, err := a.BD.QueryContext(ctx,
		`SELECT `+columnasArchivo+` FROM archivos
		  WHERE usuario_id = ? AND favorito = 1 AND borrado = 0
		  ORDER BY favorito_en DESC, nombre COLLATE NOCASE`, usuarioID)
	if err != nil {
		return nil, err
	}
	defer filas.Close()
	return escanearArchivos(filas)
}

// Buscar encuentra ficheros activos del usuario cuyo nombre contenga el texto.
func (a Almacen) Buscar(ctx context.Context, usuarioID int64, texto string, limite int) ([]Archivo, error) {
	texto = strings.TrimSpace(texto)
	if texto == "" {
		return nil, nil
	}
	if limite <= 0 || limite > 1000 {
		limite = 500
	}
	r := strings.NewReplacer("%", "", "_", "")
	patron := "%" + r.Replace(texto) + "%"
	filas, err := a.BD.QueryContext(ctx,
		`SELECT `+columnasArchivo+` FROM archivos
		  WHERE usuario_id = ? AND borrado = 0 AND nombre LIKE ? COLLATE NOCASE
		  ORDER BY nombre COLLATE NOCASE LIMIT ?`, usuarioID, patron, limite)
	if err != nil {
		return nil, err
	}
	defer filas.Close()
	return escanearArchivos(filas)
}

// BuscarCarpetas encuentra carpetas activas del usuario cuyo nombre contenga el texto.
func (a Almacen) BuscarCarpetas(ctx context.Context, usuarioID int64, texto string, limite int) ([]Carpeta, error) {
	texto = strings.TrimSpace(texto)
	if texto == "" {
		return nil, nil
	}
	if limite <= 0 || limite > 1000 {
		limite = 500
	}
	r := strings.NewReplacer("%", "", "_", "")
	patron := "%" + r.Replace(texto) + "%"
	filas, err := a.BD.QueryContext(ctx,
		`SELECT `+columnasCarpeta+` FROM carpetas
		  WHERE usuario_id = ? AND borrado = 0 AND nombre LIKE ? COLLATE NOCASE
		  ORDER BY nombre COLLATE NOCASE LIMIT ?`, usuarioID, patron, limite)
	if err != nil {
		return nil, err
	}
	defer filas.Close()
	var out []Carpeta
	for filas.Next() {
		c, err := escanearCarpeta(filas)
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, filas.Err()
}

// BarrerPapelera purga definitivamente lo que lleva en la papelera más de «dias» días (carpetas
// «raíz» del borrado y ficheros sueltos; lo anidado cae con su carpeta por la cascada). dias <= 0
// desactiva el barrido. Devuelve cuántos elementos purgó.
func (a Almacen) BarrerPapelera(ctx context.Context, dias int) int {
	if dias <= 0 {
		return 0
	}
	limite := time.Now().UTC().Add(-time.Duration(dias) * 24 * time.Hour).Format(time.RFC3339)
	purgados := 0

	// Carpetas raíz del borrado, caducadas.
	type cp struct {
		id, usuario int64
	}
	var carps []cp
	filas, err := a.BD.QueryContext(ctx, `
		SELECT c.id, c.usuario_id FROM carpetas c
		 WHERE c.borrado = 1 AND c.borrado_en <> '' AND c.borrado_en < ?
		   AND (c.padre_id IS NULL OR NOT EXISTS
		        (SELECT 1 FROM carpetas p WHERE p.id = c.padre_id AND p.borrado = 1))`, limite)
	if err == nil {
		for filas.Next() {
			var x cp
			if err := filas.Scan(&x.id, &x.usuario); err == nil {
				carps = append(carps, x)
			}
		}
		filas.Close()
	}
	for _, x := range carps {
		if a.PurgarCarpeta(ctx, x.usuario, x.id) == nil {
			purgados++
		}
	}

	// Ficheros sueltos caducados (cuya carpeta no está a su vez en la papelera).
	var fichs []cp
	filas, err = a.BD.QueryContext(ctx, `
		SELECT f.id, f.usuario_id FROM archivos f
		 WHERE f.borrado = 1 AND f.borrado_en <> '' AND f.borrado_en < ?
		   AND (f.carpeta_id IS NULL OR NOT EXISTS
		        (SELECT 1 FROM carpetas p WHERE p.id = f.carpeta_id AND p.borrado = 1))`, limite)
	if err == nil {
		for filas.Next() {
			var x cp
			if err := filas.Scan(&x.id, &x.usuario); err == nil {
				fichs = append(fichs, x)
			}
		}
		filas.Close()
	}
	for _, x := range fichs {
		if a.Purgar(ctx, x.usuario, x.id) == nil {
			purgados++
		}
	}
	return purgados
}

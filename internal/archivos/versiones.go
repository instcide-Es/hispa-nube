// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// VERSIONES de ficheros (fase 5a). Cuando se sube un fichero con el MISMO nombre en la MISMA
// carpeta y contenido DISTINTO, la versión anterior no se pierde: su blob pasa al histórico
// (tabla versiones_archivo) y el fichero «vivo» apunta al contenido nuevo. Se pueden ver y
// restaurar versiones. Hay un límite (ajustes versiones_max / versiones_dias) para no inflar el
// disco; las versiones cuentan en la cuota como cualquier blob (ver UsoBytes).
package archivos

import (
	"context"
	"errors"
	"time"

	"hispanube/internal/ajustes"
)

// Version es una versión anterior de un fichero.
type Version struct {
	ID        int64
	ArchivoID int64
	Hash      string
	Ruta      string
	Tamano    int64
	Mime      string
	Nombre    string
	Creado    time.Time
}

type blobRef struct {
	hash string
	ruta string
}

// colocarEnCarpeta coloca un blob YA guardado en disco como el fichero «nombre» de la carpeta:
//   - si ya hay un fichero activo con ese nombre y MISMO contenido → duplicado (no cambia nada),
//   - si lo hay con contenido DISTINTO → versiona el anterior y actualiza la fila (estado "versionada"),
//   - si no lo hay → inserta una fila nueva (estado "guardado").
func (a Almacen) colocarEnCarpeta(ctx context.Context, usuarioID, carpetaID int64, nombre, hash, ruta string, tamano int64, mime string) (Resultado, error) {
	nombre = LimpiarNombre(nombre)

	// ¿Hay ya un fichero activo con ese nombre en la carpeta?
	var exID int64
	var exHash, exRuta, exMime, exNombre string
	var exTam int64
	err := a.BD.QueryRowContext(ctx,
		`SELECT id, hash, ruta, tamano, mime, nombre FROM archivos
		  WHERE usuario_id = ? AND IFNULL(carpeta_id,0) = ? AND nombre = ? AND borrado = 0
		  LIMIT 1`, usuarioID, carpetaID, nombre).Scan(&exID, &exHash, &exRuta, &exTam, &exMime, &exNombre)
	if err != nil { // no existe (sql.ErrNoRows) u otro error: insertar nuevo
		res, ierr := a.BD.ExecContext(ctx,
			`INSERT INTO archivos (usuario_id, carpeta_id, nombre, hash, ruta, tamano, mime)
			 VALUES (?,?,?,?,?,?,?)`,
			usuarioID, carpetaNull(carpetaID), nombre, hash, ruta, tamano, mime)
		if ierr != nil {
			return Resultado{}, ierr
		}
		id, _ := res.LastInsertId()
		return Resultado{Estado: "guardado", ID: id, Hash: hash}, nil
	}

	if exHash == hash {
		// Mismo nombre y mismo contenido: no hay nada nuevo que versionar.
		return Resultado{Estado: "duplicado", ID: exID, Hash: hash}, nil
	}

	// Contenido distinto: guardar el ACTUAL como versión y pasar el fichero al contenido nuevo.
	if _, err := a.BD.ExecContext(ctx,
		`INSERT INTO versiones_archivo (archivo_id, usuario_id, hash, ruta, tamano, mime, nombre)
		 VALUES (?,?,?,?,?,?,?)`,
		exID, usuarioID, exHash, exRuta, exTam, exMime, exNombre); err != nil {
		return Resultado{}, err
	}
	if _, err := a.BD.ExecContext(ctx,
		`UPDATE archivos SET hash = ?, ruta = ?, tamano = ?, mime = ?, actualizado = ?
		  WHERE id = ? AND usuario_id = ?`,
		hash, ruta, tamano, mime, ahora(), exID, usuarioID); err != nil {
		return Resultado{}, err
	}
	a.podarVersiones(ctx, usuarioID, exID)
	return Resultado{Estado: "versionada", ID: exID, Hash: hash}, nil
}

// podarVersiones aplica los límites de versiones_max y versiones_dias, borrando las versiones
// sobrantes (y sus blobs si quedan sin referencia).
func (a Almacen) podarVersiones(ctx context.Context, usuarioID, archivoID int64) {
	maxV := ajustes.Entero(ctx, a.BD, ajustes.VersionesMax, 10)
	dias := ajustes.Entero(ctx, a.BD, ajustes.VersionesDias, 90)

	// Por edad.
	if dias > 0 {
		limite := time.Now().UTC().Add(-time.Duration(dias) * 24 * time.Hour).Format(time.RFC3339)
		a.borrarVersionesSi(ctx, usuarioID,
			`archivo_id = ? AND creado <> '' AND creado < ?`, archivoID, limite)
	}
	// Por número (conservar las maxV más recientes).
	if maxV >= 0 {
		filas, err := a.BD.QueryContext(ctx,
			`SELECT id FROM versiones_archivo WHERE archivo_id = ? ORDER BY id DESC`, archivoID)
		if err == nil {
			var ids []int64
			for filas.Next() {
				var id int64
				_ = filas.Scan(&id)
				ids = append(ids, id)
			}
			filas.Close()
			for i := maxV; i < len(ids); i++ {
				a.borrarVersionPorID(ctx, usuarioID, ids[i])
			}
		}
	}
}

func (a Almacen) borrarVersionesSi(ctx context.Context, usuarioID int64, filtro string, args ...any) {
	filas, err := a.BD.QueryContext(ctx,
		`SELECT id, hash, ruta FROM versiones_archivo WHERE `+filtro, args...)
	if err != nil {
		return
	}
	type v struct {
		id   int64
		hash string
		ruta string
	}
	var vs []v
	for filas.Next() {
		var x v
		if err := filas.Scan(&x.id, &x.hash, &x.ruta); err == nil {
			vs = append(vs, x)
		}
	}
	filas.Close()
	for _, x := range vs {
		_, _ = a.BD.ExecContext(ctx, `DELETE FROM versiones_archivo WHERE id = ?`, x.id)
		a.quizaBorrarBlob(ctx, usuarioID, x.hash, x.ruta)
	}
}

func (a Almacen) borrarVersionPorID(ctx context.Context, usuarioID, versionID int64) {
	var hash, ruta string
	if err := a.BD.QueryRowContext(ctx,
		`SELECT hash, ruta FROM versiones_archivo WHERE id = ?`, versionID).Scan(&hash, &ruta); err != nil {
		return
	}
	_, _ = a.BD.ExecContext(ctx, `DELETE FROM versiones_archivo WHERE id = ?`, versionID)
	a.quizaBorrarBlob(ctx, usuarioID, hash, ruta)
}

// blobsDeVersiones devuelve los (hash, ruta) de las versiones de un fichero (para limpiar disco
// al purgarlo).
func (a Almacen) blobsDeVersiones(ctx context.Context, archivoID int64) []blobRef {
	filas, err := a.BD.QueryContext(ctx,
		`SELECT hash, ruta FROM versiones_archivo WHERE archivo_id = ?`, archivoID)
	if err != nil {
		return nil
	}
	defer filas.Close()
	var out []blobRef
	for filas.Next() {
		var b blobRef
		if err := filas.Scan(&b.hash, &b.ruta); err == nil {
			out = append(out, b)
		}
	}
	return out
}

// Versiones lista las versiones anteriores de un fichero del usuario (las más nuevas primero).
func (a Almacen) Versiones(ctx context.Context, usuarioID, archivoID int64) ([]Version, error) {
	// Comprobar que el fichero es del usuario (aislamiento).
	f, err := a.Obtener(ctx, archivoID, usuarioID)
	if err != nil {
		return nil, err
	}
	if f == nil {
		return nil, errors.New("ese fichero no existe o no es tuyo")
	}
	filas, err := a.BD.QueryContext(ctx,
		`SELECT id, archivo_id, hash, ruta, tamano, mime, nombre, creado
		   FROM versiones_archivo WHERE archivo_id = ? AND usuario_id = ?
		  ORDER BY id DESC`, archivoID, usuarioID)
	if err != nil {
		return nil, err
	}
	defer filas.Close()
	var out []Version
	for filas.Next() {
		var v Version
		var creado string
		if err := filas.Scan(&v.ID, &v.ArchivoID, &v.Hash, &v.Ruta, &v.Tamano, &v.Mime, &v.Nombre, &creado); err != nil {
			return nil, err
		}
		v.Creado, _ = time.Parse(time.RFC3339, creado)
		out = append(out, v)
	}
	return out, filas.Err()
}

// ObtenerVersion devuelve una versión concreta si es del usuario (para ver/descargar/restaurar).
func (a Almacen) ObtenerVersion(ctx context.Context, usuarioID, versionID int64) (*Version, error) {
	var v Version
	var creado string
	err := a.BD.QueryRowContext(ctx,
		`SELECT id, archivo_id, hash, ruta, tamano, mime, nombre, creado
		   FROM versiones_archivo WHERE id = ? AND usuario_id = ?`, versionID, usuarioID).
		Scan(&v.ID, &v.ArchivoID, &v.Hash, &v.Ruta, &v.Tamano, &v.Mime, &v.Nombre, &creado)
	if err != nil {
		return nil, nil
	}
	v.Creado, _ = time.Parse(time.RFC3339, creado)
	return &v, nil
}

// RestaurarVersion hace que el contenido ACTUAL del fichero pase a ser el de una versión anterior.
// El contenido que había (antes de restaurar) se guarda a su vez como versión (no se pierde nada).
func (a Almacen) RestaurarVersion(ctx context.Context, usuarioID, versionID int64) error {
	v, err := a.ObtenerVersion(ctx, usuarioID, versionID)
	if err != nil || v == nil {
		return errors.New("esa versión no existe o no es tuya")
	}
	f, err := a.Obtener(ctx, v.ArchivoID, usuarioID)
	if err != nil {
		return err
	}
	if f == nil {
		return errors.New("el fichero ya no existe")
	}
	if f.Hash == v.Hash {
		return nil // ya es ese contenido
	}
	// Guardar el contenido vivo actual como versión.
	if _, err := a.BD.ExecContext(ctx,
		`INSERT INTO versiones_archivo (archivo_id, usuario_id, hash, ruta, tamano, mime, nombre)
		 VALUES (?,?,?,?,?,?,?)`,
		f.ID, usuarioID, f.Hash, f.Ruta, f.Tamano, f.Mime, f.Nombre); err != nil {
		return err
	}
	// Apuntar el fichero al contenido de la versión elegida.
	if _, err := a.BD.ExecContext(ctx,
		`UPDATE archivos SET hash = ?, ruta = ?, tamano = ?, mime = ?, actualizado = ?
		  WHERE id = ? AND usuario_id = ?`,
		v.Hash, v.Ruta, v.Tamano, v.Mime, ahora(), f.ID, usuarioID); err != nil {
		return err
	}
	// La versión elegida deja de ser «versión» (ahora es el contenido vivo): se quita del histórico.
	_, _ = a.BD.ExecContext(ctx, `DELETE FROM versiones_archivo WHERE id = ? AND usuario_id = ?`, versionID, usuarioID)
	a.podarVersiones(ctx, usuarioID, f.ID)
	return nil
}

// ContarVersiones dice cuántas versiones tiene un fichero (para enseñarlo en la lista).
func (a Almacen) ContarVersiones(ctx context.Context, usuarioID, archivoID int64) int {
	var n int
	_ = a.BD.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM versiones_archivo WHERE archivo_id = ? AND usuario_id = ?`,
		archivoID, usuarioID).Scan(&n)
	return n
}

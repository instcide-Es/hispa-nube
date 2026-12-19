// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Compartir de CARPETAS y FICHEROS (fase 4): «compartido conmigo» y resolución de permisos.
// Reutiliza las mismas tablas (comparticiones) y la misma idea que álbumes/fotos. Una carpeta
// compartida da acceso a TODO su contenido (subcarpetas y ficheros, a cualquier profundidad): el
// permiso se resuelve subiendo por la cadena de carpetas hasta la raíz.
package compartir

import (
	"context"
	"database/sql"
)

// CarpetaCompartida es una carpeta que alguien ha compartido conmigo.
type CarpetaCompartida struct {
	CarpetaID int64
	Nombre    string
	Dueno     string
	Permiso   string // 'ver' | 'editar'
	NumSub    int
	NumFich   int
}

// CarpetasCompartidasConmigo lista las carpetas compartidas con el usuario (por nombre o grupo).
func CarpetasCompartidasConmigo(ctx context.Context, bd *sql.DB, usuarioID int64) ([]CarpetaCompartida, error) {
	filas, err := bd.QueryContext(ctx, `
		SELECT ca.id, ca.nombre, COALESCE(du.usuario,''),
		       MAX(CASE WHEN c.permiso = 'editar' THEN 2 ELSE 1 END) AS permiso_max,
		       (SELECT COUNT(*) FROM carpetas s WHERE s.padre_id = ca.id AND s.borrado = 0),
		       (SELECT COUNT(*) FROM archivos f WHERE f.carpeta_id = ca.id AND f.borrado = 0)
		  FROM comparticiones c
		  JOIN carpetas ca ON c.tipo_recurso = 'carpeta' AND ca.id = c.recurso_id AND ca.borrado = 0
		  LEFT JOIN usuarios du ON du.id = ca.usuario_id
		 WHERE ( (c.destino_tipo = 'usuario' AND c.destino_id = ?)
		      OR (c.destino_tipo = 'grupo'   AND c.destino_id IN
		            (SELECT grupo_id FROM grupo_usuarios WHERE usuario_id = ?)) )
		 GROUP BY ca.id, ca.nombre, du.usuario
		 ORDER BY ca.nombre COLLATE NOCASE`, usuarioID, usuarioID)
	if err != nil {
		return nil, err
	}
	defer filas.Close()
	var out []CarpetaCompartida
	for filas.Next() {
		var c CarpetaCompartida
		var pm int
		if err := filas.Scan(&c.CarpetaID, &c.Nombre, &c.Dueno, &pm, &c.NumSub, &c.NumFich); err != nil {
			return nil, err
		}
		c.Permiso = permisoTexto(pm)
		out = append(out, c)
	}
	return out, filas.Err()
}

// FicheroCompartido es un fichero suelto que alguien ha compartido conmigo (no por carpeta).
type FicheroCompartido struct {
	ArchivoID int64
	Nombre    string
	Dueno     string
	Mime      string
	Tamano    int64
	Permiso   string
}

// ArchivosCompartidosConmigo lista los ficheros compartidos DIRECTAMENTE conmigo (no los que
// cuelgan de una carpeta compartida: esos se ven entrando en la carpeta).
func ArchivosCompartidosConmigo(ctx context.Context, bd *sql.DB, usuarioID int64) ([]FicheroCompartido, error) {
	filas, err := bd.QueryContext(ctx, `
		SELECT fi.id, fi.nombre, COALESCE(du.usuario,''), fi.mime, fi.tamano,
		       MAX(CASE WHEN c.permiso = 'editar' THEN 2 ELSE 1 END) AS permiso_max
		  FROM comparticiones c
		  JOIN archivos fi ON c.tipo_recurso = 'fichero' AND fi.id = c.recurso_id AND fi.borrado = 0
		  LEFT JOIN usuarios du ON du.id = fi.usuario_id
		 WHERE ( (c.destino_tipo = 'usuario' AND c.destino_id = ?)
		      OR (c.destino_tipo = 'grupo'   AND c.destino_id IN
		            (SELECT grupo_id FROM grupo_usuarios WHERE usuario_id = ?)) )
		 GROUP BY fi.id, fi.nombre, du.usuario, fi.mime, fi.tamano
		 ORDER BY fi.nombre COLLATE NOCASE`, usuarioID, usuarioID)
	if err != nil {
		return nil, err
	}
	defer filas.Close()
	var out []FicheroCompartido
	for filas.Next() {
		var f FicheroCompartido
		var pm int
		if err := filas.Scan(&f.ArchivoID, &f.Nombre, &f.Dueno, &f.Mime, &f.Tamano, &pm); err != nil {
			return nil, err
		}
		f.Permiso = permisoTexto(pm)
		out = append(out, f)
	}
	return out, filas.Err()
}

// PermisoSobreCarpeta resuelve qué puede hacer un usuario con una carpeta:
//   - es el dueño         → (true,  "editar", true)
//   - compartida (ella o un ancestro) 'editar' → (false, "editar", true)
//   - compartida 'ver'    → (false, "ver",    true)
//   - nada                → (false, "",       false)
func PermisoSobreCarpeta(ctx context.Context, bd *sql.DB, usuarioID, carpetaID int64) (dueno bool, permiso string, ok bool) {
	var propietario int64
	err := bd.QueryRowContext(ctx,
		`SELECT usuario_id FROM carpetas WHERE id = ? AND borrado = 0`, carpetaID).Scan(&propietario)
	if err != nil {
		return false, "", false
	}
	if propietario == usuarioID {
		return true, PermisoEditar, true
	}
	pm := permisoEnCadenaCarpetas(ctx, bd, usuarioID, carpetaID)
	if pm == 0 {
		return false, "", false
	}
	return false, permisoTexto(pm), true
}

// PuedeVerArchivoCompartido dice si un usuario puede acceder a un fichero por alguna compartición:
// porque el fichero en sí está compartido con él, o porque está dentro de una carpeta compartida
// (ella o un ancestro). Devuelve también el permiso efectivo. NO cuenta ser el dueño.
func PuedeVerArchivoCompartido(ctx context.Context, bd *sql.DB, usuarioID, archivoID int64) (bool, string) {
	var carpetaID sql.NullInt64
	err := bd.QueryRowContext(ctx,
		`SELECT carpeta_id FROM archivos WHERE id = ? AND borrado = 0`, archivoID).Scan(&carpetaID)
	if err != nil {
		return false, ""
	}
	pm := permisoComparticionFichero(ctx, bd, usuarioID, archivoID)
	if carpetaID.Valid && carpetaID.Int64 != 0 {
		if p := permisoEnCadenaCarpetas(ctx, bd, usuarioID, carpetaID.Int64); p > pm {
			pm = p
		}
	}
	if pm == 0 {
		return false, ""
	}
	return true, permisoTexto(pm)
}

// --- Ayudantes de permisos -------------------------------------------------------------------

func permisoTexto(pm int) string {
	if pm >= 2 {
		return PermisoEditar
	}
	return PermisoVer
}

// permisoComparticionCarpeta devuelve el permiso (0/1/2) de UNA carpeta concreta para el usuario.
func permisoComparticionCarpeta(ctx context.Context, bd *sql.DB, usuarioID, carpetaID int64) int {
	var pm int
	_ = bd.QueryRowContext(ctx, `
		SELECT COALESCE(MAX(CASE WHEN permiso = 'editar' THEN 2 ELSE 1 END), 0)
		  FROM comparticiones
		 WHERE tipo_recurso = 'carpeta' AND recurso_id = ?
		   AND ( (destino_tipo = 'usuario' AND destino_id = ?)
		      OR (destino_tipo = 'grupo'   AND destino_id IN
		            (SELECT grupo_id FROM grupo_usuarios WHERE usuario_id = ?)) )`,
		carpetaID, usuarioID, usuarioID).Scan(&pm)
	return pm
}

func permisoComparticionFichero(ctx context.Context, bd *sql.DB, usuarioID, archivoID int64) int {
	var pm int
	_ = bd.QueryRowContext(ctx, `
		SELECT COALESCE(MAX(CASE WHEN permiso = 'editar' THEN 2 ELSE 1 END), 0)
		  FROM comparticiones
		 WHERE tipo_recurso = 'fichero' AND recurso_id = ?
		   AND ( (destino_tipo = 'usuario' AND destino_id = ?)
		      OR (destino_tipo = 'grupo'   AND destino_id IN
		            (SELECT grupo_id FROM grupo_usuarios WHERE usuario_id = ?)) )`,
		archivoID, usuarioID, usuarioID).Scan(&pm)
	return pm
}

// permisoEnCadenaCarpetas sube por la cadena de carpetas (carpetaID y sus ancestros) y devuelve
// el permiso MÁXIMO que el usuario tenga sobre cualquiera de ellas. Protegido contra ciclos.
func permisoEnCadenaCarpetas(ctx context.Context, bd *sql.DB, usuarioID, carpetaID int64) int {
	max := 0
	visto := map[int64]bool{}
	id := carpetaID
	for id != 0 {
		if visto[id] {
			break
		}
		visto[id] = true
		if p := permisoComparticionCarpeta(ctx, bd, usuarioID, id); p > max {
			max = p
		}
		var padre sql.NullInt64
		if err := bd.QueryRowContext(ctx,
			`SELECT padre_id FROM carpetas WHERE id = ? AND borrado = 0`, id).Scan(&padre); err != nil {
			break
		}
		if padre.Valid {
			id = padre.Int64
		} else {
			id = 0
		}
	}
	return max
}

// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Paquete albumes: crear álbumes, añadir/quitar fotos y listarlos. Todo acotado al usuario:
// un usuario solo ve y toca sus álbumes y sus fotos.
package albumes

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// Album es un álbum del usuario, con su número de fotos y una foto de portada.
type Album struct {
	ID        int64     `json:"id"`
	Nombre    string    `json:"nombre"`
	Creado    time.Time `json:"creado"`
	NumFotos  int       `json:"num_fotos"`
	PortadaID int64     `json:"portada_id"` // 0 si está vacío
}

// Crear hace un álbum nuevo para el usuario y devuelve su id.
func Crear(ctx context.Context, bd *sql.DB, usuarioID int64, nombre string) (int64, error) {
	nombre = strings.TrimSpace(nombre)
	if nombre == "" {
		return 0, errors.New("el álbum necesita un nombre")
	}
	if len([]rune(nombre)) > 120 {
		return 0, errors.New("el nombre del álbum es demasiado largo")
	}
	res, err := bd.ExecContext(ctx,
		`INSERT INTO albumes (usuario_id, nombre) VALUES (?, ?)`, usuarioID, nombre)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// Listar devuelve los álbumes del usuario con su recuento y una portada.
func Listar(ctx context.Context, bd *sql.DB, usuarioID int64) ([]Album, error) {
	filas, err := bd.QueryContext(ctx, `
		SELECT a.id, a.nombre, a.creado,
		       (SELECT COUNT(*) FROM album_fotos af
		          JOIN fotos f ON f.id = af.foto_id
		         WHERE af.album_id = a.id AND f.borrado = 0) AS num,
		       COALESCE((SELECT af.foto_id FROM album_fotos af
		                   JOIN fotos f ON f.id = af.foto_id
		                  WHERE af.album_id = a.id AND f.borrado = 0
		                  ORDER BY f.tomada DESC, f.id DESC LIMIT 1), 0) AS portada
		  FROM albumes a
		 WHERE a.usuario_id = ?
		 ORDER BY a.creado DESC`, usuarioID)
	if err != nil {
		return nil, err
	}
	defer filas.Close()
	var lista []Album
	for filas.Next() {
		var a Album
		var creado string
		if err := filas.Scan(&a.ID, &a.Nombre, &creado, &a.NumFotos, &a.PortadaID); err != nil {
			return nil, err
		}
		a.Creado, _ = time.Parse(time.RFC3339, creado)
		lista = append(lista, a)
	}
	return lista, filas.Err()
}

// Obtener devuelve un álbum si es del usuario (si no, nil).
func Obtener(ctx context.Context, bd *sql.DB, albumID, usuarioID int64) (*Album, error) {
	var a Album
	var creado string
	err := bd.QueryRowContext(ctx,
		`SELECT id, nombre, creado FROM albumes WHERE id = ? AND usuario_id = ?`,
		albumID, usuarioID).Scan(&a.ID, &a.Nombre, &creado)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	a.Creado, _ = time.Parse(time.RFC3339, creado)
	return &a, nil
}

// FotoEnAlbum es cada foto de un álbum (lo mínimo para pintarlo).
type FotoEnAlbum struct {
	ID         int64  `json:"id"`
	Tipo       string `json:"tipo"`
	MiniEstado string `json:"mini"`
	DuracionS  int    `json:"duracion"`
}

// FotosDe devuelve las fotos de un álbum (comprobando antes que el álbum es del usuario).
func FotosDe(ctx context.Context, bd *sql.DB, albumID, usuarioID int64) ([]FotoEnAlbum, error) {
	filas, err := bd.QueryContext(ctx, `
		SELECT f.id, f.tipo, f.mini_estado, f.duracion_s
		  FROM album_fotos af
		  JOIN fotos f   ON f.id = af.foto_id
		  JOIN albumes a ON a.id = af.album_id
		 WHERE af.album_id = ? AND a.usuario_id = ? AND f.usuario_id = ? AND f.borrado = 0
		 ORDER BY f.tomada DESC, f.id DESC`, albumID, usuarioID, usuarioID)
	if err != nil {
		return nil, err
	}
	defer filas.Close()
	var lista []FotoEnAlbum
	for filas.Next() {
		var f FotoEnAlbum
		if err := filas.Scan(&f.ID, &f.Tipo, &f.MiniEstado, &f.DuracionS); err != nil {
			return nil, err
		}
		lista = append(lista, f)
	}
	return lista, filas.Err()
}

// Anadir mete fotos (del usuario) en un álbum (del usuario). Ignora las que ya estén.
// Devuelve cuántas se añadieron de nuevas.
func Anadir(ctx context.Context, bd *sql.DB, albumID, usuarioID int64, fotoIDs []int64) (int, error) {
	if err := comprobarPropiedad(ctx, bd, albumID, usuarioID); err != nil {
		return 0, err
	}
	n := 0
	for _, fid := range fotoIDs {
		// Solo si la foto es del mismo usuario.
		res, err := bd.ExecContext(ctx, `
			INSERT OR IGNORE INTO album_fotos (album_id, foto_id)
			SELECT ?, ? WHERE EXISTS (SELECT 1 FROM fotos WHERE id = ? AND usuario_id = ?)`,
			albumID, fid, fid, usuarioID)
		if err != nil {
			return n, err
		}
		if af, _ := res.RowsAffected(); af > 0 {
			n++
		}
	}
	return n, nil
}

// Quitar saca fotos de un álbum (del usuario).
func Quitar(ctx context.Context, bd *sql.DB, albumID, usuarioID int64, fotoIDs []int64) error {
	if err := comprobarPropiedad(ctx, bd, albumID, usuarioID); err != nil {
		return err
	}
	for _, fid := range fotoIDs {
		if _, err := bd.ExecContext(ctx,
			`DELETE FROM album_fotos WHERE album_id = ? AND foto_id = ?`, albumID, fid); err != nil {
			return err
		}
	}
	return nil
}

// Borrar elimina un álbum del usuario (las fotos NO se borran, solo el álbum).
func Borrar(ctx context.Context, bd *sql.DB, albumID, usuarioID int64) error {
	if err := comprobarPropiedad(ctx, bd, albumID, usuarioID); err != nil {
		return err
	}
	_, err := bd.ExecContext(ctx, `DELETE FROM albumes WHERE id = ? AND usuario_id = ?`, albumID, usuarioID)
	return err
}

func comprobarPropiedad(ctx context.Context, bd *sql.DB, albumID, usuarioID int64) error {
	a, err := Obtener(ctx, bd, albumID, usuarioID)
	if err != nil {
		return err
	}
	if a == nil {
		return errors.New("el álbum no existe o no es tuyo")
	}
	return nil
}

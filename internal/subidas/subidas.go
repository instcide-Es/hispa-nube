// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Paquete subidas: subidas reanudables por trozos para la app Android (fase 2).
//
// La app sube cada foto/vídeo en trozos. Si se corta la red o se cierra la app, al volver
// pregunta cuántos bytes hay recibidos y continúa desde ahí (no empieza de cero). El estado de
// cada subida a medias vive en la tabla «subidas» y los bytes en un fichero temporal del NVMe.
//
// Para que no se suba dos veces lo mismo (ni aunque se reinstale la app), hay dos defensas:
//  1. Antes de empezar, la app pregunta por el hash (ver /api/v1/tiene y fotos.Ingesta): si el
//     servidor ya tiene esa foto, la app la marca «copiada» sin subir ni un byte.
//  2. La clave (usuario_id, hash) de esta tabla hace que reintentar la MISMA foto reaproveche
//     la subida a medias en vez de crear otra.
package subidas

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// Subida es una subida en curso.
type Subida struct {
	ID        string
	UsuarioID int64
	Hash      string
	Nombre    string
	Tamano    int64
	Recibido  int64
	RutaTmp   string
	TomadaMS  int64
	Origen    string // carpeta de origen del medio (tal cual la manda la app); se normaliza al ingerir
}

// Almacen agrupa lo que el paquete necesita del entorno.
type Almacen struct {
	BD     *sql.DB
	DirTmp string // carpeta de temporales de subida (en el NVMe), p. ej. datos/tmp/subidas
}

// idOpaco genera un identificador aleatorio para la subida.
func idOpaco() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// Iniciar abre (o recupera) una subida para (usuario, hash). Si ya existe una a medias para esa
// misma foto, la devuelve con los bytes ya recibidos para que la app continúe. Crea el temporal.
func (a Almacen) Iniciar(ctx context.Context, usuarioID int64, hash, nombre string, tamano, tomadaMS int64, origen string) (*Subida, error) {
	// ¿Ya hay una subida a medias para esta foto de este usuario?
	if s, err := a.PorHash(ctx, usuarioID, hash); err != nil {
		return nil, err
	} else if s != nil {
		// Recalcular los bytes realmente presentes en el temporal (defensa ante incoherencias).
		s.Recibido = tamanoFichero(s.RutaTmp)
		_, _ = a.BD.ExecContext(ctx, `UPDATE subidas SET recibido = ? WHERE id = ?`, s.Recibido, s.ID)
		return s, nil
	}

	if err := os.MkdirAll(a.DirTmp, 0o750); err != nil {
		return nil, fmt.Errorf("preparar carpeta de subidas: %w", err)
	}
	id, err := idOpaco()
	if err != nil {
		return nil, err
	}
	rutaTmp := filepath.Join(a.DirTmp, id+".parcial")
	// Crear el temporal vacío.
	f, err := os.OpenFile(rutaTmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o640)
	if err != nil {
		return nil, fmt.Errorf("crear temporal de subida: %w", err)
	}
	f.Close()

	_, err = a.BD.ExecContext(ctx,
		`INSERT INTO subidas (id, usuario_id, hash, nombre, tamano, recibido, ruta_tmp, tomada_ms, origen)
		 VALUES (?,?,?,?,?,0,?,?,?)`,
		id, usuarioID, hash, nombre, tamano, rutaTmp, tomadaMS, origen)
	if err != nil {
		os.Remove(rutaTmp)
		return nil, fmt.Errorf("registrar subida: %w", err)
	}
	return &Subida{ID: id, UsuarioID: usuarioID, Hash: hash, Nombre: nombre,
		Tamano: tamano, Recibido: 0, RutaTmp: rutaTmp, TomadaMS: tomadaMS, Origen: origen}, nil
}

// Obtener devuelve una subida por su id SOLO si pertenece al usuario (aislamiento por usuario).
func (a Almacen) Obtener(ctx context.Context, id string, usuarioID int64) (*Subida, error) {
	return escanear(a.BD.QueryRowContext(ctx,
		`SELECT id, usuario_id, hash, nombre, tamano, recibido, ruta_tmp, tomada_ms, origen
		   FROM subidas WHERE id = ? AND usuario_id = ?`, id, usuarioID))
}

// PorHash devuelve la subida a medias de (usuario, hash) si existe.
func (a Almacen) PorHash(ctx context.Context, usuarioID int64, hash string) (*Subida, error) {
	return escanear(a.BD.QueryRowContext(ctx,
		`SELECT id, usuario_id, hash, nombre, tamano, recibido, ruta_tmp, tomada_ms, origen
		   FROM subidas WHERE usuario_id = ? AND hash = ?`, usuarioID, hash))
}

// EscribirTrozo añade un trozo de bytes en «offset». El offset debe coincidir con los bytes ya
// recibidos (escritura secuencial, que es lo robusto y simple). Si no coincide, devuelve
// ErrOffset y el llamante debe reconsultar cuántos bytes hay y reanudar desde ahí. Devuelve los
// bytes recibidos tras escribir.
var ErrOffset = errors.New("el offset no coincide con los bytes recibidos")

func (a Almacen) EscribirTrozo(ctx context.Context, s *Subida, offset int64, cuerpo io.Reader, maxTotal int64) (int64, error) {
	if offset != s.Recibido {
		return s.Recibido, ErrOffset
	}
	f, err := os.OpenFile(s.RutaTmp, os.O_WRONLY, 0o640)
	if err != nil {
		return s.Recibido, fmt.Errorf("abrir temporal: %w", err)
	}
	defer f.Close()
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return s.Recibido, err
	}
	// Tope de seguridad: nunca escribir más allá del tamaño declarado ni del máximo absoluto.
	resto := maxTotal - offset
	if s.Tamano > 0 && s.Tamano-offset < resto {
		resto = s.Tamano - offset
	}
	if resto < 0 {
		resto = 0
	}
	n, err := io.Copy(f, io.LimitReader(cuerpo, resto+1))
	if err != nil {
		return s.Recibido, fmt.Errorf("escribir trozo: %w", err)
	}
	if n > resto {
		// El cliente mandó más de lo declarado: recortar y avisar.
		return s.Recibido, fmt.Errorf("el trozo excede el tamaño declarado")
	}
	if err := f.Sync(); err != nil {
		return s.Recibido, err
	}
	s.Recibido = offset + n
	if _, err := a.BD.ExecContext(ctx,
		`UPDATE subidas SET recibido = ?, actualizada = ? WHERE id = ?`,
		s.Recibido, time.Now().UTC().Format(time.RFC3339), s.ID); err != nil {
		return s.Recibido, err
	}
	return s.Recibido, nil
}

// Verificar comprueba que el temporal está completo y su sha256 coincide con el esperado.
func (a Almacen) Verificar(s *Subida) error {
	if s.Tamano > 0 && s.Recibido != s.Tamano {
		return fmt.Errorf("faltan bytes: recibido %d de %d", s.Recibido, s.Tamano)
	}
	suma, err := sha256Fichero(s.RutaTmp)
	if err != nil {
		return err
	}
	if suma != s.Hash {
		return fmt.Errorf("el contenido no coincide con el hash declarado")
	}
	return nil
}

// Cerrar borra la fila de la subida y su temporal (tras completar o al cancelar).
func (a Almacen) Cerrar(ctx context.Context, s *Subida) {
	_, _ = a.BD.ExecContext(ctx, `DELETE FROM subidas WHERE id = ?`, s.ID)
	_ = os.Remove(s.RutaTmp)
}

// ResumenAbiertas devuelve cuántas subidas a medias tiene el usuario y la suma de sus tamaños
// DECLARADOS. Sirve para que las subidas a medias cuenten para la cuota y para limitar cuántas
// puede tener abiertas a la vez (N-20): si no, se podrían abrir muchas con hashes distintos y
// llenar el disco de temporales sin que cuenten para nada.
func (a Almacen) ResumenAbiertas(ctx context.Context, usuarioID int64) (n int, bytes int64, err error) {
	err = a.BD.QueryRowContext(ctx,
		`SELECT COUNT(*), COALESCE(SUM(tamano),0) FROM subidas WHERE usuario_id = ?`, usuarioID).
		Scan(&n, &bytes)
	return n, bytes, err
}

// PodarAntiguas borra las subidas a medias que no se tocan desde antes de «limite» (abandonadas),
// quitando su fila y su temporal. Devuelve cuántas podó. Se llama en el mantenimiento periódico.
func (a Almacen) PodarAntiguas(ctx context.Context, limite time.Time) (int, error) {
	corte := limite.UTC().Format(time.RFC3339)
	filas, err := a.BD.QueryContext(ctx,
		`SELECT id, ruta_tmp FROM subidas WHERE actualizada < ?`, corte)
	if err != nil {
		return 0, err
	}
	type aborto struct{ id, ruta string }
	var lista []aborto
	for filas.Next() {
		var x aborto
		if err := filas.Scan(&x.id, &x.ruta); err != nil {
			filas.Close()
			return 0, err
		}
		lista = append(lista, x)
	}
	filas.Close()
	n := 0
	for _, x := range lista {
		if _, err := a.BD.ExecContext(ctx, `DELETE FROM subidas WHERE id = ?`, x.id); err == nil {
			_ = os.Remove(x.ruta)
			n++
		}
	}
	return n, nil
}

// --- Ayudantes ---------------------------------------------------------------------------------

func escanear(fila *sql.Row) (*Subida, error) {
	var s Subida
	err := fila.Scan(&s.ID, &s.UsuarioID, &s.Hash, &s.Nombre, &s.Tamano, &s.Recibido, &s.RutaTmp, &s.TomadaMS, &s.Origen)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func tamanoFichero(ruta string) int64 {
	info, err := os.Stat(ruta)
	if err != nil {
		return 0
	}
	return info.Size()
}

func sha256Fichero(ruta string) (string, error) {
	f, err := os.Open(ruta)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

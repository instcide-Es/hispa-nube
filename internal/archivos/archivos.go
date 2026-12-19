// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Paquete archivos: el gestor de ARCHIVOS, CARPETAS y DOCUMENTOS (fase 4). Guarda ficheros de
// cualquier tipo en una zona propia del disco, organizados en un árbol de carpetas por usuario,
// con papelera, cuota, dedupe por hash y descarga (incluida una carpeta entera en zip).
//
// SEGURIDAD de rutas: el blob de cada fichero se guarda en
//
//	<raíz>/<usuario_id>/<hash[:2]>/<hash>
//
// es decir, con el id NUMÉRICO del usuario y el sha256 (hex) del contenido. NUNCA se usa el
// nombre que pone el usuario como parte de la ruta, así que no hay manera de escaparse con «../»
// ni con barras: el nombre real vive solo en la base de datos. El original se guarda TAL CUAL
// (nunca se recodifica ni se toca).
package archivos

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Archivo es una fila de la tabla archivos (un fichero dentro de una carpeta).
type Archivo struct {
	ID          int64
	UsuarioID   int64
	CarpetaID   int64 // 0 = raíz
	Nombre      string
	Hash        string
	Ruta        string
	Tamano      int64
	Mime        string
	Borrado     bool
	BorradoEn   time.Time
	Favorito    bool
	Creado      time.Time
	Actualizado time.Time
}

// Resultado de ingerir un fichero.
type Resultado struct {
	Estado string // "guardado" | "duplicado"
	ID     int64
	Hash   string
}

// Almacen agrupa lo que el paquete necesita del entorno.
type Almacen struct {
	BD           *sql.DB
	RutaArchivos string // raíz de la zona de archivos en disco (ver cabecera del paquete)
}

// --- Nombres seguros -------------------------------------------------------------------------

// ErrNombre se devuelve cuando un nombre de carpeta o fichero no vale.
var ErrNombre = errors.New("nombre no válido")

const maxNombre = 200

// LimpiarNombre deja un nombre apto para MOSTRAR y guardar en la base: quita separadores de ruta
// y caracteres de control, recorta y limita el largo. NO es la ruta en disco (esa se hace con el
// id del usuario y el hash), pero aun así saneamos para que un nombre con «../» o barras no
// confunda a nadie ni rompa un zip. Si queda vacío, devuelve "archivo".
func LimpiarNombre(n string) string {
	n = strings.TrimSpace(n)
	// Quitar separadores de ruta y caracteres de control.
	var b strings.Builder
	for _, r := range n {
		switch {
		case r == '/' || r == '\\':
			b.WriteRune('_')
		case r < 0x20 || r == 0x7f:
			// control: se descarta
		default:
			b.WriteRune(r)
		}
	}
	n = strings.TrimSpace(b.String())
	// «.» y «..» como nombre completo no valen.
	if n == "." || n == ".." {
		n = "_"
	}
	if n == "" {
		n = "archivo"
	}
	if len([]rune(n)) > maxNombre {
		n = string([]rune(n)[:maxNombre])
	}
	return n
}

// validarNombre comprueba un nombre que teclea el usuario (carpeta nueva, renombrar). Es más
// estricto que LimpiarNombre: rechaza en vez de arreglar, para que el usuario vea el error.
func validarNombre(n string) (string, error) {
	n = strings.TrimSpace(n)
	if n == "" || n == "." || n == ".." {
		return "", ErrNombre
	}
	if strings.ContainsAny(n, "/\\") || strings.ContainsRune(n, 0) {
		return "", ErrNombre
	}
	for _, r := range n {
		if r < 0x20 || r == 0x7f {
			return "", ErrNombre
		}
	}
	if len([]rune(n)) > maxNombre {
		return "", fmt.Errorf("%w: demasiado largo", ErrNombre)
	}
	return n, nil
}

// --- Ingesta de un fichero -------------------------------------------------------------------

// Ingerir añade un fichero a la carpeta indicada del usuario a partir de un temporal ya en disco:
//  1. calcula el sha256 y el tamaño,
//  2. si el usuario ya tiene ese contenido (mismo hash), REUTILIZA el blob en disco (dedupe) y
//     solo crea una fila nueva (no copia los bytes otra vez),
//  3. si no, copia el blob a <raíz>/<usuario_id>/<hash[:2]>/<hash>,
//  4. inserta la fila; si el nombre ya existe en esa carpeta, le añade « (2)», « (3)»…
//
// El llamante comprueba la CUOTA antes (contando como bytes nuevos 0 si el blob ya existía).
func (a Almacen) Ingerir(ctx context.Context, usuarioID, carpetaID int64, nombre, rutaTmp, mime string) (Resultado, error) {
	nombre = LimpiarNombre(nombre)

	hash, tamano, err := hashFichero(rutaTmp)
	if err != nil {
		return Resultado{}, err
	}

	// ¿Carpeta válida y del usuario? (0 = raíz, siempre válida)
	if carpetaID != 0 {
		var n int
		if err := a.BD.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM carpetas WHERE id = ? AND usuario_id = ? AND borrado = 0`,
			carpetaID, usuarioID).Scan(&n); err != nil {
			return Resultado{}, err
		}
		if n == 0 {
			return Resultado{}, errors.New("esa carpeta no existe o no es tuya")
		}
	}

	// ¿Ya existe el blob de este contenido para este usuario? → reutilizar (dedupe por usuario).
	destino, existia := "", false
	var rutaPrevia string
	err = a.BD.QueryRowContext(ctx,
		`SELECT ruta FROM archivos WHERE usuario_id = ? AND hash = ? LIMIT 1`, usuarioID, hash).Scan(&rutaPrevia)
	if err == nil && rutaPrevia != "" {
		destino, existia = rutaPrevia, true
	} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Resultado{}, err
	}

	if !existia {
		destino = a.rutaBlob(usuarioID, hash)
		if err := os.MkdirAll(filepath.Dir(destino), 0o750); err != nil {
			return Resultado{}, fmt.Errorf("crear carpeta de archivos: %w", err)
		}
		if err := copiarFichero(rutaTmp, destino); err != nil {
			return Resultado{}, fmt.Errorf("guardar fichero: %w", err)
		}
	}

	if strings.TrimSpace(mime) == "" {
		mime = DetectarMime(nombre, rutaTmp)
	}

	// Colocar en la carpeta: si ya hay un fichero con ese nombre y contenido DISTINTO, se versiona
	// (la versión anterior pasa al histórico); si es el mismo contenido, queda como duplicado.
	return a.colocarEnCarpeta(ctx, usuarioID, carpetaID, nombre, hash, destino, tamano, mime)
}

// CrearReferenciaSiExiste crea una fila nueva que apunta a un blob que el usuario YA tiene (mismo
// hash), SIN volver a subir ni copiar nada (dedupe por hash por usuario). Devuelve (id, true) si
// el blob existía, o (0, false) si no (entonces hay que subir el contenido de verdad).
func (a Almacen) CrearReferenciaSiExiste(ctx context.Context, usuarioID, carpetaID int64, nombre, hash string) (int64, bool, error) {
	var ruta, mime string
	var tamano int64
	err := a.BD.QueryRowContext(ctx,
		`SELECT ruta, tamano, mime FROM archivos WHERE usuario_id = ? AND hash = ? LIMIT 1`,
		usuarioID, hash).Scan(&ruta, &tamano, &mime)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	if carpetaID != 0 {
		var n int
		if err := a.BD.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM carpetas WHERE id = ? AND usuario_id = ? AND borrado = 0`,
			carpetaID, usuarioID).Scan(&n); err != nil {
			return 0, false, err
		}
		if n == 0 {
			return 0, false, errors.New("esa carpeta no existe o no es tuya")
		}
	}
	res, err := a.colocarEnCarpeta(ctx, usuarioID, carpetaID, LimpiarNombre(nombre), hash, ruta, tamano, mime)
	if err != nil {
		return 0, false, err
	}
	return res.ID, true, nil
}

// BlobExiste dice si el usuario ya tiene en disco un fichero con ese contenido (para la cuota:
// si ya existe, subirlo otra vez no ocupa bytes nuevos).
func (a Almacen) BlobExiste(ctx context.Context, usuarioID int64, hash string) bool {
	var n int
	_ = a.BD.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM archivos WHERE usuario_id = ? AND hash = ?`, usuarioID, hash).Scan(&n)
	return n > 0
}

// rutaBlob construye la ruta física del blob: <raíz>/<usuario_id>/<hash[:2]>/<hash>.
func (a Almacen) rutaBlob(usuarioID int64, hash string) string {
	sub := "00"
	if len(hash) >= 2 {
		sub = hash[:2]
	}
	return filepath.Join(a.RutaArchivos, fmt.Sprintf("%d", usuarioID), sub, hash)
}

// nombreLibre devuelve un nombre que no choque con otro activo en la misma carpeta.
func (a Almacen) nombreLibre(ctx context.Context, usuarioID, carpetaID int64, nombre string) string {
	existe := func(n string) bool {
		var c int
		_ = a.BD.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM archivos
			  WHERE usuario_id = ? AND IFNULL(carpeta_id,0) = ? AND nombre = ? AND borrado = 0`,
			usuarioID, carpetaID, n).Scan(&c)
		return c > 0
	}
	if !existe(nombre) {
		return nombre
	}
	ext := filepath.Ext(nombre)
	base := strings.TrimSuffix(nombre, ext)
	for i := 2; i < 10000; i++ {
		cand := fmt.Sprintf("%s (%d)%s", base, i, ext)
		if !existe(cand) {
			return cand
		}
	}
	return fmt.Sprintf("%s-%d%s", base, time.Now().UnixNano(), ext)
}

// --- Consultas de ficheros -------------------------------------------------------------------

// Obtener devuelve un fichero SOLO si es del usuario y está activo (borrado=0). Aislamiento.
func (a Almacen) Obtener(ctx context.Context, id, usuarioID int64) (*Archivo, error) {
	return a.obtener(ctx, `WHERE id = ? AND usuario_id = ? AND borrado = 0`, id, usuarioID)
}

// ObtenerEnPapelera devuelve un fichero del usuario que esté en la papelera.
func (a Almacen) ObtenerEnPapelera(ctx context.Context, id, usuarioID int64) (*Archivo, error) {
	return a.obtener(ctx, `WHERE id = ? AND usuario_id = ? AND borrado = 1`, id, usuarioID)
}

// ObtenerCualquiera devuelve un fichero por id SIN comprobar dueño (lo usa el motor de compartir
// DESPUÉS de comprobar el permiso; nunca se expone directo a una ruta). Debe estar activo.
func (a Almacen) ObtenerCualquiera(ctx context.Context, id int64) (*Archivo, error) {
	return a.obtener(ctx, `WHERE id = ? AND borrado = 0`, id)
}

func (a Almacen) obtener(ctx context.Context, filtro string, args ...any) (*Archivo, error) {
	var f Archivo
	var carpeta sql.NullInt64
	var borrado, favorito int
	var borradoEn, creado, actualizado string
	err := a.BD.QueryRowContext(ctx,
		`SELECT id, usuario_id, carpeta_id, nombre, hash, ruta, tamano, mime, borrado,
		        borrado_en, favorito, creado, actualizado FROM archivos `+filtro, args...).
		Scan(&f.ID, &f.UsuarioID, &carpeta, &f.Nombre, &f.Hash, &f.Ruta, &f.Tamano, &f.Mime,
			&borrado, &borradoEn, &favorito, &creado, &actualizado)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if carpeta.Valid {
		f.CarpetaID = carpeta.Int64
	}
	f.Borrado = borrado != 0
	f.Favorito = favorito != 0
	f.BorradoEn, _ = time.Parse(time.RFC3339, borradoEn)
	f.Creado, _ = time.Parse(time.RFC3339, creado)
	f.Actualizado, _ = time.Parse(time.RFC3339, actualizado)
	return &f, nil
}

func escanearArchivos(filas *sql.Rows) ([]Archivo, error) {
	var out []Archivo
	for filas.Next() {
		var f Archivo
		var carpeta sql.NullInt64
		var borrado, favorito int
		var borradoEn, creado, actualizado string
		if err := filas.Scan(&f.ID, &f.UsuarioID, &carpeta, &f.Nombre, &f.Hash, &f.Ruta, &f.Tamano,
			&f.Mime, &borrado, &borradoEn, &favorito, &creado, &actualizado); err != nil {
			return nil, err
		}
		if carpeta.Valid {
			f.CarpetaID = carpeta.Int64
		}
		f.Borrado = borrado != 0
		f.Favorito = favorito != 0
		f.BorradoEn, _ = time.Parse(time.RFC3339, borradoEn)
		f.Creado, _ = time.Parse(time.RFC3339, creado)
		f.Actualizado, _ = time.Parse(time.RFC3339, actualizado)
		out = append(out, f)
	}
	return out, filas.Err()
}

const columnasArchivo = `id, usuario_id, carpeta_id, nombre, hash, ruta, tamano, mime, borrado, borrado_en, favorito, creado, actualizado`

// ArchivosDeCarpeta lista los ficheros activos de una carpeta del usuario (orden alfabético).
func (a Almacen) ArchivosDeCarpeta(ctx context.Context, usuarioID, carpetaID int64) ([]Archivo, error) {
	filas, err := a.BD.QueryContext(ctx,
		`SELECT `+columnasArchivo+` FROM archivos
		  WHERE usuario_id = ? AND IFNULL(carpeta_id,0) = ? AND borrado = 0
		  ORDER BY nombre COLLATE NOCASE`, usuarioID, carpetaID)
	if err != nil {
		return nil, err
	}
	defer filas.Close()
	return escanearArchivos(filas)
}

// --- Renombrar, mover, papelera --------------------------------------------------------------

// Renombrar cambia el nombre de un fichero del usuario.
func (a Almacen) Renombrar(ctx context.Context, usuarioID, id int64, nombre string) error {
	n, err := validarNombre(nombre)
	if err != nil {
		return err
	}
	f, err := a.Obtener(ctx, id, usuarioID)
	if err != nil {
		return err
	}
	if f == nil {
		return errors.New("ese fichero no existe o no es tuyo")
	}
	if existeNombreArchivo(ctx, a.BD, usuarioID, f.CarpetaID, n, id) {
		return errors.New("ya hay un fichero con ese nombre en esta carpeta")
	}
	_, err = a.BD.ExecContext(ctx,
		`UPDATE archivos SET nombre = ?, actualizado = ? WHERE id = ? AND usuario_id = ?`,
		n, ahora(), id, usuarioID)
	return err
}

// Mover cambia un fichero a otra carpeta del usuario (0 = raíz).
func (a Almacen) Mover(ctx context.Context, usuarioID, id, destino int64) error {
	f, err := a.Obtener(ctx, id, usuarioID)
	if err != nil {
		return err
	}
	if f == nil {
		return errors.New("ese fichero no existe o no es tuyo")
	}
	if destino != 0 {
		var n int
		if err := a.BD.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM carpetas WHERE id = ? AND usuario_id = ? AND borrado = 0`,
			destino, usuarioID).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return errors.New("la carpeta de destino no existe o no es tuya")
		}
	}
	nombre := a.nombreLibre(ctx, usuarioID, destino, f.Nombre)
	_, err = a.BD.ExecContext(ctx,
		`UPDATE archivos SET carpeta_id = ?, nombre = ?, actualizado = ? WHERE id = ? AND usuario_id = ?`,
		carpetaNull(destino), nombre, ahora(), id, usuarioID)
	return err
}

// Borrar manda un fichero a la papelera.
func (a Almacen) Borrar(ctx context.Context, usuarioID, id int64) error {
	res, err := a.BD.ExecContext(ctx,
		`UPDATE archivos SET borrado = 1, borrado_en = ?, actualizado = ? WHERE id = ? AND usuario_id = ? AND borrado = 0`,
		ahora(), ahora(), id, usuarioID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errors.New("ese fichero no existe o no es tuyo")
	}
	return nil
}

// Restaurar saca un fichero de la papelera. Si su carpeta ya no existe (o está en la papelera),
// lo devuelve a la raíz. Si el nombre choca, le añade un sufijo.
func (a Almacen) Restaurar(ctx context.Context, usuarioID, id int64) error {
	f, err := a.ObtenerEnPapelera(ctx, id, usuarioID)
	if err != nil {
		return err
	}
	if f == nil {
		return errors.New("ese fichero no está en la papelera")
	}
	destino := f.CarpetaID
	if destino != 0 && !carpetaActiva(ctx, a.BD, usuarioID, destino) {
		destino = 0
	}
	nombre := a.nombreLibre(ctx, usuarioID, destino, f.Nombre)
	_, err = a.BD.ExecContext(ctx,
		`UPDATE archivos SET borrado = 0, borrado_en = '', carpeta_id = ?, nombre = ?, actualizado = ?
		  WHERE id = ? AND usuario_id = ?`,
		carpetaNull(destino), nombre, ahora(), id, usuarioID)
	return err
}

// Purgar borra un fichero DEFINITIVAMENTE (de la papelera) y, si no queda ninguna otra fila del
// usuario apuntando al mismo blob, borra también el blob del disco.
func (a Almacen) Purgar(ctx context.Context, usuarioID, id int64) error {
	f, err := a.ObtenerEnPapelera(ctx, id, usuarioID)
	if err != nil {
		return err
	}
	if f == nil {
		return errors.New("ese fichero no está en la papelera")
	}
	// Reunir los blobs de sus versiones ANTES de borrar (la cascada quitará las filas de versiones).
	versionesBlobs := a.blobsDeVersiones(ctx, id)
	if _, err := a.BD.ExecContext(ctx, `DELETE FROM archivos WHERE id = ? AND usuario_id = ?`, id, usuarioID); err != nil {
		return err
	}
	a.quizaBorrarBlob(ctx, usuarioID, f.Hash, f.Ruta)
	for _, b := range versionesBlobs {
		a.quizaBorrarBlob(ctx, usuarioID, b.hash, b.ruta)
	}
	return nil
}

// quizaBorrarBlob borra el blob del disco solo si ya no lo referencia ninguna fila del usuario,
// ni como fichero vivo ni como versión guardada.
func (a Almacen) quizaBorrarBlob(ctx context.Context, usuarioID int64, hash, ruta string) {
	if ruta == "" {
		return
	}
	var n int
	_ = a.BD.QueryRowContext(ctx,
		`SELECT (SELECT COUNT(*) FROM archivos          WHERE usuario_id = ? AND hash = ?) +
		        (SELECT COUNT(*) FROM versiones_archivo WHERE usuario_id = ? AND hash = ?)`,
		usuarioID, hash, usuarioID, hash).Scan(&n)
	if n == 0 {
		_ = os.Remove(ruta)
	}
}

// --- Uso de espacio --------------------------------------------------------------------------

// UsoBytes devuelve cuánto ocupan en disco los archivos del usuario: la suma de los blobs
// DISTINTOS (un mismo contenido referenciado por varias filas ocupa una sola vez).
func UsoBytes(ctx context.Context, bd *sql.DB, usuarioID int64) (int64, error) {
	var b int64
	// Cuenta los blobs DISTINTOS de los ficheros Y de sus versiones guardadas (histórico): cada
	// contenido distinto ocupa una sola vez, esté vivo o en una versión anterior.
	err := bd.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(tamano),0) FROM (
		    SELECT hash, tamano FROM archivos          WHERE usuario_id = ?
		    UNION
		    SELECT hash, tamano FROM versiones_archivo WHERE usuario_id = ?
		 )`, usuarioID, usuarioID).Scan(&b)
	return b, err
}

// --- Ayudantes internos ----------------------------------------------------------------------

func carpetaNull(id int64) any {
	if id == 0 {
		return nil
	}
	return id
}

func ahora() string { return time.Now().UTC().Format(time.RFC3339) }

func existeNombreArchivo(ctx context.Context, bd *sql.DB, usuarioID, carpetaID int64, nombre string, exceptoID int64) bool {
	var c int
	_ = bd.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM archivos
		  WHERE usuario_id = ? AND IFNULL(carpeta_id,0) = ? AND nombre = ? AND borrado = 0 AND id <> ?`,
		usuarioID, carpetaID, nombre, exceptoID).Scan(&c)
	return c > 0
}

func carpetaActiva(ctx context.Context, bd *sql.DB, usuarioID, id int64) bool {
	var n int
	_ = bd.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM carpetas WHERE id = ? AND usuario_id = ? AND borrado = 0`, id, usuarioID).Scan(&n)
	return n > 0
}

func hashFichero(ruta string) (string, int64, error) {
	f, err := os.Open(ruta)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// copiarFichero copia origen→destino de forma atómica (.parcial y rename). NUNCA mueve ni borra
// el origen (el que sube borra su propio temporal después).
func copiarFichero(origen, destino string) error {
	ent, err := os.Open(origen)
	if err != nil {
		return err
	}
	defer ent.Close()
	tmp := destino + ".parcial"
	sal, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o640)
	if err != nil {
		return err
	}
	if _, err := io.Copy(sal, ent); err != nil {
		sal.Close()
		os.Remove(tmp)
		return err
	}
	if err := sal.Sync(); err != nil {
		sal.Close()
		os.Remove(tmp)
		return err
	}
	sal.Close()
	if err := os.Rename(tmp, destino); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

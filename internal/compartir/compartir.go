// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Paquete compartir: el MOTOR GENÉRICO de compartir de Hispa Nube (fase 3).
//
// Comparte un RECURSO de dos maneras:
//
//  1. ENLACE PÚBLICO (gente SIN cuenta): token aleatorio de 160 bits en la URL, con contraseña
//     y caducidad OPCIONALES y permiso 'ver' o 'descargar'. Revocable al instante. Lo que se
//     sirve por un enlace público va SIEMPRE sin EXIF/GPS (lo limpia el servidor al servir) y
//     nadie sin cuenta sube nada ni gasta disco del dueño.
//
//  2. COMPARTICIÓN con gente REGISTRADA: a un USUARIO o a un GRUPO, con permiso 'ver' o 'editar'.
//     El que la recibe la ve en «Compartido conmigo». El aislamiento se respeta: cada permiso se
//     comprueba en el servidor en CADA acción.
//
// El «recurso» es (tipo_recurso, recurso_id). tipo_recurso es 'album', 'foto', 'carpeta' o
// 'fichero'. Las mismas tablas (enlaces_publicos, comparticiones) sirven para los cuatro: el
// diseño de la fase 3 ya se pensó genérico y la fase 4 solo añade dos tipos más, sin tocarlas.
package compartir

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"hispanube/internal/usuarios"
)

// Tipos de recurso (genérico). La fase 4 añade 'carpeta' y 'fichero'.
const (
	RecursoAlbum   = "album"
	RecursoFoto    = "foto"
	RecursoCarpeta = "carpeta"
	RecursoFichero = "fichero"
)

// Permisos.
const (
	PermisoVer       = "ver"       // enlaces y comparticiones
	PermisoDescargar = "descargar" // solo enlaces públicos
	PermisoEditar    = "editar"    // solo comparticiones (añadir/quitar fotos del álbum)
)

// Tipos de destino de una compartición.
const (
	DestinoUsuario = "usuario"
	DestinoGrupo   = "grupo"
)

// ClaveMinima es la longitud mínima de la contraseña de un enlace público (N-16). Antes eran 4
// caracteres, muy pocos; un enlace público lo puede probar cualquiera de internet.
const ClaveMinima = 6

// itoaCompartir convierte un entero pequeño a texto (sin tirar de fmt en el camino caliente).
func itoaCompartir(n int) string {
	return fmt.Sprintf("%d", n)
}

// =============================================================================================
// ENLACES PÚBLICOS
// =============================================================================================

// EnlacePublico es un enlace tal como lo necesita la interfaz (el token va incluido para que el
// dueño pueda copiar la URL; el hash de la contraseña NO sale de aquí).
type EnlacePublico struct {
	ID          int64
	UsuarioID   int64
	TipoRecurso string
	RecursoID   int64
	Token       string
	TieneClave  bool
	Permiso     string
	Caduca      time.Time // cero = sin caducidad
	Titulo      string
	Creado      time.Time
	Visto       time.Time
	// Interno (no se muestra): hash de la contraseña y verificador de la cookie.
	claveHash string
	secreto   string
}

// Caducado indica si el enlace ya pasó su fecha de caducidad.
func (e *EnlacePublico) Caducado() bool {
	return !e.Caduca.IsZero() && time.Now().After(e.Caduca)
}

// PuedeDescargar dice si el enlace permite bajar el original (no solo mirar).
func (e *EnlacePublico) PuedeDescargar() bool { return e.Permiso == PermisoDescargar }

func token160() (string, error) {
	b := make([]byte, 20) // 160 bits
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// CrearEnlace crea un enlace público para un recurso del usuario. Comprueba que el recurso es
// suyo (no se puede compartir lo de otro). clave y caduca son opcionales (clave "" = sin
// contraseña; caduca cero = sin caducidad). Devuelve el token (la URL para compartir).
func CrearEnlace(ctx context.Context, bd *sql.DB, usuarioID int64, tipoRecurso string, recursoID int64,
	clave, permiso string, caduca time.Time) (string, int64, error) {

	if permiso != PermisoVer && permiso != PermisoDescargar {
		permiso = PermisoVer
	}
	titulo, err := tituloRecursoPropio(ctx, bd, usuarioID, tipoRecurso, recursoID)
	if err != nil {
		return "", 0, err
	}

	claveHash := ""
	if clave = strings.TrimSpace(clave); clave != "" {
		if len([]rune(clave)) < ClaveMinima {
			return "", 0, errors.New("la contraseña del enlace es demasiado corta (mínimo " + itoaCompartir(ClaveMinima) + ")")
		}
		h, err := usuarios.HashContrasena(clave)
		if err != nil {
			return "", 0, err
		}
		claveHash = h
	}
	tok, err := token160()
	if err != nil {
		return "", 0, err
	}
	secreto, err := token160()
	if err != nil {
		return "", 0, err
	}
	caducaStr := ""
	if !caduca.IsZero() {
		caducaStr = caduca.UTC().Format(time.RFC3339)
	}
	res, err := bd.ExecContext(ctx,
		`INSERT INTO enlaces_publicos (usuario_id, tipo_recurso, recurso_id, token, clave_hash,
		        clave_secreto, permiso, caduca, titulo)
		 VALUES (?,?,?,?,?,?,?,?,?)`,
		usuarioID, tipoRecurso, recursoID, tok, claveHash, secreto, permiso, caducaStr, titulo)
	if err != nil {
		return "", 0, fmt.Errorf("guardar enlace: %w", err)
	}
	id, _ := res.LastInsertId()
	return tok, id, nil
}

// PorToken resuelve un token a su enlace si está ACTIVO (existe, no revocado y no caducado).
// Devuelve (nil, nil) si no vale (el que llama responde un 404 uniforme, sin pistas).
func PorToken(ctx context.Context, bd *sql.DB, token string) (*EnlacePublico, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, nil
	}
	e, err := escanearEnlace(bd.QueryRowContext(ctx,
		`SELECT id, usuario_id, tipo_recurso, recurso_id, token, clave_hash, clave_secreto,
		        permiso, caduca, titulo, creado, visto
		   FROM enlaces_publicos WHERE token = ? AND revocado = 0`, token))
	if err != nil || e == nil {
		return nil, err
	}
	if e.Caducado() {
		return nil, nil
	}
	return e, nil
}

// ComprobarClave verifica la contraseña de un enlace (tiempo constante). Si el enlace no tiene
// contraseña, devuelve true.
func ComprobarClave(e *EnlacePublico, clave string) bool {
	if e.claveHash == "" {
		return true
	}
	ok, _ := usuarios.VerificarContrasena(e.claveHash, clave)
	return ok
}

// SecretoCookie devuelve el verificador que se guarda en la cookie del visitante tras acertar la
// contraseña (así no se le vuelve a pedir en cada foto). No es la contraseña ni su hash.
func SecretoCookie(e *EnlacePublico) string { return e.secreto }

// MarcarVisto anota (best-effort) la última vez que se abrió un enlace.
func MarcarVisto(ctx context.Context, bd *sql.DB, id int64) {
	_, _ = bd.ExecContext(ctx, `UPDATE enlaces_publicos SET visto = ? WHERE id = ?`,
		time.Now().UTC().Format(time.RFC3339), id)
}

// EnlaceVista es un enlace con datos para listarlo (dueño incluido, para el panel de admin).
type EnlaceVista struct {
	EnlacePublico
	UsuarioNombre string // dueño (nombre de acceso), para el admin
}

// ListarEnlacesDe devuelve los enlaces de un usuario (los más nuevos primero).
func ListarEnlacesDe(ctx context.Context, bd *sql.DB, usuarioID int64) ([]EnlaceVista, error) {
	return listarEnlaces(ctx, bd,
		`WHERE e.usuario_id = ?`, usuarioID)
}

// ListarTodosEnlaces devuelve TODOS los enlaces (solo para el administrador).
func ListarTodosEnlaces(ctx context.Context, bd *sql.DB) ([]EnlaceVista, error) {
	return listarEnlaces(ctx, bd, ``)
}

func listarEnlaces(ctx context.Context, bd *sql.DB, filtro string, args ...any) ([]EnlaceVista, error) {
	consulta := `SELECT e.id, e.usuario_id, e.tipo_recurso, e.recurso_id, e.token, e.clave_hash,
	                    e.clave_secreto, e.permiso, e.caduca, e.titulo, e.creado, e.visto,
	                    COALESCE(u.usuario,'')
	               FROM enlaces_publicos e LEFT JOIN usuarios u ON u.id = e.usuario_id `
	consulta += filtro + ` ORDER BY e.id DESC`
	filas, err := bd.QueryContext(ctx, consulta, args...)
	if err != nil {
		return nil, err
	}
	defer filas.Close()
	var out []EnlaceVista
	for filas.Next() {
		var v EnlaceVista
		var caduca, creado, visto string
		var claveHash string
		if err := filas.Scan(&v.ID, &v.UsuarioID, &v.TipoRecurso, &v.RecursoID, &v.Token, &claveHash,
			&v.secreto, &v.Permiso, &caduca, &v.Titulo, &creado, &visto, &v.UsuarioNombre); err != nil {
			return nil, err
		}
		v.TieneClave = claveHash != ""
		v.claveHash = claveHash
		v.Caduca, _ = time.Parse(time.RFC3339, caduca)
		v.Creado, _ = time.Parse(time.RFC3339, creado)
		v.Visto, _ = time.Parse(time.RFC3339, visto)
		out = append(out, v)
	}
	return out, filas.Err()
}

// RevocarEnlace revoca un enlace. Si usuarioID > 0, solo lo revoca si es de ese usuario (un
// usuario no puede tocar enlaces de otro: devuelve error). Si usuarioID == 0, revoca sin filtrar
// (uso exclusivo del administrador).
func RevocarEnlace(ctx context.Context, bd *sql.DB, id, usuarioID int64) error {
	var res sql.Result
	var err error
	if usuarioID > 0 {
		res, err = bd.ExecContext(ctx,
			`UPDATE enlaces_publicos SET revocado = 1 WHERE id = ? AND usuario_id = ?`, id, usuarioID)
	} else {
		res, err = bd.ExecContext(ctx, `UPDATE enlaces_publicos SET revocado = 1 WHERE id = ?`, id)
	}
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errors.New("ese enlace no existe o no es tuyo")
	}
	return nil
}

func escanearEnlace(fila *sql.Row) (*EnlacePublico, error) {
	var e EnlacePublico
	var caduca, creado, visto string
	err := fila.Scan(&e.ID, &e.UsuarioID, &e.TipoRecurso, &e.RecursoID, &e.Token, &e.claveHash,
		&e.secreto, &e.Permiso, &caduca, &e.Titulo, &creado, &visto)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	e.TieneClave = e.claveHash != ""
	e.Caduca, _ = time.Parse(time.RFC3339, caduca)
	e.Creado, _ = time.Parse(time.RFC3339, creado)
	e.Visto, _ = time.Parse(time.RFC3339, visto)
	return &e, nil
}

// =============================================================================================
// COMPARTICIONES con usuarios y grupos registrados
// =============================================================================================

// ComparticionVista es una compartición con nombres legibles (recurso y destino) para listarla.
type ComparticionVista struct {
	ID            int64
	PropietarioID int64
	Propietario   string
	TipoRecurso   string
	RecursoID     int64
	Titulo        string // nombre del recurso (p. ej. del álbum o de la carpeta)
	DestinoTipo   string
	DestinoID     int64
	Destino       string // nombre del usuario o del grupo
	Permiso       string
	Creado        time.Time
}

// Compartir comparte un recurso del propietario con un usuario o un grupo. Comprueba que el
// recurso es del propietario y que el destino existe. Es idempotente en el destino: si ya estaba
// compartido, actualiza el permiso.
func Compartir(ctx context.Context, bd *sql.DB, propietarioID int64, tipoRecurso string, recursoID int64,
	destinoTipo string, destinoID int64, permiso string) error {

	if permiso != PermisoVer && permiso != PermisoEditar {
		permiso = PermisoVer
	}
	if destinoTipo != DestinoUsuario && destinoTipo != DestinoGrupo {
		return errors.New("destino no válido")
	}
	if _, err := tituloRecursoPropio(ctx, bd, propietarioID, tipoRecurso, recursoID); err != nil {
		return err
	}
	// Comprobar que el destino existe (y, si es un usuario, que no es el propio dueño).
	if destinoTipo == DestinoUsuario {
		if destinoID == propietarioID {
			return errors.New("ese recurso ya es tuyo")
		}
		u, err := usuarios.ObtenerPorID(ctx, bd, destinoID)
		if err != nil {
			return err
		}
		if u == nil {
			return errors.New("esa persona no existe")
		}
	} else {
		var n int
		if err := bd.QueryRowContext(ctx, `SELECT COUNT(*) FROM grupos WHERE id = ?`, destinoID).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return errors.New("ese grupo no existe")
		}
	}
	_, err := bd.ExecContext(ctx, `
		INSERT INTO comparticiones (propietario_id, tipo_recurso, recurso_id, destino_tipo, destino_id, permiso)
		VALUES (?,?,?,?,?,?)
		ON CONFLICT(tipo_recurso, recurso_id, destino_tipo, destino_id)
		DO UPDATE SET permiso = excluded.permiso`,
		propietarioID, tipoRecurso, recursoID, destinoTipo, destinoID, permiso)
	return err
}

// ListarCompartidoPor devuelve las comparticiones que ha hecho un usuario (lo que él comparte).
func ListarCompartidoPor(ctx context.Context, bd *sql.DB, propietarioID int64) ([]ComparticionVista, error) {
	return listarComparticiones(ctx, bd, `WHERE c.propietario_id = ?`, propietarioID)
}

// ListarTodasComparticiones devuelve TODAS (solo para el administrador).
func ListarTodasComparticiones(ctx context.Context, bd *sql.DB) ([]ComparticionVista, error) {
	return listarComparticiones(ctx, bd, ``)
}

func listarComparticiones(ctx context.Context, bd *sql.DB, filtro string, args ...any) ([]ComparticionVista, error) {
	consulta := `
		SELECT c.id, c.propietario_id, COALESCE(p.usuario,''), c.tipo_recurso, c.recurso_id,
		       c.destino_tipo, c.destino_id, c.permiso, c.creado,
		       COALESCE(a.nombre, '')  AS titulo_album,
		       COALESCE(ca.nombre, '') AS titulo_carpeta,
		       COALESCE(fi.nombre, '') AS titulo_fichero,
		       COALESCE(du.usuario, '') AS destino_usuario,
		       COALESCE(dg.nombre, '')  AS destino_grupo
		  FROM comparticiones c
		  LEFT JOIN usuarios p  ON p.id = c.propietario_id
		  LEFT JOIN albumes  a  ON c.tipo_recurso = 'album'   AND a.id  = c.recurso_id
		  LEFT JOIN carpetas ca ON c.tipo_recurso = 'carpeta' AND ca.id = c.recurso_id
		  LEFT JOIN archivos fi ON c.tipo_recurso = 'fichero' AND fi.id = c.recurso_id
		  LEFT JOIN usuarios du ON c.destino_tipo = 'usuario' AND du.id = c.destino_id
		  LEFT JOIN grupos   dg ON c.destino_tipo = 'grupo'   AND dg.id = c.destino_id ` +
		filtro + ` ORDER BY c.id DESC`
	filas, err := bd.QueryContext(ctx, consulta, args...)
	if err != nil {
		return nil, err
	}
	defer filas.Close()
	var out []ComparticionVista
	for filas.Next() {
		var v ComparticionVista
		var creado, tituloAlbum, tituloCarpeta, tituloFichero, destUsuario, destGrupo string
		if err := filas.Scan(&v.ID, &v.PropietarioID, &v.Propietario, &v.TipoRecurso, &v.RecursoID,
			&v.DestinoTipo, &v.DestinoID, &v.Permiso, &creado, &tituloAlbum, &tituloCarpeta,
			&tituloFichero, &destUsuario, &destGrupo); err != nil {
			return nil, err
		}
		v.Creado, _ = time.Parse(time.RFC3339, creado)
		switch v.TipoRecurso {
		case RecursoAlbum:
			v.Titulo = tituloAlbum
		case RecursoCarpeta:
			v.Titulo = tituloCarpeta
		case RecursoFichero:
			v.Titulo = tituloFichero
		default:
			v.Titulo = "Foto"
		}
		if v.DestinoTipo == DestinoUsuario {
			v.Destino = destUsuario
		} else {
			v.Destino = destGrupo
		}
		out = append(out, v)
	}
	return out, filas.Err()
}

// RevocarComparticion elimina una compartición. Si propietarioID > 0, solo si es suya (si no,
// error 403 en el handler). propietarioID == 0 = administrador (sin filtro).
func RevocarComparticion(ctx context.Context, bd *sql.DB, id, propietarioID int64) error {
	var res sql.Result
	var err error
	if propietarioID > 0 {
		res, err = bd.ExecContext(ctx,
			`DELETE FROM comparticiones WHERE id = ? AND propietario_id = ?`, id, propietarioID)
	} else {
		res, err = bd.ExecContext(ctx, `DELETE FROM comparticiones WHERE id = ?`, id)
	}
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errors.New("esa compartición no existe o no es tuya")
	}
	return nil
}

// =============================================================================================
// «COMPARTIDO CONMIGO» y resolución de permisos (ÁLBUMES Y FOTOS)
// =============================================================================================

// AlbumCompartido es un álbum que alguien ha compartido conmigo (directo o por un grupo).
type AlbumCompartido struct {
	AlbumID   int64
	Nombre    string
	Dueno     string // nombre de acceso del dueño
	Permiso   string // 'ver' | 'editar'
	NumFotos  int
	PortadaID int64
}

// AlbumesCompartidosConmigo devuelve los álbumes compartidos con el usuario (por nombre o por
// pertenecer a un grupo). Si un álbum llega por varias vías, se queda el permiso más alto.
func AlbumesCompartidosConmigo(ctx context.Context, bd *sql.DB, usuarioID int64) ([]AlbumCompartido, error) {
	filas, err := bd.QueryContext(ctx, `
		SELECT a.id, a.nombre, COALESCE(du.usuario,''),
		       MAX(CASE WHEN c.permiso = 'editar' THEN 2 ELSE 1 END) AS permiso_max,
		       (SELECT COUNT(*) FROM album_fotos af JOIN fotos f ON f.id = af.foto_id
		          WHERE af.album_id = a.id AND f.borrado = 0) AS num,
		       COALESCE((SELECT af.foto_id FROM album_fotos af JOIN fotos f ON f.id = af.foto_id
		                  WHERE af.album_id = a.id AND f.borrado = 0 ORDER BY f.tomada DESC, f.id DESC LIMIT 1), 0)
		  FROM comparticiones c
		  JOIN albumes a   ON c.tipo_recurso = 'album' AND a.id = c.recurso_id
		  LEFT JOIN usuarios du ON du.id = a.usuario_id
		 WHERE ( (c.destino_tipo = 'usuario' AND c.destino_id = ?)
		      OR (c.destino_tipo = 'grupo'   AND c.destino_id IN
		            (SELECT grupo_id FROM grupo_usuarios WHERE usuario_id = ?)) )
		 GROUP BY a.id, a.nombre, du.usuario
		 ORDER BY a.nombre COLLATE NOCASE`, usuarioID, usuarioID)
	if err != nil {
		return nil, err
	}
	defer filas.Close()
	var out []AlbumCompartido
	for filas.Next() {
		var a AlbumCompartido
		var permiso int
		if err := filas.Scan(&a.AlbumID, &a.Nombre, &a.Dueno, &permiso, &a.NumFotos, &a.PortadaID); err != nil {
			return nil, err
		}
		if permiso >= 2 {
			a.Permiso = PermisoEditar
		} else {
			a.Permiso = PermisoVer
		}
		out = append(out, a)
	}
	return out, filas.Err()
}

// PermisoSobreAlbum resuelve qué puede hacer un usuario con un álbum:
//   - es el dueño        → (true,  "editar", true)
//   - compartido 'editar'→ (false, "editar", true)
//   - compartido 'ver'   → (false, "ver",    true)
//   - nada               → (false, "",       false)
func PermisoSobreAlbum(ctx context.Context, bd *sql.DB, usuarioID, albumID int64) (dueno bool, permiso string, ok bool) {
	var propietario int64
	err := bd.QueryRowContext(ctx, `SELECT usuario_id FROM albumes WHERE id = ?`, albumID).Scan(&propietario)
	if err != nil {
		return false, "", false
	}
	if propietario == usuarioID {
		return true, PermisoEditar, true
	}
	var permisoMax int
	err = bd.QueryRowContext(ctx, `
		SELECT COALESCE(MAX(CASE WHEN permiso = 'editar' THEN 2 ELSE 1 END), 0)
		  FROM comparticiones
		 WHERE tipo_recurso = 'album' AND recurso_id = ?
		   AND ( (destino_tipo = 'usuario' AND destino_id = ?)
		      OR (destino_tipo = 'grupo'   AND destino_id IN
		            (SELECT grupo_id FROM grupo_usuarios WHERE usuario_id = ?)) )`,
		albumID, usuarioID, usuarioID).Scan(&permisoMax)
	if err != nil || permisoMax == 0 {
		return false, "", false
	}
	if permisoMax >= 2 {
		return false, PermisoEditar, true
	}
	return false, PermisoVer, true
}

// PuedeVerFotoCompartida dice si un usuario puede ver una foto por alguna compartición: porque
// está en un álbum compartido con él, o porque la foto en sí se le ha compartido. (No cuenta ser
// el dueño: para lo propio está el acceso normal.)
func PuedeVerFotoCompartida(ctx context.Context, bd *sql.DB, usuarioID, fotoID int64) bool {
	// Una foto en la papelera no se ve por compartición (ni aunque siga en un álbum compartido).
	var borrada int
	if err := bd.QueryRowContext(ctx, `SELECT borrado FROM fotos WHERE id = ?`, fotoID).Scan(&borrada); err != nil || borrada != 0 {
		return false
	}
	// ¿La foto está en algún álbum compartido conmigo?
	var n int
	_ = bd.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM album_fotos af
		  JOIN comparticiones c ON c.tipo_recurso = 'album' AND c.recurso_id = af.album_id
		 WHERE af.foto_id = ?
		   AND ( (c.destino_tipo = 'usuario' AND c.destino_id = ?)
		      OR (c.destino_tipo = 'grupo'   AND c.destino_id IN
		            (SELECT grupo_id FROM grupo_usuarios WHERE usuario_id = ?)) )`,
		fotoID, usuarioID, usuarioID).Scan(&n)
	if n > 0 {
		return true
	}
	// ¿La foto en sí está compartida conmigo?
	_ = bd.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM comparticiones
		 WHERE tipo_recurso = 'foto' AND recurso_id = ?
		   AND ( (destino_tipo = 'usuario' AND destino_id = ?)
		      OR (destino_tipo = 'grupo'   AND destino_id IN
		            (SELECT grupo_id FROM grupo_usuarios WHERE usuario_id = ?)) )`,
		fotoID, usuarioID, usuarioID).Scan(&n)
	return n > 0
}

// FotoEnAlbum es cada foto de un álbum compartido o público (datos mínimos para pintarlo).
type FotoEnAlbum struct {
	ID         int64  `json:"id"`
	Tipo       string `json:"tipo"`
	MiniEstado string `json:"mini"`
	DuracionS  int    `json:"duracion"`
}

// FotosDeAlbum devuelve las fotos de un álbum SIN filtrar por dueño (un álbum compartido con
// permiso 'editar' puede contener fotos de varias personas). El permiso de ver el álbum se
// comprueba ANTES de llamar aquí.
func FotosDeAlbum(ctx context.Context, bd *sql.DB, albumID int64) ([]FotoEnAlbum, error) {
	filas, err := bd.QueryContext(ctx, `
		SELECT f.id, f.tipo, f.mini_estado, f.duracion_s
		  FROM album_fotos af JOIN fotos f ON f.id = af.foto_id
		 WHERE af.album_id = ? AND f.borrado = 0
		 ORDER BY f.tomada DESC, f.id DESC`, albumID)
	if err != nil {
		return nil, err
	}
	defer filas.Close()
	var out []FotoEnAlbum
	for filas.Next() {
		var f FotoEnAlbum
		if err := filas.Scan(&f.ID, &f.Tipo, &f.MiniEstado, &f.DuracionS); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, filas.Err()
}

// FotoEnAlbumPublico dice si una foto pertenece a un álbum concreto (para los enlaces públicos de
// álbum: que solo se pueda ver/bajar lo que está en ESE álbum, nada más del dueño).
func FotoEnAlbumPublico(ctx context.Context, bd *sql.DB, albumID, fotoID int64) bool {
	var n int
	_ = bd.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM album_fotos WHERE album_id = ? AND foto_id = ?`, albumID, fotoID).Scan(&n)
	return n > 0
}

// =============================================================================================
// LIMPIEZA al borrar cuentas, grupos o recursos
// =============================================================================================

// LimpiarDestinoUsuario borra las comparticiones dirigidas a un usuario (al eliminar su cuenta).
func LimpiarDestinoUsuario(ctx context.Context, bd *sql.DB, usuarioID int64) {
	_, _ = bd.ExecContext(ctx,
		`DELETE FROM comparticiones WHERE destino_tipo = 'usuario' AND destino_id = ?`, usuarioID)
}

// LimpiarDestinoGrupo borra las comparticiones dirigidas a un grupo (al borrarlo).
func LimpiarDestinoGrupo(ctx context.Context, bd *sql.DB, grupoID int64) {
	_, _ = bd.ExecContext(ctx,
		`DELETE FROM comparticiones WHERE destino_tipo = 'grupo' AND destino_id = ?`, grupoID)
}

// LimpiarRecurso borra los enlaces y comparticiones de un recurso (al borrarlo, p. ej. un álbum).
func LimpiarRecurso(ctx context.Context, bd *sql.DB, tipoRecurso string, recursoID int64) {
	_, _ = bd.ExecContext(ctx,
		`UPDATE enlaces_publicos SET revocado = 1 WHERE tipo_recurso = ? AND recurso_id = ?`,
		tipoRecurso, recursoID)
	_, _ = bd.ExecContext(ctx,
		`DELETE FROM comparticiones WHERE tipo_recurso = ? AND recurso_id = ?`, tipoRecurso, recursoID)
}

// =============================================================================================
// Ayudantes
// =============================================================================================

// tituloRecursoPropio comprueba que el recurso es del usuario y devuelve su nombre visible.
// Error si no existe o no es suyo (no se comparte lo de otro).
func tituloRecursoPropio(ctx context.Context, bd *sql.DB, usuarioID int64, tipoRecurso string, recursoID int64) (string, error) {
	switch tipoRecurso {
	case RecursoAlbum:
		var nombre string
		err := bd.QueryRowContext(ctx,
			`SELECT nombre FROM albumes WHERE id = ? AND usuario_id = ?`, recursoID, usuarioID).Scan(&nombre)
		if errors.Is(err, sql.ErrNoRows) {
			return "", errors.New("ese álbum no existe o no es tuyo")
		}
		if err != nil {
			return "", err
		}
		return nombre, nil
	case RecursoFoto:
		var nombre string
		err := bd.QueryRowContext(ctx,
			`SELECT nombre_original FROM fotos WHERE id = ? AND usuario_id = ?`, recursoID, usuarioID).Scan(&nombre)
		if errors.Is(err, sql.ErrNoRows) {
			return "", errors.New("esa foto no existe o no es tuya")
		}
		if err != nil {
			return "", err
		}
		if strings.TrimSpace(nombre) == "" {
			nombre = "Foto"
		}
		return nombre, nil
	case RecursoCarpeta:
		var nombre string
		err := bd.QueryRowContext(ctx,
			`SELECT nombre FROM carpetas WHERE id = ? AND usuario_id = ? AND borrado = 0`, recursoID, usuarioID).Scan(&nombre)
		if errors.Is(err, sql.ErrNoRows) {
			return "", errors.New("esa carpeta no existe o no es tuya")
		}
		if err != nil {
			return "", err
		}
		return nombre, nil
	case RecursoFichero:
		var nombre string
		err := bd.QueryRowContext(ctx,
			`SELECT nombre FROM archivos WHERE id = ? AND usuario_id = ? AND borrado = 0`, recursoID, usuarioID).Scan(&nombre)
		if errors.Is(err, sql.ErrNoRows) {
			return "", errors.New("ese fichero no existe o no es tuyo")
		}
		if err != nil {
			return "", err
		}
		if strings.TrimSpace(nombre) == "" {
			nombre = "Documento"
		}
		return nombre, nil
	}
	return "", errors.New("tipo de recurso no admitido")
}

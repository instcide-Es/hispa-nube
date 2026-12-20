// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Paquete fotos: ingesta de medios (hash + dedupe + guardado del original en disco) y las
// consultas de la línea de tiempo. El original se guarda TAL CUAL; nunca se recodifica.
package fotos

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

	"hispanube/internal/medios"
)

// Foto es una fila de la tabla fotos (lo que necesita la interfaz).
type Foto struct {
	ID             int64
	UsuarioID      int64
	Hash           string
	NombreOriginal string
	Ruta           string
	Tipo           string
	Mime           string
	Tamano         int64
	Ancho          int
	Alto           int
	Orientacion    int
	Tomada         time.Time
	TomadaOrigen   string
	DuracionS      int
	MiniEstado     string
	Borrado        bool
	Favorito       bool
}

// Resultado de ingerir un medio.
type Resultado struct {
	Estado string // "guardada" | "duplicada"
	ID     int64
	Hash   string
}

// Ingesta agrupa lo que la ingesta necesita del entorno.
type Ingesta struct {
	BD             *sql.DB
	RutaOriginales string
}

// Ingerir añade un medio al archivo del usuario a partir de un fichero temporal ya en disco:
//  1. calcula el sha256,
//  2. si ya existe para ese usuario, no lo duplica,
//  3. lee metadatos (fecha de toma, dimensiones, orientación),
//  4. copia el original a originales/<usuario>/<año>/<mes>/<hash><ext>,
//  5. lo inserta y encola su miniatura.
//
// fechaRespaldo se usa como fecha de toma si el medio no trae fecha en sus metadatos
// (p. ej. la fecha de modificación del fichero en el móvil, o la del fichero al importar).
//
// origen es la procedencia del medio (la carpeta de donde salió en el móvil, o «Importadas» para
// lo importado de Nextcloud, o «Subida web» para lo que se sube a mano por la web). Se normaliza
// aquí a un nombre bonito y estable en español con medios.NormalizarOrigen, de modo que todos los
// caminos de entrada guarden el origen de la misma forma.
func (in Ingesta) Ingerir(ctx context.Context, usuarioID int64, usuarioAcceso, rutaTemporal, nombreOriginal string, fechaRespaldo time.Time, origen string) (Resultado, error) {
	origen = medios.NormalizarOrigen(origen)
	tipo, mime, ok := medios.Reconocer(nombreOriginal)
	if !ok {
		return Resultado{}, fmt.Errorf("tipo de fichero no admitido: %q", nombreOriginal)
	}

	hash, tamano, err := hashFichero(rutaTemporal)
	if err != nil {
		return Resultado{}, err
	}

	// ¿Ya lo tiene este usuario? (dedupe por usuario)
	var existeID int64
	var existeBorrado int
	err = in.BD.QueryRowContext(ctx,
		`SELECT id, borrado FROM fotos WHERE usuario_id = ? AND hash = ?`, usuarioID, hash).Scan(&existeID, &existeBorrado)
	if err == nil {
		// Si estaba en la papelera, volver a subirla la RESTAURA (no queda duplicada ni perdida).
		if existeBorrado != 0 {
			_, _ = in.BD.ExecContext(ctx,
				`UPDATE fotos SET borrado = 0, borrado_en = '' WHERE id = ?`, existeID)
			return Resultado{Estado: "guardada", ID: existeID, Hash: hash}, nil
		}
		return Resultado{Estado: "duplicada", ID: existeID, Hash: hash}, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Resultado{}, fmt.Errorf("comprobar duplicado: %w", err)
	}

	meta := medios.LeerNombrado(ctx, rutaTemporal, tipo, nombreOriginal)
	tomada := meta.Tomada
	tomadaOrigen := meta.TomadaOrigen
	if tomada.IsZero() {
		if fechaRespaldo.IsZero() {
			fechaRespaldo = time.Now()
		}
		// La fecha de respaldo es un instante: se guarda como hora de pared de casa, igual que la
		// EXIF (ver medios.HoraDePared). Antes iba en UTC y salía una o dos horas antes.
		tomada = medios.HoraDePared(fechaRespaldo)
		tomadaOrigen = "archivo"
	}

	// Destino: originales/<usuario>/<AAAA>/<MM>/<hash><ext>
	ext := strings.ToLower(filepath.Ext(nombreOriginal))
	carpeta := filepath.Join(in.RutaOriginales, limpiarSegmento(usuarioAcceso),
		fmt.Sprintf("%04d", tomada.Year()), fmt.Sprintf("%02d", int(tomada.Month())))
	if err := os.MkdirAll(carpeta, 0o750); err != nil {
		return Resultado{}, fmt.Errorf("crear carpeta de originales: %w", err)
	}
	destino := filepath.Join(carpeta, hash+ext)
	// SIEMPRE se COPIA (nunca se mueve el fichero de origen): así la importación no toca jamás
	// los originales de Nextcloud. La subida por web borra su propio temporal después.
	if err := copiarFichero(rutaTemporal, destino); err != nil {
		return Resultado{}, fmt.Errorf("guardar original: %w", err)
	}

	res, err := in.BD.ExecContext(ctx,
		`INSERT INTO fotos (usuario_id, hash, nombre_original, ruta, tipo, mime, tamano,
		                    ancho, alto, orientacion, tomada, tomada_origen, duracion_s, origen, mini_estado)
		 VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?, 'pendiente')`,
		usuarioID, hash, nombreOriginal, destino, tipo, mime, tamano,
		meta.Ancho, meta.Alto, meta.Orientacion,
		tomada.Format(time.RFC3339), tomadaOrigen, meta.DuracionS, origen)
	if err != nil {
		// Carrera con otra subida idéntica: lo tratamos como duplicado.
		if esViolacionUnica(err) {
			return Resultado{Estado: "duplicada", Hash: hash}, nil
		}
		return Resultado{}, fmt.Errorf("insertar foto: %w", err)
	}
	id, _ := res.LastInsertId()

	// Encolar la miniatura.
	if _, err := in.BD.ExecContext(ctx,
		`INSERT OR IGNORE INTO trabajos_miniaturas (foto_id, estado) VALUES (?, 'pendiente')`, id); err != nil {
		return Resultado{}, fmt.Errorf("encolar miniatura: %w", err)
	}

	return Resultado{Estado: "guardada", ID: id, Hash: hash}, nil
}

// --- Consultas de la línea de tiempo ---------------------------------------------------------

// ParaLinea es cada medio tal como lo necesita la línea de tiempo (datos mínimos).
type ParaLinea struct {
	ID         int64     `json:"id"`
	Tipo       string    `json:"tipo"`
	Tomada     time.Time `json:"tomada"`
	Dia        string    `json:"dia"`  // AAAA-MM-DD (para agrupar)
	MiniEstado string    `json:"mini"` // pendiente|hecha|error
	DuracionS  int       `json:"duracion"`
	Origen     string    `json:"origen"` // procedencia (Cámara, WhatsApp, Importadas…)
	Favorita   bool      `json:"favorita"`
}

// Pagina es una página de la línea de tiempo con el cursor para pedir la siguiente.
type Pagina struct {
	Fotos  []ParaLinea `json:"fotos"`
	Cursor string      `json:"cursor"` // vacío = no hay más
	HayMas bool        `json:"hay_mas"`
	// Total es cuántos medios hay en TODA la vista (galería o colección), no solo en esta página.
	// Solo se calcula en la primera página (sin cursor); en las demás va a 0. Sirve para que el
	// visor diga «3 de 280» de verdad y no «3 de 120» (lo cargado hasta el momento).
	Total int `json:"total"`
}

// Linea devuelve una página de la línea de tiempo del usuario (de lo más nuevo a lo más viejo),
// con paginación por cursor (keyset) para ir fluido con miles de fotos.
//
// origen, si no está vacío, filtra la línea a una sola colección por procedencia (p. ej. solo las
// de «WhatsApp»). Así la vista «Por origen» reutiliza exactamente la misma línea de tiempo.
func Linea(ctx context.Context, bd *sql.DB, usuarioID int64, cursor string, limite int, origen string) (Pagina, error) {
	if limite <= 0 || limite > 500 {
		limite = 120
	}
	consulta := `SELECT id, tipo, tomada, mini_estado, duracion_s, origen, favorito
	               FROM fotos WHERE usuario_id = ? AND borrado = 0`
	args := []any{usuarioID}
	if origen != "" {
		consulta += ` AND origen = ?`
		args = append(args, origen)
	}
	total := 0
	cTomada, cID, conCursor := decodificarCursor(cursor)
	if !conCursor {
		// Primera página: de paso, cuántas hay en total en esta vista (mismo filtro).
		cuenta := `SELECT COUNT(*) FROM fotos WHERE usuario_id = ? AND borrado = 0`
		if origen != "" {
			cuenta += ` AND origen = ?`
		}
		if err := bd.QueryRowContext(ctx, cuenta, args...).Scan(&total); err != nil {
			return Pagina{}, err
		}
	}
	if conCursor {
		consulta += ` AND (tomada < ? OR (tomada = ? AND id < ?))`
		args = append(args, cTomada, cTomada, cID)
	}
	consulta += ` ORDER BY tomada DESC, id DESC LIMIT ?`
	args = append(args, limite+1) // uno de más para saber si hay más

	filas, err := bd.QueryContext(ctx, consulta, args...)
	if err != nil {
		return Pagina{}, err
	}
	defer filas.Close()

	p := Pagina{Total: total}
	for filas.Next() {
		var f ParaLinea
		var tomada string
		var favorito int
		if err := filas.Scan(&f.ID, &f.Tipo, &tomada, &f.MiniEstado, &f.DuracionS, &f.Origen, &favorito); err != nil {
			return Pagina{}, err
		}
		f.Favorita = favorito != 0
		if t, err := time.Parse(time.RFC3339, tomada); err == nil {
			f.Tomada = t
			f.Dia = t.Format("2006-01-02")
		}
		p.Fotos = append(p.Fotos, f)
	}
	if err := filas.Err(); err != nil {
		return Pagina{}, err
	}
	if p.Fotos == nil {
		p.Fotos = []ParaLinea{}
	}
	if len(p.Fotos) > limite {
		p.Fotos = p.Fotos[:limite]
		p.HayMas = true
		// El cursor apunta a la última foto DEVUELTA (keyset: tomada + id).
		ult := p.Fotos[len(p.Fotos)-1]
		p.Cursor = codificarCursor(ult.Tomada.Format(time.RFC3339), ult.ID)
	}
	return p, nil
}

// Obtener devuelve una foto SOLO si pertenece al usuario (así cada uno ve únicamente lo suyo).
func Obtener(ctx context.Context, bd *sql.DB, id, usuarioID int64) (*Foto, error) {
	var f Foto
	var tomada string
	var borrado, favorito int
	err := bd.QueryRowContext(ctx,
		`SELECT id, usuario_id, hash, nombre_original, ruta, tipo, mime, tamano,
		        ancho, alto, orientacion, tomada, tomada_origen, duracion_s, mini_estado, borrado, favorito
		   FROM fotos WHERE id = ? AND usuario_id = ?`, id, usuarioID).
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

// Contar devuelve cuántos medios ACTIVOS (no en la papelera) tiene el usuario.
func Contar(ctx context.Context, bd *sql.DB, usuarioID int64) (int, error) {
	var n int
	err := bd.QueryRowContext(ctx, `SELECT COUNT(*) FROM fotos WHERE usuario_id = ? AND borrado = 0`, usuarioID).Scan(&n)
	return n, err
}

// --- Organización por procedencia (colecciones vivas por origen) -----------------------------

// Coleccion es una colección por origen: cuántas fotos tiene y cuál es su portada (la más nueva).
// No es una tabla: se calcula en vivo con un GROUP BY, así se rellena y se actualiza sola según
// entran fotos nuevas, sin nada que mantener a mano.
type Coleccion struct {
	Origen    string `json:"origen"`
	NumFotos  int    `json:"num_fotos"`
	PortadaID int64  `json:"portada_id"`
}

// Origenes devuelve las colecciones por procedencia del usuario, de la que más fotos tiene a la
// que menos. La portada de cada una es su foto más reciente. Es una consulta en vivo: el resultado
// refleja siempre el estado actual de la biblioteca.
func Origenes(ctx context.Context, bd *sql.DB, usuarioID int64) ([]Coleccion, error) {
	filas, err := bd.QueryContext(ctx, `
		SELECT origen,
		       COUNT(*) AS n,
		       (SELECT f2.id FROM fotos f2
		          WHERE f2.usuario_id = f.usuario_id AND f2.origen = f.origen AND f2.borrado = 0
		          ORDER BY f2.tomada DESC, f2.id DESC LIMIT 1) AS portada
		  FROM fotos f
		 WHERE f.usuario_id = ? AND f.borrado = 0
		 GROUP BY f.origen
		 ORDER BY n DESC, f.origen ASC`, usuarioID)
	if err != nil {
		return nil, err
	}
	defer filas.Close()
	var out []Coleccion
	for filas.Next() {
		var c Coleccion
		var portada sql.NullInt64
		if err := filas.Scan(&c.Origen, &c.NumFotos, &portada); err != nil {
			return nil, err
		}
		c.PortadaID = portada.Int64
		if c.Origen == "" {
			c.Origen = "Importadas" // defensa: nunca enseñar una colección sin nombre
		}
		out = append(out, c)
	}
	return out, filas.Err()
}

// IDsActivos devuelve los id de TODOS los medios activos del usuario (opcionalmente de un solo
// origen), de lo más nuevo a lo más viejo. Lo usa «Seleccionar todo» de la web para poder marcar
// una colección entera o toda la galería de una vez, sin tener que ir foto a foto ni esperar a que
// el scroll cargue las miles que haya. Devuelve solo números (ligero), con un tope de seguridad.
func IDsActivos(ctx context.Context, bd *sql.DB, usuarioID int64, origen string, tope int) ([]int64, error) {
	if tope <= 0 || tope > 100000 {
		tope = 100000
	}
	consulta := `SELECT id FROM fotos WHERE usuario_id = ? AND borrado = 0`
	args := []any{usuarioID}
	if origen != "" {
		consulta += ` AND origen = ?`
		args = append(args, origen)
	}
	consulta += ` ORDER BY tomada DESC, id DESC LIMIT ?`
	args = append(args, tope)
	filas, err := bd.QueryContext(ctx, consulta, args...)
	if err != nil {
		return nil, err
	}
	defer filas.Close()
	ids := []int64{}
	for filas.Next() {
		var id int64
		if err := filas.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, filas.Err()
}

// --- Ayudantes internos ----------------------------------------------------------------------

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

// copiarFichero copia origen→destino de forma atómica (escribe un .parcial y lo renombra).
// NUNCA borra ni mueve el origen: es seguro usarlo con los originales de Nextcloud.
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

func limpiarSegmento(s string) string {
	s = strings.TrimSpace(s)
	r := strings.NewReplacer("/", "_", "\\", "_", "..", "_", " ", "_")
	s = r.Replace(s)
	if s == "" {
		s = "usuario"
	}
	return s
}

func esViolacionUnica(err error) bool {
	return err != nil && strings.Contains(strings.ToLower(err.Error()), "unique")
}

func codificarCursor(tomada string, id int64) string {
	return fmt.Sprintf("%s|%d", tomada, id)
}

func decodificarCursor(c string) (string, int64, bool) {
	if c == "" {
		return "", 0, false
	}
	tomada, idStr, ok := strings.Cut(c, "|")
	if !ok {
		return "", 0, false
	}
	var id int64
	if _, err := fmt.Sscanf(idStr, "%d", &id); err != nil {
		return "", 0, false
	}
	return tomada, id, true
}

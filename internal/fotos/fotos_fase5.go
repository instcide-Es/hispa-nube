// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Fase 5a de las fotos: PAPELERA, FAVORITOS, BUSCAR, RECUERDOS y «puede que REPETIDAS» (por huella
// perceptual). Todo acotado al usuario (cada uno ve solo lo suyo; se filtra por usuario_id SIEMPRE).
package fotos

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"hispanube/internal/huella"
)

// UmbralParecidas: cuántos bits de diferencia (distancia de Hamming) admitimos para considerar dos
// fotos «parecidas». Pequeño = solo casi idénticas; 10/64 capta reediciones y reenvíos de WhatsApp
// sin juntar fotos distintas.
const UmbralParecidas = 10

// --- PAPELERA de fotos -----------------------------------------------------------------------

// Borrar manda una foto del usuario a la papelera (no la borra del disco todavía).
func Borrar(ctx context.Context, bd *sql.DB, id, usuarioID int64) error {
	res, err := bd.ExecContext(ctx,
		`UPDATE fotos SET borrado = 1, borrado_en = ? WHERE id = ? AND usuario_id = ? AND borrado = 0`,
		time.Now().UTC().Format(time.RFC3339), id, usuarioID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errors.New("esa foto no existe o no es tuya")
	}
	return nil
}

// BorrarVarios manda a la papelera una LISTA de fotos del usuario en UNA sola operación (para
// borrar en bloque una selección: un día entero, una colección por origen o un rango, sin hacer
// mil peticiones). Es borrado blando (borrado = 1, borrado_en), el mismo de siempre: nada se
// destruye, todo queda recuperable desde la papelera. Devuelve cuántas se enviaron a la papelera.
func BorrarVarios(ctx context.Context, bd *sql.DB, ids []int64, usuarioID int64) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	ahora := time.Now().UTC().Format(time.RFC3339)
	// Todo o nada: la lista entera va en UNA transacción. Si algo falla a medias no queda la
	// selección «medio borrada» (unas fotos en la papelera y otras no).
	tx, err := bd.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback() //nolint:errcheck // tras Commit no hace nada
	var total int64
	// En tandas, por si la selección es enorme (tope de variables de SQLite).
	const tanda = 400
	for inicio := 0; inicio < len(ids); inicio += tanda {
		fin := inicio + tanda
		if fin > len(ids) {
			fin = len(ids)
		}
		trozo := ids[inicio:fin]
		marcas := make([]string, len(trozo))
		args := make([]any, 0, len(trozo)+2)
		args = append(args, ahora)
		for i, id := range trozo {
			marcas[i] = "?"
			args = append(args, id)
		}
		args = append(args, usuarioID)
		consulta := `UPDATE fotos SET borrado = 1, borrado_en = ?
		              WHERE id IN (` + strings.Join(marcas, ",") + `) AND usuario_id = ? AND borrado = 0`
		res, err := tx.ExecContext(ctx, consulta, args...)
		if err != nil {
			return 0, err
		}
		n, _ := res.RowsAffected()
		total += n
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return int(total), nil
}

// RestaurarTodas saca de la papelera TODAS las fotos del usuario de una vez (la pareja del borrado
// en bloque: si se mandan 300 a la papelera por error, se recuperan con un solo botón y no de una
// en una). Devuelve cuántas ha restaurado.
func RestaurarTodas(ctx context.Context, bd *sql.DB, usuarioID int64) (int, error) {
	res, err := bd.ExecContext(ctx,
		`UPDATE fotos SET borrado = 0, borrado_en = '' WHERE usuario_id = ? AND borrado = 1`, usuarioID)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// Restaurar saca una foto de la papelera.
func Restaurar(ctx context.Context, bd *sql.DB, id, usuarioID int64) error {
	res, err := bd.ExecContext(ctx,
		`UPDATE fotos SET borrado = 0, borrado_en = '' WHERE id = ? AND usuario_id = ? AND borrado = 1`,
		id, usuarioID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errors.New("esa foto no está en la papelera")
	}
	return nil
}

// Purgar borra una foto de la papelera DEFINITIVAMENTE: quita la fila (en cascada caen sus enlaces
// y comparticiones por los triggers) y borra el original del disco si ningún otro registro del
// usuario apunta al mismo contenido (hash). Devuelve el hash y la ruta por si hay que limpiar
// miniaturas fuera.
func Purgar(ctx context.Context, bd *sql.DB, id, usuarioID int64) (hash, ruta string, err error) {
	var f Foto
	f0, err := Obtener(ctx, bd, id, usuarioID)
	if err != nil {
		return "", "", err
	}
	if f0 == nil || !f0.Borrado {
		return "", "", errors.New("esa foto no está en la papelera")
	}
	f = *f0
	if _, err := bd.ExecContext(ctx, `DELETE FROM fotos WHERE id = ? AND usuario_id = ?`, id, usuarioID); err != nil {
		return "", "", err
	}
	// ¿Queda alguna otra foto del usuario con el mismo contenido? (no debería, por el UNIQUE, pero
	// comprobamos antes de tocar el disco).
	var n int
	_ = bd.QueryRowContext(ctx, `SELECT COUNT(*) FROM fotos WHERE usuario_id = ? AND hash = ?`, usuarioID, f.Hash).Scan(&n)
	if n == 0 {
		return f.Hash, f.Ruta, nil
	}
	return "", "", nil
}

// FotosEnPapelera devuelve las fotos del usuario que están en la papelera (las más recientes de
// borrar primero), con los días que llevan para avisar de cuándo se irán solas.
type EnPapelera struct {
	ParaLinea
	BorradoEn time.Time
}

func FotosEnPapelera(ctx context.Context, bd *sql.DB, usuarioID int64) ([]EnPapelera, error) {
	filas, err := bd.QueryContext(ctx,
		`SELECT id, tipo, tomada, mini_estado, duracion_s, borrado_en
		   FROM fotos WHERE usuario_id = ? AND borrado = 1
		  ORDER BY borrado_en DESC, id DESC`, usuarioID)
	if err != nil {
		return nil, err
	}
	defer filas.Close()
	var out []EnPapelera
	for filas.Next() {
		var e EnPapelera
		var tomada, borradoEn string
		if err := filas.Scan(&e.ID, &e.Tipo, &tomada, &e.MiniEstado, &e.DuracionS, &borradoEn); err != nil {
			return nil, err
		}
		if t, err := time.Parse(time.RFC3339, tomada); err == nil {
			e.Tomada = t
			e.Dia = t.Format("2006-01-02")
		}
		e.BorradoEn, _ = time.Parse(time.RFC3339, borradoEn)
		out = append(out, e)
	}
	return out, filas.Err()
}

// ContarPapelera cuenta las fotos en la papelera del usuario.
func ContarPapelera(ctx context.Context, bd *sql.DB, usuarioID int64) (int, error) {
	var n int
	err := bd.QueryRowContext(ctx, `SELECT COUNT(*) FROM fotos WHERE usuario_id = ? AND borrado = 1`, usuarioID).Scan(&n)
	return n, err
}

// --- Sincronización del borrado hacia el móvil (servicio de sincronización) -------------------

// BorradaApp es una foto que el usuario ha mandado a la PAPELERA en la web, expuesta a la app para
// que esta pueda SINCRONIZAR el borrado: limpiar del teléfono la copia LOCAL de esa foto (la nube
// la CONSERVA en la papelera). Lleva la identidad ESTABLE del contenido —el hash sha256— para que
// la app sepa qué fichero del carrete corresponde, más el id y cuándo se borró (informativo).
type BorradaApp struct {
	ID        int64
	Hash      string
	Nombre    string
	BorradoEn time.Time
}

// topeBorradasApp acota la respuesta de FotosBorradasApp: una papelera enorme no debe devolver una
// respuesta sin fin. La app coteja por hash lo que quepa; la papelera no suele ser grande.
const topeBorradasApp = 20000

// FotosBorradasApp devuelve las fotos del usuario que están en la PAPELERA (borrado = 1), con su
// hash (identidad estable del contenido). El servidor NO borra nada: solo EXPONE lo que el usuario
// mandó a la papelera en la web, para que la app —si el usuario activó «Sincronizar borrados»— las
// coteje por hash con el carrete y limpie del teléfono la copia local de las que ya están a salvo
// en la nube. Como solo aparecen las que SIGUEN en la nube (en la papelera), cotejar por hash ya
// garantiza que lo que la app quite del móvil está guardado arriba; lo PURGADO (que ya no está en
// la nube) no sale aquí, así que nunca se propone quitar del teléfono algo que no esté a salvo.
func FotosBorradasApp(ctx context.Context, bd *sql.DB, usuarioID int64) ([]BorradaApp, error) {
	filas, err := bd.QueryContext(ctx,
		`SELECT id, hash, nombre_original, borrado_en
		   FROM fotos WHERE usuario_id = ? AND borrado = 1
		  ORDER BY borrado_en DESC, id DESC LIMIT ?`, usuarioID, topeBorradasApp)
	if err != nil {
		return nil, err
	}
	defer filas.Close()
	var out []BorradaApp
	for filas.Next() {
		var b BorradaApp
		var borradoEn string
		if err := filas.Scan(&b.ID, &b.Hash, &b.Nombre, &borradoEn); err != nil {
			return nil, err
		}
		b.BorradoEn, _ = time.Parse(time.RFC3339, borradoEn)
		out = append(out, b)
	}
	return out, filas.Err()
}

// CaducadasEnPapelera lista (id, hash, ruta, usuario) de las fotos cuya estancia en la papelera ya
// supera «dias», para el barrido automático. dias <= 0 ⇒ no se vacía nada.
type FotoCaducada struct {
	ID        int64
	UsuarioID int64
	Hash      string
	Ruta      string
}

func CaducadasEnPapelera(ctx context.Context, bd *sql.DB, dias int) ([]FotoCaducada, error) {
	if dias <= 0 {
		return nil, nil
	}
	limite := time.Now().UTC().Add(-time.Duration(dias) * 24 * time.Hour).Format(time.RFC3339)
	filas, err := bd.QueryContext(ctx,
		`SELECT id, usuario_id, hash, ruta FROM fotos
		  WHERE borrado = 1 AND borrado_en <> '' AND borrado_en < ?`, limite)
	if err != nil {
		return nil, err
	}
	defer filas.Close()
	var out []FotoCaducada
	for filas.Next() {
		var f FotoCaducada
		if err := filas.Scan(&f.ID, &f.UsuarioID, &f.Hash, &f.Ruta); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, filas.Err()
}

// --- FAVORITOS -------------------------------------------------------------------------------

// AlternarFavorito marca o desmarca una foto del usuario como favorita y devuelve el nuevo estado.
func AlternarFavorito(ctx context.Context, bd *sql.DB, id, usuarioID int64) (bool, error) {
	f, err := Obtener(ctx, bd, id, usuarioID)
	if err != nil {
		return false, err
	}
	if f == nil {
		return false, errors.New("esa foto no existe o no es tuya")
	}
	nuevo := !f.Favorito
	v := 0
	cuando := ""
	if nuevo {
		v = 1
		cuando = time.Now().UTC().Format(time.RFC3339)
	}
	_, err = bd.ExecContext(ctx,
		`UPDATE fotos SET favorito = ?, favorito_en = ? WHERE id = ? AND usuario_id = ?`,
		v, cuando, id, usuarioID)
	return nuevo, err
}

// Favoritas devuelve las fotos favoritas (activas) del usuario para la vista «Favoritos».
func Favoritas(ctx context.Context, bd *sql.DB, usuarioID int64) ([]ParaLinea, error) {
	return escanearLinea(bd.QueryContext(ctx,
		`SELECT id, tipo, tomada, mini_estado, duracion_s
		   FROM fotos WHERE usuario_id = ? AND favorito = 1 AND borrado = 0
		  ORDER BY favorito_en DESC, id DESC`, usuarioID))
}

// --- BUSCAR ----------------------------------------------------------------------------------

// Buscar encuentra fotos del usuario por nombre de fichero y/o rango de fechas y/o álbum.
// Todo opcional: texto "" no filtra por nombre; fechas cero no filtran; album 0 no filtra.
func Buscar(ctx context.Context, bd *sql.DB, usuarioID int64, texto string, desde, hasta time.Time, albumID int64, limite int) ([]ParaLinea, error) {
	if limite <= 0 || limite > 1000 {
		limite = 500
	}
	consulta := `SELECT f.id, f.tipo, f.tomada, f.mini_estado, f.duracion_s
	               FROM fotos f`
	args := []any{}
	where := ` WHERE f.usuario_id = ? AND f.borrado = 0`
	args = append(args, usuarioID)
	if albumID > 0 {
		consulta += ` JOIN album_fotos af ON af.foto_id = f.id`
		where += ` AND af.album_id = ?`
		args = append(args, albumID)
	}
	if t := strings.TrimSpace(texto); t != "" {
		where += ` AND f.nombre_original LIKE ? COLLATE NOCASE`
		args = append(args, "%"+escaparLike(t)+"%")
	}
	if !desde.IsZero() {
		where += ` AND f.tomada >= ?`
		args = append(args, desde.UTC().Format(time.RFC3339))
	}
	if !hasta.IsZero() {
		where += ` AND f.tomada <= ?`
		args = append(args, hasta.UTC().Format(time.RFC3339))
	}
	consulta += where + ` ORDER BY f.tomada DESC, f.id DESC LIMIT ?`
	args = append(args, limite)
	return escanearLinea(bd.QueryContext(ctx, consulta, args...))
}

// --- RECUERDOS («hace un año») ---------------------------------------------------------------

// Recuerdo agrupa las fotos de este mismo día (día y mes) de un año anterior.
type Recuerdo struct {
	Ano      int         `json:"ano"`
	HaceAnos int         `json:"hace_anos"`
	Etiqueta string      `json:"etiqueta"`
	Fotos    []ParaLinea `json:"fotos"`
}

// Recuerdos devuelve las fotos tomadas un día como hoy (mismo día y mes) en años ANTERIORES,
// agrupadas por año (lo más reciente primero). Calculado de las fechas EXIF; sin IA.
func Recuerdos(ctx context.Context, bd *sql.DB, usuarioID int64, hoy time.Time) ([]Recuerdo, error) {
	mmdd := hoy.Format("01-02")
	anoHoy := hoy.Year()
	filas, err := bd.QueryContext(ctx,
		`SELECT id, tipo, tomada, mini_estado, duracion_s
		   FROM fotos
		  WHERE usuario_id = ? AND borrado = 0
		    AND strftime('%m-%d', tomada) = ?
		    AND CAST(strftime('%Y', tomada) AS INTEGER) < ?
		  ORDER BY tomada DESC, id DESC`, usuarioID, mmdd, anoHoy)
	if err != nil {
		return nil, err
	}
	defer filas.Close()
	porAno := map[int]*Recuerdo{}
	var orden []int
	for filas.Next() {
		var f ParaLinea
		var tomada string
		if err := filas.Scan(&f.ID, &f.Tipo, &tomada, &f.MiniEstado, &f.DuracionS); err != nil {
			return nil, err
		}
		t, _ := time.Parse(time.RFC3339, tomada)
		f.Tomada = t
		f.Dia = t.Format("2006-01-02")
		a := t.Year()
		r := porAno[a]
		if r == nil {
			hace := anoHoy - a
			etq := "Hace " + itoaFotos(hace) + " años"
			if hace == 1 {
				etq = "Hace un año"
			}
			r = &Recuerdo{Ano: a, HaceAnos: hace, Etiqueta: etq}
			porAno[a] = r
			orden = append(orden, a)
		}
		r.Fotos = append(r.Fotos, f)
	}
	if err := filas.Err(); err != nil {
		return nil, err
	}
	// orden ya viene de más nuevo a más viejo porque la consulta ordena por tomada DESC.
	var out []Recuerdo
	for _, a := range orden {
		out = append(out, *porAno[a])
	}
	return out, nil
}

// --- «Puede que REPETIDAS» (huella perceptual) -----------------------------------------------

// GrupoParecidas es un grupo de fotos parecidas entre sí (candidatas a repetidas).
type GrupoParecidas struct {
	Fotos []ParaLinea `json:"fotos"`
}

// Repetidas agrupa las fotos del usuario cuyas huellas perceptuales están a poca distancia (fotos
// PARECIDAS: reediciones, recortes, reenvíos de WhatsApp). NO borra nada: solo propone grupos para
// que el usuario elija. Solo considera fotos (no vídeos) con huella ya calculada.
func Repetidas(ctx context.Context, bd *sql.DB, usuarioID int64) ([]GrupoParecidas, error) {
	filas, err := bd.QueryContext(ctx,
		`SELECT id, tipo, tomada, mini_estado, duracion_s, dhash
		   FROM fotos
		  WHERE usuario_id = ? AND borrado = 0 AND dhash_estado = 'hecha' AND dhash <> ''
		  ORDER BY tomada DESC, id DESC`, usuarioID)
	if err != nil {
		return nil, err
	}
	defer filas.Close()
	type item struct {
		p     ParaLinea
		dhash string
	}
	var items []item
	for filas.Next() {
		var it item
		var tomada string
		if err := filas.Scan(&it.p.ID, &it.p.Tipo, &tomada, &it.p.MiniEstado, &it.p.DuracionS, &it.dhash); err != nil {
			return nil, err
		}
		t, _ := time.Parse(time.RFC3339, tomada)
		it.p.Tomada = t
		it.p.Dia = t.Format("2006-01-02")
		items = append(items, it)
	}
	if err := filas.Err(); err != nil {
		return nil, err
	}
	// Union-Find sencillo: unir pares con distancia <= umbral (O(n^2), barato para unos miles).
	n := len(items)
	padre := make([]int, n)
	for i := range padre {
		padre[i] = i
	}
	var raiz func(int) int
	raiz = func(x int) int {
		for padre[x] != x {
			padre[x] = padre[padre[x]]
			x = padre[x]
		}
		return x
	}
	for i := 0; i < n; i++ {
		for j := i + 1; j < n; j++ {
			if huella.Distancia(items[i].dhash, items[j].dhash) <= UmbralParecidas {
				padre[raiz(i)] = raiz(j)
			}
		}
	}
	grupos := map[int][]ParaLinea{}
	var ordenG []int
	for i := 0; i < n; i++ {
		r := raiz(i)
		if _, hay := grupos[r]; !hay {
			ordenG = append(ordenG, r)
		}
		grupos[r] = append(grupos[r], items[i].p)
	}
	var out []GrupoParecidas
	for _, r := range ordenG {
		g := grupos[r]
		if len(g) >= 2 { // solo grupos con al menos 2 fotos (lo demás no es repetido)
			out = append(out, GrupoParecidas{Fotos: g})
		}
	}
	return out, nil
}

// ContarGruposRepetidas cuenta cuántos grupos de parecidas hay (para el aviso). Reutiliza Repetidas.
func ContarGruposRepetidas(ctx context.Context, bd *sql.DB, usuarioID int64) int {
	g, err := Repetidas(ctx, bd, usuarioID)
	if err != nil {
		return 0
	}
	return len(g)
}

// --- Huella perceptual: cola ------------------------------------------------------------------

// PendientesHuella lista fotos cuya huella aún no se ha calculado (para rellenar en segundo plano
// las que ya existían antes de esta versión). Solo fotos (los vídeos se marcan 'nd' aparte).
func PendientesHuella(ctx context.Context, bd *sql.DB, limite int) ([]Foto, error) {
	if limite <= 0 {
		limite = 50
	}
	filas, err := bd.QueryContext(ctx,
		`SELECT id, hash, tipo, mini_estado FROM fotos
		  WHERE dhash_estado = 'pendiente' AND tipo = 'foto' AND mini_estado = 'hecha'
		  ORDER BY id LIMIT ?`, limite)
	if err != nil {
		return nil, err
	}
	defer filas.Close()
	var out []Foto
	for filas.Next() {
		var f Foto
		if err := filas.Scan(&f.ID, &f.Hash, &f.Tipo, &f.MiniEstado); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, filas.Err()
}

// FijarHuella guarda la huella calculada (o el estado 'error'/'nd') de una foto.
func FijarHuella(ctx context.Context, bd *sql.DB, id int64, dhash, estado string) error {
	_, err := bd.ExecContext(ctx,
		`UPDATE fotos SET dhash = ?, dhash_estado = ? WHERE id = ?`, dhash, estado, id)
	return err
}

// --- Ayudantes internos ----------------------------------------------------------------------

func escanearLinea(filas *sql.Rows, err error) ([]ParaLinea, error) {
	if err != nil {
		return nil, err
	}
	defer filas.Close()
	var out []ParaLinea
	for filas.Next() {
		var f ParaLinea
		var tomada string
		if err := filas.Scan(&f.ID, &f.Tipo, &tomada, &f.MiniEstado, &f.DuracionS); err != nil {
			return nil, err
		}
		if t, err := time.Parse(time.RFC3339, tomada); err == nil {
			f.Tomada = t
			f.Dia = t.Format("2006-01-02")
		}
		out = append(out, f)
	}
	if out == nil {
		out = []ParaLinea{}
	}
	return out, filas.Err()
}

// escaparLike escapa los comodines de LIKE (% y _) para que una búsqueda literal no los interprete.
// Se usa con «ESCAPE» implícito de SQLite: aquí escapamos con \ y añadimos ESCAPE en la consulta...
// para mantenerlo simple, sustituimos los comodines por el propio carácter escapado que SQLite
// trata como literal si no hay ESCAPE; por seguridad, los neutralizamos a '_' comodín de 1.
func escaparLike(s string) string {
	// Sustituir % y _ por un espacio no es ideal; mejor dejar que actúen como comodín suave.
	// Para una búsqueda sencilla y segura, quitamos los comodines del término del usuario.
	r := strings.NewReplacer("%", "", "_", "")
	return r.Replace(s)
}

func itoaFotos(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

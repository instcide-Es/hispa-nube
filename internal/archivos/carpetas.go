// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Carpetas: el árbol de carpetas por usuario (crear, renombrar, mover, papelera) y las consultas
// de navegación (contenido de una carpeta, «migas de pan», árbol para el desplegable de mover).
package archivos

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Carpeta es una fila de la tabla carpetas.
type Carpeta struct {
	ID          int64
	UsuarioID   int64
	PadreID     int64 // 0 = raíz
	Nombre      string
	Borrado     bool
	BorradoEn   time.Time
	Creado      time.Time
	Actualizado time.Time
	// Solo para listados: número de subcarpetas y de ficheros activos dentro.
	NumSub  int
	NumFich int
}

const columnasCarpeta = `id, usuario_id, padre_id, nombre, borrado, borrado_en, creado, actualizado`

func escanearCarpeta(sc interface{ Scan(...any) error }) (*Carpeta, error) {
	var c Carpeta
	var padre sql.NullInt64
	var borrado int
	var borradoEn, creado, actualizado string
	err := sc.Scan(&c.ID, &c.UsuarioID, &padre, &c.Nombre, &borrado, &borradoEn, &creado, &actualizado)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if padre.Valid {
		c.PadreID = padre.Int64
	}
	c.Borrado = borrado != 0
	c.BorradoEn, _ = time.Parse(time.RFC3339, borradoEn)
	c.Creado, _ = time.Parse(time.RFC3339, creado)
	c.Actualizado, _ = time.Parse(time.RFC3339, actualizado)
	return &c, nil
}

// ObtenerCarpeta devuelve una carpeta activa del usuario (nil si no existe o no es suya).
func (a Almacen) ObtenerCarpeta(ctx context.Context, id, usuarioID int64) (*Carpeta, error) {
	if id == 0 {
		return nil, nil // la raíz no es una fila
	}
	return escanearCarpeta(a.BD.QueryRowContext(ctx,
		`SELECT `+columnasCarpeta+` FROM carpetas WHERE id = ? AND usuario_id = ? AND borrado = 0`, id, usuarioID))
}

// ObtenerCarpetaCualquiera devuelve una carpeta activa por id SIN comprobar dueño (uso del motor
// de compartir, tras comprobar el permiso).
func (a Almacen) ObtenerCarpetaCualquiera(ctx context.Context, id int64) (*Carpeta, error) {
	if id == 0 {
		return nil, nil
	}
	return escanearCarpeta(a.BD.QueryRowContext(ctx,
		`SELECT `+columnasCarpeta+` FROM carpetas WHERE id = ? AND borrado = 0`, id))
}

// CrearCarpeta crea una subcarpeta dentro de padreID (0 = raíz). El nombre debe ser válido y no
// repetirse entre las carpetas activas del mismo sitio.
func (a Almacen) CrearCarpeta(ctx context.Context, usuarioID, padreID int64, nombre string) (int64, error) {
	n, err := validarNombre(nombre)
	if err != nil {
		return 0, errors.New("el nombre de la carpeta no vale (sin barras ni vacío)")
	}
	if padreID != 0 && !carpetaActiva(ctx, a.BD, usuarioID, padreID) {
		return 0, errors.New("la carpeta donde quieres crearla no existe o no es tuya")
	}
	res, err := a.BD.ExecContext(ctx,
		`INSERT INTO carpetas (usuario_id, padre_id, nombre) VALUES (?,?,?)`,
		usuarioID, carpetaNull(padreID), n)
	if err != nil {
		if esViolacionUnica(err) {
			return 0, errors.New("ya hay una carpeta con ese nombre aquí")
		}
		return 0, err
	}
	id, _ := res.LastInsertId()
	return id, nil
}

// RenombrarCarpeta cambia el nombre de una carpeta del usuario.
func (a Almacen) RenombrarCarpeta(ctx context.Context, usuarioID, id int64, nombre string) error {
	n, err := validarNombre(nombre)
	if err != nil {
		return errors.New("el nombre no vale")
	}
	c, err := a.ObtenerCarpeta(ctx, id, usuarioID)
	if err != nil {
		return err
	}
	if c == nil {
		return errors.New("esa carpeta no existe o no es tuya")
	}
	_, err = a.BD.ExecContext(ctx,
		`UPDATE carpetas SET nombre = ?, actualizado = ? WHERE id = ? AND usuario_id = ?`,
		n, ahora(), id, usuarioID)
	if err != nil && esViolacionUnica(err) {
		return errors.New("ya hay una carpeta con ese nombre aquí")
	}
	return err
}

// MoverCarpeta mueve una carpeta dentro de otra (0 = raíz). Evita ciclos (no se puede meter una
// carpeta dentro de sí misma ni de una de sus descendientes).
func (a Almacen) MoverCarpeta(ctx context.Context, usuarioID, id, destino int64) error {
	if id == 0 {
		return errors.New("no se puede mover la raíz")
	}
	c, err := a.ObtenerCarpeta(ctx, id, usuarioID)
	if err != nil {
		return err
	}
	if c == nil {
		return errors.New("esa carpeta no existe o no es tuya")
	}
	if destino == id {
		return errors.New("una carpeta no puede ir dentro de sí misma")
	}
	if destino != 0 {
		if !carpetaActiva(ctx, a.BD, usuarioID, destino) {
			return errors.New("la carpeta de destino no existe o no es tuya")
		}
		// El destino no puede ser una descendiente de la que movemos.
		desc, err := a.EsDescendiente(ctx, usuarioID, id, destino)
		if err != nil {
			return err
		}
		if desc {
			return errors.New("no puedes mover una carpeta dentro de una de sus subcarpetas")
		}
	}
	_, err = a.BD.ExecContext(ctx,
		`UPDATE carpetas SET padre_id = ?, actualizado = ? WHERE id = ? AND usuario_id = ?`,
		carpetaNull(destino), ahora(), id, usuarioID)
	if err != nil && esViolacionUnica(err) {
		return errors.New("ya hay una carpeta con ese nombre en el destino")
	}
	return err
}

// BorrarCarpeta manda una carpeta a la papelera (sus subcarpetas y ficheros quedan dentro y
// dejan de verse en la navegación normal; al restaurarla, reaparecen).
func (a Almacen) BorrarCarpeta(ctx context.Context, usuarioID, id int64) error {
	res, err := a.BD.ExecContext(ctx,
		`UPDATE carpetas SET borrado = 1, borrado_en = ?, actualizado = ? WHERE id = ? AND usuario_id = ? AND borrado = 0`,
		ahora(), ahora(), id, usuarioID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errors.New("esa carpeta no existe o no es tuya")
	}
	return nil
}

// RestaurarCarpeta saca una carpeta de la papelera. Si su padre ya no está activo, la devuelve a
// la raíz. Si el nombre choca, le añade un sufijo.
func (a Almacen) RestaurarCarpeta(ctx context.Context, usuarioID, id int64) error {
	c, err := escanearCarpeta(a.BD.QueryRowContext(ctx,
		`SELECT `+columnasCarpeta+` FROM carpetas WHERE id = ? AND usuario_id = ? AND borrado = 1`, id, usuarioID))
	if err != nil {
		return err
	}
	if c == nil {
		return errors.New("esa carpeta no está en la papelera")
	}
	destino := c.PadreID
	if destino != 0 && !carpetaActiva(ctx, a.BD, usuarioID, destino) {
		destino = 0
	}
	nombre := c.Nombre
	for i := 2; existeNombreCarpeta(ctx, a.BD, usuarioID, destino, nombre, id); i++ {
		nombre = c.Nombre + " (" + itoaPeq(i) + ")"
		if i > 9999 {
			break
		}
	}
	_, err = a.BD.ExecContext(ctx,
		`UPDATE carpetas SET borrado = 0, borrado_en = '', padre_id = ?, nombre = ?, actualizado = ?
		  WHERE id = ? AND usuario_id = ?`,
		carpetaNull(destino), nombre, ahora(), id, usuarioID)
	return err
}

// PurgarCarpeta borra DEFINITIVAMENTE una carpeta de la papelera y todo su contenido (en cascada
// por las claves foráneas), y limpia del disco los blobs que ya no referencie ninguna otra fila.
func (a Almacen) PurgarCarpeta(ctx context.Context, usuarioID, id int64) error {
	var n int
	if err := a.BD.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM carpetas WHERE id = ? AND usuario_id = ? AND borrado = 1`, id, usuarioID).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return errors.New("esa carpeta no está en la papelera")
	}
	// Recoger los blobs de todos los ficheros del subárbol ANTES de borrar.
	ids, err := a.subarbolIDs(ctx, usuarioID, id)
	if err != nil {
		return err
	}
	type blob struct{ hash, ruta string }
	var blobs []blob
	for _, cid := range ids {
		filas, err := a.BD.QueryContext(ctx,
			`SELECT hash, ruta FROM archivos WHERE usuario_id = ? AND IFNULL(carpeta_id,0) = ?`, usuarioID, cid)
		if err != nil {
			return err
		}
		for filas.Next() {
			var b blob
			if err := filas.Scan(&b.hash, &b.ruta); err != nil {
				filas.Close()
				return err
			}
			blobs = append(blobs, b)
		}
		filas.Close()
	}
	// Borrar la carpeta: la cascada se lleva subcarpetas y archivos.
	if _, err := a.BD.ExecContext(ctx, `DELETE FROM carpetas WHERE id = ? AND usuario_id = ?`, id, usuarioID); err != nil {
		return err
	}
	for _, b := range blobs {
		a.quizaBorrarBlob(ctx, usuarioID, b.hash, b.ruta)
	}
	return nil
}

// subarbolIDs devuelve el id de la carpeta y los de todas sus descendientes (activas o no).
func (a Almacen) subarbolIDs(ctx context.Context, usuarioID, raiz int64) ([]int64, error) {
	ids := []int64{raiz}
	cola := []int64{raiz}
	for len(cola) > 0 {
		actual := cola[0]
		cola = cola[1:]
		filas, err := a.BD.QueryContext(ctx,
			`SELECT id FROM carpetas WHERE usuario_id = ? AND padre_id = ?`, usuarioID, actual)
		if err != nil {
			return nil, err
		}
		for filas.Next() {
			var id int64
			if err := filas.Scan(&id); err != nil {
				filas.Close()
				return nil, err
			}
			ids = append(ids, id)
			cola = append(cola, id)
		}
		filas.Close()
	}
	return ids, nil
}

// --- Navegación ------------------------------------------------------------------------------

// SubcarpetasDe lista las subcarpetas activas de una carpeta (0 = raíz), con el recuento de lo que
// contienen, en orden alfabético.
func (a Almacen) SubcarpetasDe(ctx context.Context, usuarioID, carpetaID int64) ([]Carpeta, error) {
	filas, err := a.BD.QueryContext(ctx, `
		SELECT `+columnasCarpeta+`,
		    (SELECT COUNT(*) FROM carpetas s WHERE s.padre_id = c.id AND s.borrado = 0) AS nsub,
		    (SELECT COUNT(*) FROM archivos f WHERE f.carpeta_id = c.id AND f.borrado = 0) AS nfich
		  FROM carpetas c
		 WHERE c.usuario_id = ? AND IFNULL(c.padre_id,0) = ? AND c.borrado = 0
		 ORDER BY c.nombre COLLATE NOCASE`, usuarioID, carpetaID)
	if err != nil {
		return nil, err
	}
	defer filas.Close()
	var out []Carpeta
	for filas.Next() {
		var c Carpeta
		var padre sql.NullInt64
		var borrado int
		var borradoEn, creado, actualizado string
		if err := filas.Scan(&c.ID, &c.UsuarioID, &padre, &c.Nombre, &borrado, &borradoEn, &creado,
			&actualizado, &c.NumSub, &c.NumFich); err != nil {
			return nil, err
		}
		if padre.Valid {
			c.PadreID = padre.Int64
		}
		c.Creado, _ = time.Parse(time.RFC3339, creado)
		out = append(out, c)
	}
	return out, filas.Err()
}

// Migas devuelve la cadena de carpetas desde la raíz hasta carpetaID (incluida), para las «migas
// de pan». Para la raíz devuelve una lista vacía. Protegida contra ciclos.
func (a Almacen) Migas(ctx context.Context, usuarioID, carpetaID int64) ([]Carpeta, error) {
	var cadena []Carpeta
	visto := map[int64]bool{}
	for carpetaID != 0 {
		if visto[carpetaID] {
			break
		}
		visto[carpetaID] = true
		c, err := a.ObtenerCarpeta(ctx, carpetaID, usuarioID)
		if err != nil {
			return nil, err
		}
		if c == nil {
			break
		}
		cadena = append([]Carpeta{*c}, cadena...)
		carpetaID = c.PadreID
	}
	return cadena, nil
}

// TodasCarpetas devuelve todas las carpetas activas del usuario con su ruta completa («A / B /
// C»), ordenadas por ruta. Sirve para el desplegable de «mover a…».
type CarpetaRuta struct {
	ID   int64
	Ruta string
}

func (a Almacen) TodasCarpetas(ctx context.Context, usuarioID int64) ([]CarpetaRuta, error) {
	filas, err := a.BD.QueryContext(ctx,
		`SELECT id, IFNULL(padre_id,0), nombre FROM carpetas WHERE usuario_id = ? AND borrado = 0`, usuarioID)
	if err != nil {
		return nil, err
	}
	defer filas.Close()
	type nodo struct {
		padre  int64
		nombre string
	}
	nodos := map[int64]nodo{}
	for filas.Next() {
		var id, padre int64
		var nombre string
		if err := filas.Scan(&id, &padre, &nombre); err != nil {
			return nil, err
		}
		nodos[id] = nodo{padre: padre, nombre: nombre}
	}
	if err := filas.Err(); err != nil {
		return nil, err
	}
	rutaDe := func(id int64) string {
		var partes []string
		visto := map[int64]bool{}
		for id != 0 {
			if visto[id] {
				break
			}
			visto[id] = true
			n, ok := nodos[id]
			if !ok {
				break
			}
			partes = append([]string{n.nombre}, partes...)
			id = n.padre
		}
		return join(partes, " / ")
	}
	var out []CarpetaRuta
	for id := range nodos {
		out = append(out, CarpetaRuta{ID: id, Ruta: rutaDe(id)})
	}
	ordenarPorRuta(out)
	return out, nil
}

// --- Papelera --------------------------------------------------------------------------------

// CarpetasEnPapelera devuelve las carpetas que el usuario envió a la papelera y cuyo padre NO
// está también en la papelera (es decir, las «raíces» de cada borrado), para no repetir lo
// anidado.
func (a Almacen) CarpetasEnPapelera(ctx context.Context, usuarioID int64) ([]Carpeta, error) {
	filas, err := a.BD.QueryContext(ctx, `
		SELECT `+columnasCarpeta+` FROM carpetas c
		 WHERE c.usuario_id = ? AND c.borrado = 1
		   AND (c.padre_id IS NULL OR NOT EXISTS
		        (SELECT 1 FROM carpetas p WHERE p.id = c.padre_id AND p.borrado = 1))
		 ORDER BY c.borrado_en DESC`, usuarioID)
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

// ArchivosEnPapelera devuelve los ficheros en la papelera cuya carpeta NO está a su vez en la
// papelera (los que el usuario borró directamente).
func (a Almacen) ArchivosEnPapelera(ctx context.Context, usuarioID int64) ([]Archivo, error) {
	filas, err := a.BD.QueryContext(ctx, `
		SELECT `+columnasArchivo+` FROM archivos f
		 WHERE f.usuario_id = ? AND f.borrado = 1
		   AND (f.carpeta_id IS NULL OR NOT EXISTS
		        (SELECT 1 FROM carpetas p WHERE p.id = f.carpeta_id AND p.borrado = 1))
		 ORDER BY f.borrado_en DESC`, usuarioID)
	if err != nil {
		return nil, err
	}
	defer filas.Close()
	return escanearArchivos(filas)
}

// --- Descendencia (para mover y para los enlaces de carpeta) ---------------------------------

// EsDescendiente dice si «posible» está dentro (a cualquier profundidad) de «raiz», para el mismo
// usuario. Protegida contra ciclos.
func (a Almacen) EsDescendiente(ctx context.Context, usuarioID, raiz, posible int64) (bool, error) {
	visto := map[int64]bool{}
	id := posible
	for id != 0 {
		if visto[id] {
			return false, nil
		}
		visto[id] = true
		var padre sql.NullInt64
		err := a.BD.QueryRowContext(ctx,
			`SELECT padre_id FROM carpetas WHERE id = ? AND usuario_id = ?`, id, usuarioID).Scan(&padre)
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		p := int64(0)
		if padre.Valid {
			p = padre.Int64
		}
		if p == raiz {
			return true, nil
		}
		id = p
	}
	return false, nil
}

// CarpetaDentroDe dice si carpetaID es la propia raiz o una descendiente de raiz (para los enlaces
// públicos de carpeta: solo se puede navegar DENTRO de lo compartido).
func (a Almacen) CarpetaDentroDe(ctx context.Context, usuarioID, raiz, carpetaID int64) (bool, error) {
	if carpetaID == raiz {
		return true, nil
	}
	return a.EsDescendiente(ctx, usuarioID, raiz, carpetaID)
}

// ArchivoDentroDe dice si un fichero está en la carpeta raiz o en alguna de sus descendientes.
func (a Almacen) ArchivoDentroDe(ctx context.Context, usuarioID, raiz, archivoID int64) (bool, error) {
	f, err := a.ObtenerCualquiera(ctx, archivoID)
	if err != nil || f == nil || f.UsuarioID != usuarioID {
		return false, err
	}
	return a.CarpetaDentroDe(ctx, usuarioID, raiz, f.CarpetaID)
}

// --- utilidades pequeñas ---------------------------------------------------------------------

func existeNombreCarpeta(ctx context.Context, bd *sql.DB, usuarioID, padreID int64, nombre string, exceptoID int64) bool {
	var c int
	_ = bd.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM carpetas
		  WHERE usuario_id = ? AND IFNULL(padre_id,0) = ? AND nombre = ? AND borrado = 0 AND id <> ?`,
		usuarioID, padreID, nombre, exceptoID).Scan(&c)
	return c > 0
}

func esViolacionUnica(err error) bool {
	return err != nil && contieneInsensible(err.Error(), "unique")
}

func contieneInsensible(s, sub string) bool {
	return len(s) >= len(sub) && indexInsensible(s, sub) >= 0
}

func indexInsensible(s, sub string) int {
	S := []byte(s)
	for i := 0; i+len(sub) <= len(S); i++ {
		ok := true
		for j := 0; j < len(sub); j++ {
			a := S[i+j]
			b := sub[j]
			if a >= 'A' && a <= 'Z' {
				a += 'a' - 'A'
			}
			if b >= 'A' && b <= 'Z' {
				b += 'a' - 'A'
			}
			if a != b {
				ok = false
				break
			}
		}
		if ok {
			return i
		}
	}
	return -1
}

func itoaPeq(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

func join(partes []string, sep string) string {
	out := ""
	for i, p := range partes {
		if i > 0 {
			out += sep
		}
		out += p
	}
	return out
}

func ordenarPorRuta(xs []CarpetaRuta) {
	for i := 1; i < len(xs); i++ {
		for j := i; j > 0 && menosRuta(xs[j], xs[j-1]); j-- {
			xs[j], xs[j-1] = xs[j-1], xs[j]
		}
	}
}

func menosRuta(a, b CarpetaRuta) bool {
	return minusc(a.Ruta) < minusc(b.Ruta)
}

func minusc(s string) string {
	bs := []byte(s)
	for i, c := range bs {
		if c >= 'A' && c <= 'Z' {
			bs[i] = c + ('a' - 'A')
		}
	}
	return string(bs)
}

// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Paquete agenda: contactos (CardDAV) y calendario (CalDAV). Fase 5b.
//
// Guarda los vCard (.vcf) y los iCalendar (.ics) TAL CUAL en la base, uno por fila, con un «etag»
// (sha256 corto) para el control de cambios y un «sync_seq» para la sincronización incremental
// (sync-collection de WebDAV). El aislamiento por usuario es total: todas las consultas filtran
// por usuario_id (o por una colección que ya se comprobó que es del usuario).
//
// El transporte (CardDAV/CalDAV, XML, autenticación) vive en el paquete servidor; aquí solo está
// la lógica de datos y un parseo/pintado mínimo de vCard/iCal para la vista web y el export.
package agenda

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

// --- Tipos -----------------------------------------------------------------------------------

// Libreta es una libreta de contactos (colección CardDAV).
type Libreta struct {
	ID        int64
	UsuarioID int64
	Slug      string
	Nombre    string
	SyncSeq   int64
}

// Calendario es un calendario (colección CalDAV).
type Calendario struct {
	ID        int64
	UsuarioID int64
	Slug      string
	Nombre    string
	Color     string
	SyncSeq   int64
}

// Objeto es un recurso DAV (un contacto o un evento) ya resuelto.
type Objeto struct {
	ID            int64
	UID           string
	NombreFichero string
	ETag          string
	Datos         string
	SyncSeq       int64
	Borrado       bool
	// Campos de resumen para la vista web.
	Nombre     string // contacto: FN · evento: SUMMARY
	Extra1     string // contacto: teléfono · evento: inicio
	Extra2     string // contacto: correo · evento: fin
	TodoDia    bool
	Creado     string
	Modificado string
}

// ETagDe calcula el etag (sha256 corto) de un contenido.
func ETagDe(datos string) string {
	suma := sha256.Sum256([]byte(datos))
	return hex.EncodeToString(suma[:])[:16]
}

// --- Colecciones por defecto -----------------------------------------------------------------

// AsegurarColecciones crea, si faltan, la libreta y el calendario «principal» del usuario. Se
// llama al entrar por DAV o al abrir la agenda en la web (idempotente).
func AsegurarColecciones(ctx context.Context, bd *sql.DB, usuarioID int64) error {
	if _, err := bd.ExecContext(ctx,
		`INSERT OR IGNORE INTO libretas (usuario_id, slug, nombre) VALUES (?, 'principal', 'Contactos')`,
		usuarioID); err != nil {
		return err
	}
	if _, err := bd.ExecContext(ctx,
		`INSERT OR IGNORE INTO calendarios (usuario_id, slug, nombre) VALUES (?, 'principal', 'Calendario')`,
		usuarioID); err != nil {
		return err
	}
	return nil
}

// --- Libretas / calendarios ------------------------------------------------------------------

func escanearLibreta(fila interface{ Scan(...any) error }) (*Libreta, error) {
	var l Libreta
	err := fila.Scan(&l.ID, &l.UsuarioID, &l.Slug, &l.Nombre, &l.SyncSeq)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &l, nil
}

// LibretaPorSlug busca una libreta del usuario por su slug. (nil, nil) si no existe.
func LibretaPorSlug(ctx context.Context, bd *sql.DB, usuarioID int64, slug string) (*Libreta, error) {
	return escanearLibreta(bd.QueryRowContext(ctx,
		`SELECT id, usuario_id, slug, nombre, sync_seq FROM libretas WHERE usuario_id = ? AND slug = ?`,
		usuarioID, slug))
}

// Libretas lista las libretas del usuario.
func Libretas(ctx context.Context, bd *sql.DB, usuarioID int64) ([]Libreta, error) {
	filas, err := bd.QueryContext(ctx,
		`SELECT id, usuario_id, slug, nombre, sync_seq FROM libretas WHERE usuario_id = ? ORDER BY id`, usuarioID)
	if err != nil {
		return nil, err
	}
	defer filas.Close()
	var out []Libreta
	for filas.Next() {
		var l Libreta
		if err := filas.Scan(&l.ID, &l.UsuarioID, &l.Slug, &l.Nombre, &l.SyncSeq); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, filas.Err()
}

func escanearCalendario(fila interface{ Scan(...any) error }) (*Calendario, error) {
	var c Calendario
	err := fila.Scan(&c.ID, &c.UsuarioID, &c.Slug, &c.Nombre, &c.Color, &c.SyncSeq)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// CalendarioPorSlug busca un calendario del usuario por su slug. (nil, nil) si no existe.
func CalendarioPorSlug(ctx context.Context, bd *sql.DB, usuarioID int64, slug string) (*Calendario, error) {
	return escanearCalendario(bd.QueryRowContext(ctx,
		`SELECT id, usuario_id, slug, nombre, color, sync_seq FROM calendarios WHERE usuario_id = ? AND slug = ?`,
		usuarioID, slug))
}

// Calendarios lista los calendarios del usuario.
func Calendarios(ctx context.Context, bd *sql.DB, usuarioID int64) ([]Calendario, error) {
	filas, err := bd.QueryContext(ctx,
		`SELECT id, usuario_id, slug, nombre, color, sync_seq FROM calendarios WHERE usuario_id = ? ORDER BY id`, usuarioID)
	if err != nil {
		return nil, err
	}
	defer filas.Close()
	var out []Calendario
	for filas.Next() {
		var c Calendario
		if err := filas.Scan(&c.ID, &c.UsuarioID, &c.Slug, &c.Nombre, &c.Color, &c.SyncSeq); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, filas.Err()
}

// siguienteSeq incrementa el contador de una colección y devuelve el nuevo valor. tabla es
// "libretas" o "calendarios". Debe llamarse dentro de una transacción de escritura.
func siguienteSeq(ctx context.Context, tx *sql.Tx, tabla string, colID int64) (int64, error) {
	if _, err := tx.ExecContext(ctx, `UPDATE `+tabla+` SET sync_seq = sync_seq + 1 WHERE id = ?`, colID); err != nil {
		return 0, err
	}
	var seq int64
	err := tx.QueryRowContext(ctx, `SELECT sync_seq FROM `+tabla+` WHERE id = ?`, colID).Scan(&seq)
	return seq, err
}

// --- Contactos ---------------------------------------------------------------------------------

// ListarContactos devuelve los contactos VIVOS (sin lápidas) de una libreta, para la vista web.
func ListarContactos(ctx context.Context, bd *sql.DB, libretaID int64) ([]Objeto, error) {
	filas, err := bd.QueryContext(ctx,
		`SELECT id, uid, nombre_fichero, etag, datos, sync_seq, nombre, telefono, correo, creado, modificado
		   FROM contactos WHERE libreta_id = ? AND borrado = 0
		   ORDER BY nombre COLLATE NOCASE, id`, libretaID)
	if err != nil {
		return nil, err
	}
	defer filas.Close()
	var out []Objeto
	for filas.Next() {
		var o Objeto
		if err := filas.Scan(&o.ID, &o.UID, &o.NombreFichero, &o.ETag, &o.Datos, &o.SyncSeq,
			&o.Nombre, &o.Extra1, &o.Extra2, &o.Creado, &o.Modificado); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, filas.Err()
}

// ContactoPorFichero busca un contacto (vivo o lápida) por su nombre de recurso.
func ContactoPorFichero(ctx context.Context, bd *sql.DB, libretaID int64, fichero string) (*Objeto, error) {
	var o Objeto
	var borrado int
	err := bd.QueryRowContext(ctx,
		`SELECT id, uid, nombre_fichero, etag, datos, sync_seq, borrado, nombre, telefono, correo
		   FROM contactos WHERE libreta_id = ? AND nombre_fichero = ?`, libretaID, fichero).
		Scan(&o.ID, &o.UID, &o.NombreFichero, &o.ETag, &o.Datos, &o.SyncSeq, &borrado, &o.Nombre, &o.Extra1, &o.Extra2)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	o.Borrado = borrado != 0
	return &o, nil
}

// GuardarContacto crea o actualiza un contacto (PUT de CardDAV). Devuelve el etag nuevo.
func GuardarContacto(ctx context.Context, bd *sql.DB, lib *Libreta, fichero, datos string) (string, error) {
	uid := extraerUID(datos, "vcard")
	if uid == "" {
		uid = strings.TrimSuffix(fichero, ".vcf")
	}
	etag := ETagDe(datos)
	nombre, tel, correo := resumenVCard(datos)
	ahora := time.Now().UTC().Format(time.RFC3339)

	tx, err := bd.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	seq, err := siguienteSeq(ctx, tx, "libretas", lib.ID)
	if err != nil {
		return "", err
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO contactos (libreta_id, usuario_id, uid, nombre_fichero, etag, datos, nombre, telefono, correo, sync_seq, borrado, creado, modificado)
		VALUES (?,?,?,?,?,?,?,?,?,?,0,?,?)
		ON CONFLICT(libreta_id, nombre_fichero) DO UPDATE SET
		    uid=excluded.uid, etag=excluded.etag, datos=excluded.datos, nombre=excluded.nombre,
		    telefono=excluded.telefono, correo=excluded.correo, sync_seq=excluded.sync_seq,
		    borrado=0, modificado=excluded.modificado`,
		lib.ID, lib.UsuarioID, uid, fichero, etag, datos, nombre, tel, correo, seq, ahora, ahora)
	if err != nil {
		return "", err
	}
	return etag, tx.Commit()
}

// BorrarContacto deja una lápida (borrado=1) para que la sincronización se entere de la baja.
func BorrarContacto(ctx context.Context, bd *sql.DB, lib *Libreta, fichero string) error {
	tx, err := bd.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	seq, err := siguienteSeq(ctx, tx, "libretas", lib.ID)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx,
		`UPDATE contactos SET borrado = 1, datos = '', sync_seq = ?, modificado = ?
		  WHERE libreta_id = ? AND nombre_fichero = ?`,
		seq, time.Now().UTC().Format(time.RFC3339), lib.ID, fichero)
	if err != nil {
		return err
	}
	return tx.Commit()
}

// CambiosContactos devuelve los contactos con sync_seq > desde (para sync-collection). Si desde<=0
// devuelve TODOS los vivos (sincronización inicial). Incluye lápidas cuando desde>0.
func CambiosContactos(ctx context.Context, bd *sql.DB, libretaID int64, desde int64) ([]Objeto, error) {
	var filas *sql.Rows
	var err error
	if desde <= 0 {
		filas, err = bd.QueryContext(ctx,
			`SELECT id, uid, nombre_fichero, etag, sync_seq, borrado FROM contactos
			  WHERE libreta_id = ? AND borrado = 0 ORDER BY sync_seq`, libretaID)
	} else {
		filas, err = bd.QueryContext(ctx,
			`SELECT id, uid, nombre_fichero, etag, sync_seq, borrado FROM contactos
			  WHERE libreta_id = ? AND sync_seq > ? ORDER BY sync_seq`, libretaID, desde)
	}
	if err != nil {
		return nil, err
	}
	defer filas.Close()
	var out []Objeto
	for filas.Next() {
		var o Objeto
		var borrado int
		if err := filas.Scan(&o.ID, &o.UID, &o.NombreFichero, &o.ETag, &o.SyncSeq, &borrado); err != nil {
			return nil, err
		}
		o.Borrado = borrado != 0
		out = append(out, o)
	}
	return out, filas.Err()
}

// ExportarContactos concatena todos los vCard vivos de una libreta (para descargar un .vcf).
func ExportarContactos(ctx context.Context, bd *sql.DB, libretaID int64) (string, error) {
	cs, err := ListarContactos(ctx, bd, libretaID)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, c := range cs {
		b.WriteString(strings.TrimRight(c.Datos, "\r\n"))
		b.WriteString("\r\n")
	}
	return b.String(), nil
}

// --- Eventos -----------------------------------------------------------------------------------

// ListarEventos devuelve los eventos vivos de un calendario, para la vista web (por fecha).
func ListarEventos(ctx context.Context, bd *sql.DB, calendarioID int64) ([]Objeto, error) {
	filas, err := bd.QueryContext(ctx,
		`SELECT id, uid, nombre_fichero, etag, datos, sync_seq, resumen, inicio, fin, todo_el_dia, creado, modificado
		   FROM eventos WHERE calendario_id = ? AND borrado = 0
		   ORDER BY inicio, id`, calendarioID)
	if err != nil {
		return nil, err
	}
	defer filas.Close()
	var out []Objeto
	for filas.Next() {
		var o Objeto
		var todo int
		if err := filas.Scan(&o.ID, &o.UID, &o.NombreFichero, &o.ETag, &o.Datos, &o.SyncSeq,
			&o.Nombre, &o.Extra1, &o.Extra2, &todo, &o.Creado, &o.Modificado); err != nil {
			return nil, err
		}
		o.TodoDia = todo != 0
		out = append(out, o)
	}
	return out, filas.Err()
}

// EventoPorFichero busca un evento (vivo o lápida) por su nombre de recurso.
func EventoPorFichero(ctx context.Context, bd *sql.DB, calendarioID int64, fichero string) (*Objeto, error) {
	var o Objeto
	var borrado, todo int
	err := bd.QueryRowContext(ctx,
		`SELECT id, uid, nombre_fichero, etag, datos, sync_seq, borrado, resumen, inicio, fin, todo_el_dia
		   FROM eventos WHERE calendario_id = ? AND nombre_fichero = ?`, calendarioID, fichero).
		Scan(&o.ID, &o.UID, &o.NombreFichero, &o.ETag, &o.Datos, &o.SyncSeq, &borrado, &o.Nombre, &o.Extra1, &o.Extra2, &todo)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	o.Borrado = borrado != 0
	o.TodoDia = todo != 0
	return &o, nil
}

// GuardarEvento crea o actualiza un evento (PUT de CalDAV). Devuelve el etag nuevo.
func GuardarEvento(ctx context.Context, bd *sql.DB, cal *Calendario, fichero, datos string) (string, error) {
	uid := extraerUID(datos, "vevent")
	if uid == "" {
		uid = strings.TrimSuffix(fichero, ".ics")
	}
	etag := ETagDe(datos)
	resumen, inicio, fin, todo := resumenICal(datos)
	ahora := time.Now().UTC().Format(time.RFC3339)
	t := 0
	if todo {
		t = 1
	}

	tx, err := bd.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	seq, err := siguienteSeq(ctx, tx, "calendarios", cal.ID)
	if err != nil {
		return "", err
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO eventos (calendario_id, usuario_id, uid, nombre_fichero, etag, datos, resumen, inicio, fin, todo_el_dia, sync_seq, borrado, creado, modificado)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,0,?,?)
		ON CONFLICT(calendario_id, nombre_fichero) DO UPDATE SET
		    uid=excluded.uid, etag=excluded.etag, datos=excluded.datos, resumen=excluded.resumen,
		    inicio=excluded.inicio, fin=excluded.fin, todo_el_dia=excluded.todo_el_dia,
		    sync_seq=excluded.sync_seq, borrado=0, modificado=excluded.modificado`,
		cal.ID, cal.UsuarioID, uid, fichero, etag, datos, resumen, inicio, fin, t, seq, ahora, ahora)
	if err != nil {
		return "", err
	}
	return etag, tx.Commit()
}

// BorrarEvento deja una lápida para la sincronización.
func BorrarEvento(ctx context.Context, bd *sql.DB, cal *Calendario, fichero string) error {
	tx, err := bd.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	seq, err := siguienteSeq(ctx, tx, "calendarios", cal.ID)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx,
		`UPDATE eventos SET borrado = 1, datos = '', sync_seq = ?, modificado = ?
		  WHERE calendario_id = ? AND nombre_fichero = ?`,
		seq, time.Now().UTC().Format(time.RFC3339), cal.ID, fichero)
	if err != nil {
		return err
	}
	return tx.Commit()
}

// CambiosEventos devuelve los eventos con sync_seq > desde (para sync-collection).
func CambiosEventos(ctx context.Context, bd *sql.DB, calendarioID int64, desde int64) ([]Objeto, error) {
	var filas *sql.Rows
	var err error
	if desde <= 0 {
		filas, err = bd.QueryContext(ctx,
			`SELECT id, uid, nombre_fichero, etag, sync_seq, borrado FROM eventos
			  WHERE calendario_id = ? AND borrado = 0 ORDER BY sync_seq`, calendarioID)
	} else {
		filas, err = bd.QueryContext(ctx,
			`SELECT id, uid, nombre_fichero, etag, sync_seq, borrado FROM eventos
			  WHERE calendario_id = ? AND sync_seq > ? ORDER BY sync_seq`, calendarioID, desde)
	}
	if err != nil {
		return nil, err
	}
	defer filas.Close()
	var out []Objeto
	for filas.Next() {
		var o Objeto
		var borrado int
		if err := filas.Scan(&o.ID, &o.UID, &o.NombreFichero, &o.ETag, &o.SyncSeq, &borrado); err != nil {
			return nil, err
		}
		o.Borrado = borrado != 0
		out = append(out, o)
	}
	return out, filas.Err()
}

// ExportarCalendario arma un VCALENDAR con todos los VEVENT vivos (para descargar un .ics).
func ExportarCalendario(ctx context.Context, bd *sql.DB, calendarioID int64) (string, error) {
	es, err := ListarEventos(ctx, bd, calendarioID)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//Hispa Nube//Agenda//ES\r\n")
	for _, e := range es {
		for _, v := range extraerBloques(e.Datos, "VEVENT") {
			b.WriteString(v)
		}
	}
	b.WriteString("END:VCALENDAR\r\n")
	return b.String(), nil
}

// ContarContactos y ContarEventos: totales vivos (para la vista web y los avisos).
func ContarContactos(ctx context.Context, bd *sql.DB, libretaID int64) int {
	var n int
	_ = bd.QueryRowContext(ctx, `SELECT COUNT(*) FROM contactos WHERE libreta_id = ? AND borrado = 0`, libretaID).Scan(&n)
	return n
}

func ContarEventos(ctx context.Context, bd *sql.DB, calendarioID int64) int {
	var n int
	_ = bd.QueryRowContext(ctx, `SELECT COUNT(*) FROM eventos WHERE calendario_id = ? AND borrado = 0`, calendarioID).Scan(&n)
	return n
}

// ContarObjetosDeUsuario cuenta los objetos de agenda VIVOS (contactos + eventos) de un usuario,
// en todas sus colecciones. Sirve para el tope de número por usuario (N-22): como CardDAV/CalDAV
// deja crear objetos sin límite, hay que frenarlo para que no hinchen la base SQLite.
func ContarObjetosDeUsuario(ctx context.Context, bd *sql.DB, usuarioID int64) int {
	var nc, ne int
	_ = bd.QueryRowContext(ctx, `SELECT COUNT(*) FROM contactos WHERE usuario_id = ? AND borrado = 0`, usuarioID).Scan(&nc)
	_ = bd.QueryRowContext(ctx, `SELECT COUNT(*) FROM eventos   WHERE usuario_id = ? AND borrado = 0`, usuarioID).Scan(&ne)
	return nc + ne
}

// BytesDeUsuario suma los bytes que ocupan los vCard/iCal vivos de un usuario (para que la agenda
// cuente también para la cuota de espacio, N-22).
func BytesDeUsuario(ctx context.Context, bd *sql.DB, usuarioID int64) int64 {
	var bc, be int64
	_ = bd.QueryRowContext(ctx, `SELECT COALESCE(SUM(LENGTH(datos)),0) FROM contactos WHERE usuario_id = ? AND borrado = 0`, usuarioID).Scan(&bc)
	_ = bd.QueryRowContext(ctx, `SELECT COALESCE(SUM(LENGTH(datos)),0) FROM eventos   WHERE usuario_id = ? AND borrado = 0`, usuarioID).Scan(&be)
	return bc + be
}

// NuevoUID genera un UID razonable para un objeto creado desde la web.
func NuevoUID(prefijo string) string {
	return fmt.Sprintf("%s-%d", prefijo, time.Now().UnixNano())
}

// --- Búsqueda por ID (para la edición desde la web) ------------------------------------------

// ContactoPorID busca un contacto por su id, comprobando que es del usuario (aislamiento).
func ContactoPorID(ctx context.Context, bd *sql.DB, usuarioID, id int64) (*Objeto, error) {
	var o Objeto
	var borrado int
	err := bd.QueryRowContext(ctx,
		`SELECT id, uid, nombre_fichero, etag, datos, borrado, nombre, telefono, correo
		   FROM contactos WHERE id = ? AND usuario_id = ?`, id, usuarioID).
		Scan(&o.ID, &o.UID, &o.NombreFichero, &o.ETag, &o.Datos, &borrado, &o.Nombre, &o.Extra1, &o.Extra2)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	o.Borrado = borrado != 0
	return &o, nil
}

// EventoPorID busca un evento por su id, comprobando que es del usuario (aislamiento).
func EventoPorID(ctx context.Context, bd *sql.DB, usuarioID, id int64) (*Objeto, error) {
	var o Objeto
	var borrado, todo int
	err := bd.QueryRowContext(ctx,
		`SELECT id, uid, nombre_fichero, etag, datos, borrado, resumen, inicio, fin, todo_el_dia
		   FROM eventos WHERE id = ? AND usuario_id = ?`, id, usuarioID).
		Scan(&o.ID, &o.UID, &o.NombreFichero, &o.ETag, &o.Datos, &borrado, &o.Nombre, &o.Extra1, &o.Extra2, &todo)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	o.Borrado = borrado != 0
	o.TodoDia = todo != 0
	return &o, nil
}

// CamposContacto desglosa un vCard en los campos sueltos del formulario de edición web.
func CamposContacto(datos string) (nombre, apellidos, telefono, correo, notas string) {
	for _, l := range desdoblar(datos) {
		prop, _, valor := partirLinea(l)
		switch prop {
		case "N":
			ps := strings.Split(valor, ";")
			if len(ps) >= 1 {
				apellidos = desescaparTexto(ps[0])
			}
			if len(ps) >= 2 {
				nombre = desescaparTexto(ps[1])
			}
		case "TEL":
			if telefono == "" {
				telefono = desescaparTexto(valor)
			}
		case "EMAIL":
			if correo == "" {
				correo = desescaparTexto(valor)
			}
		case "NOTE":
			notas = desescaparTexto(valor)
		}
	}
	if nombre == "" && apellidos == "" {
		nombre, _, _ = resumenVCard(datos)
	}
	return nombre, apellidos, telefono, correo, notas
}

// CamposEvento desglosa un VEVENT en los campos del formulario web (fechas en formato de los
// <input type=datetime-local/date>).
func CamposEvento(datos string) (resumen, inicio, fin, descripcion string, todoDia bool) {
	enEvento := false
	for _, l := range desdoblar(datos) {
		prop, params, valor := partirLinea(l)
		if prop == "BEGIN" && strings.EqualFold(valor, "VEVENT") {
			enEvento = true
			continue
		}
		if prop == "END" && strings.EqualFold(valor, "VEVENT") {
			break
		}
		if !enEvento {
			continue
		}
		switch prop {
		case "SUMMARY":
			resumen = desescaparTexto(valor)
		case "DESCRIPTION":
			descripcion = desescaparTexto(valor)
		case "DTSTART":
			inicio, todoDia = fechaFormulario(valor, params)
		case "DTEND":
			fin, _ = fechaFormulario(valor, params)
		}
	}
	return resumen, inicio, fin, descripcion, todoDia
}

// fechaFormulario pasa una fecha iCal al valor que esperan los <input> del formulario:
// "2006-01-02" (día entero) o "2006-01-02T15:04" (con hora).
func fechaFormulario(valor, params string) (string, bool) {
	valor = strings.TrimSpace(valor)
	esFecha := strings.Contains(params, "VALUE=DATE") || (len(valor) == 8 && !strings.Contains(valor, "T"))
	for _, f := range []string{"20060102T150405Z", "20060102T150405", "20060102"} {
		if t, err := time.Parse(f, valor); err == nil {
			if esFecha || f == "20060102" {
				return t.Format("2006-01-02"), true
			}
			return t.Local().Format("2006-01-02T15:04"), false
		}
	}
	return valor, esFecha
}

// --- Importación (desde un .vcf / .ics subido en la web) -------------------------------------

// sanearFichero deja un nombre de recurso seguro (solo letras, cifras, punto, guion y guion bajo).
func sanearFichero(s string) string {
	var b strings.Builder
	for _, c := range s {
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') ||
			c == '.' || c == '-' || c == '_' {
			b.WriteRune(c)
		} else {
			b.WriteByte('-')
		}
	}
	r := b.String()
	if r == "" || r == "." {
		r = NuevoUID("item")
	}
	if len(r) > 120 {
		r = r[:120]
	}
	return r
}

// ImportarContacto guarda un vCard suelto en la libreta, dándole un nombre de recurso a partir de
// su UID (o uno nuevo si no tiene). Devuelve el nombre de fichero usado.
func ImportarContacto(ctx context.Context, bd *sql.DB, lib *Libreta, vcard string) (string, error) {
	uid := extraerUID(vcard, "vcard")
	if uid == "" {
		uid = NuevoUID("contacto")
		vcard = inyectarUID(vcard, "VCARD", uid)
	}
	fichero := sanearFichero(uid) + ".vcf"
	_, err := GuardarContacto(ctx, bd, lib, fichero, vcard)
	return fichero, err
}

// ImportarEvento guarda un VCALENDAR suelto (con un VEVENT) en el calendario.
func ImportarEvento(ctx context.Context, bd *sql.DB, cal *Calendario, ics string) (string, error) {
	uid := extraerUID(ics, "vevent")
	if uid == "" {
		uid = NuevoUID("evento")
		ics = inyectarUID(ics, "VEVENT", uid)
	}
	fichero := sanearFichero(uid) + ".ics"
	_, err := GuardarEvento(ctx, bd, cal, fichero, ics)
	return fichero, err
}

// inyectarUID añade una línea UID justo tras el primer BEGIN:<tipo> si el objeto no la trae.
func inyectarUID(datos, tipo, uid string) string {
	lineas := desdoblar(datos)
	var b strings.Builder
	for _, l := range lineas {
		b.WriteString(l)
		b.WriteString("\r\n")
		prop, _, valor := partirLinea(l)
		if prop == "BEGIN" && strings.EqualFold(valor, tipo) {
			b.WriteString("UID:" + escaparTexto(uid) + "\r\n")
		}
	}
	return b.String()
}

// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Handlers de COMPARTIR para gente CON cuenta (fase 3, ampliado en la fase 4 con carpetas y
// ficheros):
//   - crear y revocar ENLACES públicos,
//   - compartir con un USUARIO o un GRUPO (ver/editar) y revocar,
//   - «Compartido»: lo que yo comparto (enlaces + comparticiones), para verlo y revocarlo,
//   - «Compartido conmigo»: lo que me han compartido (álbumes, carpetas y ficheros), respetando
//     el aislamiento,
//   - ver (y, con permiso, editar) un álbum compartido conmigo.
//
// El PERMISO se comprueba SIEMPRE en el servidor en cada acción (no basta con ocultar botones):
// un usuario que llame a mano a una ruta sobre algo que no es suyo ni le han compartido recibe
// 403/404. Todo lo que cambia estado pasa por CSRF (ver conCSRF).
package servidor

import (
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"hispanube/internal/archivos"
	"hispanube/internal/cola"
	"hispanube/internal/compartir"
	"hispanube/internal/fotos"
	"hispanube/internal/grupos"
	"hispanube/internal/usuarios"
)

// =============================================================================================
// «Compartido»: lo que yo comparto
// =============================================================================================

func (s *Servidor) compartidoPaginaHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	enlaces, err := compartir.ListarEnlacesDe(r.Context(), s.bd, u.ID)
	if err != nil {
		s.registro.Error("listar enlaces", "error", err)
		http.Error(w, "error interno", http.StatusInternalServerError)
		return
	}
	comparticiones, err := compartir.ListarCompartidoPor(r.Context(), s.bd, u.ID)
	if err != nil {
		s.registro.Error("listar comparticiones", "error", err)
		http.Error(w, "error interno", http.StatusInternalServerError)
		return
	}
	s.render(w, r, "compartido.html", map[string]any{
		"Titulo":         "Compartido",
		"Base":           s.baseURL(r),
		"Enlaces":        enlaces,
		"Comparticiones": comparticiones,
	})
}

// apiCrearEnlaceHandler crea un enlace público para un recurso del usuario.
func (s *Servidor) apiCrearEnlaceHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	var ent struct {
		Tipo       string `json:"tipo"`
		RecursoID  int64  `json:"recurso_id"`
		Clave      string `json:"clave"`
		Permiso    string `json:"permiso"`
		CaducaDias int    `json:"caduca_dias"`
	}
	if !decodificarJSON(w, r, &ent, 8<<10) {
		return
	}
	var caduca time.Time
	if ent.CaducaDias > 0 {
		caduca = time.Now().Add(time.Duration(ent.CaducaDias) * 24 * time.Hour)
	}
	tok, _, err := compartir.CrearEnlace(r.Context(), s.bd, u.ID, ent.Tipo, ent.RecursoID, ent.Clave, ent.Permiso, caduca)
	if err != nil {
		escribirJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	escribirJSON(w, http.StatusOK, map[string]any{
		"url": s.baseURL(r) + "/c/" + tok,
	})
}

func (s *Servidor) apiRevocarEnlaceHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	// usuarioID se pasa para que NADIE revoque enlaces de otro (403 si no es suyo).
	if err := compartir.RevocarEnlace(r.Context(), s.bd, id, u.ID); err != nil {
		escribirJSON(w, http.StatusForbidden, map[string]string{"error": err.Error()})
		return
	}
	escribirJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// apiCompartirHandler comparte un recurso con un usuario o un grupo.
func (s *Servidor) apiCompartirHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	var ent struct {
		Tipo        string `json:"tipo"`
		RecursoID   int64  `json:"recurso_id"`
		DestinoTipo string `json:"destino_tipo"`
		DestinoID   int64  `json:"destino_id"`
		Permiso     string `json:"permiso"`
	}
	if !decodificarJSON(w, r, &ent, 8<<10) {
		return
	}
	if err := compartir.Compartir(r.Context(), s.bd, u.ID, ent.Tipo, ent.RecursoID, ent.DestinoTipo, ent.DestinoID, ent.Permiso); err != nil {
		escribirJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	escribirJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Servidor) apiRevocarComparticionHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err := compartir.RevocarComparticion(r.Context(), s.bd, id, u.ID); err != nil {
		escribirJSON(w, http.StatusForbidden, map[string]string{"error": err.Error()})
		return
	}
	escribirJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// apiDestinosHandler devuelve la lista de personas y grupos con los que compartir (sin uno mismo).
func (s *Servidor) apiDestinosHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	lista, err := usuarios.Listar(r.Context(), s.bd)
	if err != nil {
		escribirJSON(w, http.StatusInternalServerError, map[string]string{"error": "no se pudo leer"})
		return
	}
	type persona struct {
		ID     int64  `json:"id"`
		Nombre string `json:"nombre"`
	}
	var personas []persona
	for _, x := range lista {
		if x.ID == u.ID {
			continue
		}
		nombre := x.Usuario
		if n := strings.TrimSpace(x.Nombre); n != "" && !strings.EqualFold(n, x.Usuario) {
			nombre = x.Nombre + " (" + x.Usuario + ")"
		}
		personas = append(personas, persona{ID: x.ID, Nombre: nombre})
	}
	gs, _ := grupos.Listar(r.Context(), s.bd)
	var gruposJSON []persona
	for _, g := range gs {
		gruposJSON = append(gruposJSON, persona{ID: g.ID, Nombre: g.Nombre})
	}
	if personas == nil {
		personas = []persona{}
	}
	if gruposJSON == nil {
		gruposJSON = []persona{}
	}
	escribirJSON(w, http.StatusOK, map[string]any{"usuarios": personas, "grupos": gruposJSON})
}

// =============================================================================================
// «Compartido conmigo»
// =============================================================================================

// ficheroCompartidoVista adapta un fichero compartido para la plantilla.
type ficheroCompartidoVista struct {
	compartir.FicheroCompartido
	Icono      string
	VerEnLinea bool
	TamanoTxt  string
}

func (s *Servidor) compartidoConmigoPaginaHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	albumes, err := compartir.AlbumesCompartidosConmigo(r.Context(), s.bd, u.ID)
	if err != nil {
		s.registro.Error("compartido conmigo (álbumes)", "error", err)
		http.Error(w, "error interno", http.StatusInternalServerError)
		return
	}
	carpetas, err := compartir.CarpetasCompartidasConmigo(r.Context(), s.bd, u.ID)
	if err != nil {
		s.registro.Error("compartido conmigo (carpetas)", "error", err)
		http.Error(w, "error interno", http.StatusInternalServerError)
		return
	}
	fichs, err := compartir.ArchivosCompartidosConmigo(r.Context(), s.bd, u.ID)
	if err != nil {
		s.registro.Error("compartido conmigo (ficheros)", "error", err)
		http.Error(w, "error interno", http.StatusInternalServerError)
		return
	}
	var fv []ficheroCompartidoVista
	for _, f := range fichs {
		fv = append(fv, ficheroCompartidoVista{
			FicheroCompartido: f,
			Icono:             archivos.IconoDe(f.Mime, f.Nombre),
			VerEnLinea:        archivos.SePuedeVerEnLinea(f.Mime),
			TamanoTxt:         tamanoLegible(f.Tamano),
		})
	}
	s.render(w, r, "compartido_conmigo.html", map[string]any{
		"Titulo":   "Compartido conmigo",
		"Albumes":  albumes,
		"Carpetas": carpetas,
		"Ficheros": fv,
	})
}

// compartidoAlbumPaginaHandler muestra un álbum compartido conmigo (si tengo permiso).
func (s *Servidor) compartidoAlbumPaginaHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	albumID := idDeRuta(r)
	dueno, permiso, ok := compartir.PermisoSobreAlbum(r.Context(), s.bd, u.ID, albumID)
	if !ok || dueno {
		// Si es suyo, que use la vista normal de álbum; si no tiene acceso, 404.
		http.NotFound(w, r)
		return
	}
	var nombre, duenoNombre string
	_ = s.bd.QueryRowContext(r.Context(),
		`SELECT a.nombre, COALESCE(u.usuario,'') FROM albumes a LEFT JOIN usuarios u ON u.id = a.usuario_id WHERE a.id = ?`,
		albumID).Scan(&nombre, &duenoNombre)
	s.render(w, r, "compartido_album.html", map[string]any{
		"Titulo":      nombre,
		"AlbumID":     albumID,
		"Nombre":      nombre,
		"Dueno":       duenoNombre,
		"PuedeEditar": permiso == compartir.PermisoEditar,
	})
}

func (s *Servidor) apiCompartidoAlbumFotosHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	albumID := idDeRuta(r)
	if _, _, ok := compartir.PermisoSobreAlbum(r.Context(), s.bd, u.ID, albumID); !ok {
		escribirJSON(w, http.StatusForbidden, map[string]string{"error": "no tienes acceso a este álbum"})
		return
	}
	lista, err := compartir.FotosDeAlbum(r.Context(), s.bd, albumID)
	if err != nil {
		escribirJSON(w, http.StatusInternalServerError, map[string]string{"error": "no se pudo leer"})
		return
	}
	if lista == nil {
		lista = []compartir.FotoEnAlbum{}
	}
	escribirJSON(w, http.StatusOK, map[string]any{"fotos": lista})
}

// apiCompartidoQuitarHandler quita una foto de un álbum compartido (requiere permiso editar).
func (s *Servidor) apiCompartidoQuitarHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	albumID := idDeRuta(r)
	_, permiso, ok := compartir.PermisoSobreAlbum(r.Context(), s.bd, u.ID, albumID)
	if !ok || permiso != compartir.PermisoEditar {
		escribirJSON(w, http.StatusForbidden, map[string]string{"error": "no puedes editar este álbum"})
		return
	}
	ids := idsDeJSON(leerJSON(r))
	for _, fid := range ids {
		if _, err := s.bd.ExecContext(r.Context(),
			`DELETE FROM album_fotos WHERE album_id = ? AND foto_id = ?`, albumID, fid); err != nil {
			escribirJSON(w, http.StatusInternalServerError, map[string]string{"error": "no se pudo quitar"})
			return
		}
	}
	escribirJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// apiCompartidoAnadirHandler añade fotos PROPIAS del usuario a un álbum compartido (permiso editar).
func (s *Servidor) apiCompartidoAnadirHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	albumID := idDeRuta(r)
	_, permiso, ok := compartir.PermisoSobreAlbum(r.Context(), s.bd, u.ID, albumID)
	if !ok || permiso != compartir.PermisoEditar {
		escribirJSON(w, http.StatusForbidden, map[string]string{"error": "no puedes editar este álbum"})
		return
	}
	ids := idsDeJSON(leerJSON(r))
	n := 0
	for _, fid := range ids {
		// Solo puede añadir fotos SUYAS (no mete fotos de terceros en el álbum de otro).
		res, err := s.bd.ExecContext(r.Context(), `
			INSERT OR IGNORE INTO album_fotos (album_id, foto_id)
			SELECT ?, ? WHERE EXISTS (SELECT 1 FROM fotos WHERE id = ? AND usuario_id = ?)`,
			albumID, fid, fid, u.ID)
		if err != nil {
			escribirJSON(w, http.StatusInternalServerError, map[string]string{"error": "no se pudo añadir"})
			return
		}
		if af, _ := res.RowsAffected(); af > 0 {
			n++
		}
	}
	escribirJSON(w, http.StatusOK, map[string]any{"anadidas": n})
}

// --- Medios en contexto compartido (viewer registrado) --------------------------------------
// El que recibe una compartición es gente de confianza (familia): ve el original tal cual (con
// su EXIF). El aislamiento se respeta: solo puede ver fotos que estén en algo compartido con él.

func (s *Servidor) compartidoMiniaturaHandler(w http.ResponseWriter, r *http.Request) {
	f := s.fotoCompartidaDeRuta(w, r)
	if f == nil {
		return
	}
	tam := r.URL.Query().Get("t")
	if tam != cola.TamGrande {
		tam = cola.TamRejilla
	}
	ruta := cola.RutaMini(s.cfg.RutaMiniaturas, f.Hash, tam)
	fichero, err := os.Open(ruta)
	if err != nil || f.MiniEstado != "hecha" {
		s.miniaturaProvisional(w, f)
		return
	}
	defer fichero.Close()
	info, err := fichero.Stat()
	if err != nil {
		s.miniaturaProvisional(w, f)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeContent(w, r, "", info.ModTime(), fichero)
}

func (s *Servidor) compartidoOriginalHandler(w http.ResponseWriter, r *http.Request) {
	s.servirCompartidoOriginal(w, r, false)
}
func (s *Servidor) compartidoDescargarHandler(w http.ResponseWriter, r *http.Request) {
	s.servirCompartidoOriginal(w, r, true)
}

func (s *Servidor) servirCompartidoOriginal(w http.ResponseWriter, r *http.Request, descarga bool) {
	f := s.fotoCompartidaDeRuta(w, r)
	if f == nil {
		return
	}
	fichero, err := os.Open(f.Ruta)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer fichero.Close()
	info, err := fichero.Stat()
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if f.Mime != "" {
		w.Header().Set("Content-Type", f.Mime)
	}
	nombre := f.NombreOriginal
	if nombre == "" {
		nombre = "medio-" + itoa(int(f.ID))
	}
	disp := "inline"
	if descarga {
		disp = "attachment"
	}
	w.Header().Set("Content-Disposition", disp+`; filename="`+nombreSeguro(nombre)+`"`)
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeContent(w, r, nombre, info.ModTime(), fichero)
}

// fotoCompartidaDeRuta devuelve la foto SOLO si está compartida con el usuario (o es suya); si no,
// 404. Esto es lo que impide ver fotos ajenas cambiando el id a mano.
func (s *Servidor) fotoCompartidaDeRuta(w http.ResponseWriter, r *http.Request) *fotos.Foto {
	u := usuarioActual(r)
	id := idDeRuta(r)
	// ¿Es suya? (acceso normal)
	if f, _ := fotos.Obtener(r.Context(), s.bd, id, u.ID); f != nil {
		return f
	}
	// ¿Se la han compartido (directa o por álbum/grupo)?
	if compartir.PuedeVerFotoCompartida(r.Context(), s.bd, u.ID, id) {
		f, _ := fotos.ObtenerCualquiera(r.Context(), s.bd, id)
		if f != nil {
			return f
		}
	}
	http.NotFound(w, r)
	return nil
}

// =============================================================================================
// Panel de administración: ver y revocar lo compartido de TODOS
// =============================================================================================

func (s *Servidor) adminCompartidoPaginaHandler(w http.ResponseWriter, r *http.Request) {
	enlaces, err := compartir.ListarTodosEnlaces(r.Context(), s.bd)
	if err != nil {
		http.Error(w, "error interno", http.StatusInternalServerError)
		return
	}
	comparticiones, err := compartir.ListarTodasComparticiones(r.Context(), s.bd)
	if err != nil {
		http.Error(w, "error interno", http.StatusInternalServerError)
		return
	}
	s.render(w, r, "admin_compartido.html", map[string]any{
		"Titulo":         "Compartido (todos)",
		"Base":           s.baseURL(r),
		"Enlaces":        enlaces,
		"Comparticiones": comparticiones,
	})
}

func (s *Servidor) adminRevocarEnlaceHandler(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	// usuarioID = 0 ⇒ el admin puede revocar cualquiera.
	if err := compartir.RevocarEnlace(r.Context(), s.bd, id, 0); err != nil {
		s.volverAAdminCompartido(w, r, err.Error())
		return
	}
	s.volverAAdminCompartido(w, r, "")
}

func (s *Servidor) adminRevocarComparticionHandler(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err := compartir.RevocarComparticion(r.Context(), s.bd, id, 0); err != nil {
		s.volverAAdminCompartido(w, r, err.Error())
		return
	}
	s.volverAAdminCompartido(w, r, "")
}

func (s *Servidor) volverAAdminCompartido(w http.ResponseWriter, r *http.Request, _ string) {
	http.Redirect(w, r, s.prefijo(r)+"/admin/compartido", http.StatusSeeOther)
}

// --- Ayudante: URL base pública (esquema + host + prefijo) -----------------------------------

func (s *Servidor) baseURL(r *http.Request) string {
	esquema := "http"
	if esHTTPS(r) {
		esquema = "https"
	}
	return esquema + "://" + r.Host + s.prefijo(r)
}

// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Handlers PÚBLICOS de CARPETAS y FICHEROS compartidos por enlace (fase 4). Mismas reglas de oro
// que las fotos públicas:
//   - solo se ve/baja lo que cuelga del recurso compartido (se comprueba en el servidor que la
//     carpeta/fichero pedido es descendiente de lo compartido; no se puede «saltar» con el id),
//   - quien no tiene cuenta NUNCA sube nada ni gasta disco del dueño (aquí no hay subida),
//   - las IMÁGENES se sirven SIN EXIF/GPS (se limpian al vuelo); PDF y demás, tal cual,
//   - SIEMPRE «X-Content-Type-Options: nosniff» y se descarga todo lo que no sea PDF o imagen
//     (un .html o .svg subido jamás se sirve en línea: no se ejecuta nada),
//   - 404 uniforme, noindex, contraseña opcional con freno de intentos.
package servidor

import (
	"net/http"
	"os"
	"strconv"

	"hispanube/internal/archivos"
	"hispanube/internal/compartir"
)

// publicoEnlaceArchivos resuelve el enlace (carpeta o fichero), aplica noindex, freno por IP y la
// contraseña. Devuelve el enlace o nil tras responder.
func (s *Servidor) publicoEnlaceArchivos(w http.ResponseWriter, r *http.Request, tipos ...string) *compartir.EnlacePublico {
	s.cabecerasPublicas(w)
	if ok, _ := s.frenoPublico.Permitido("pub:" + ipCliente(r)); !ok {
		http.Error(w, "Demasiadas peticiones, prueba en un momento.", http.StatusTooManyRequests)
		return nil
	}
	e := s.enlaceDeRuta(w, r)
	if e == nil {
		return nil
	}
	okTipo := false
	for _, t := range tipos {
		if e.TipoRecurso == t {
			okTipo = true
		}
	}
	if !okTipo {
		http.NotFound(w, r)
		return nil
	}
	if !s.claveResuelta(r, e) {
		http.NotFound(w, r)
		return nil
	}
	return e
}

// --- Página de una CARPETA compartida --------------------------------------------------------

// publicoCarpetaRaiz pinta la raíz del enlace de carpeta (lo llama publicoPaginaHandler).
func (s *Servidor) publicoCarpetaRaiz(w http.ResponseWriter, r *http.Request, e *compartir.EnlacePublico) {
	s.pintarCarpetaPublica(w, r, e, e.RecursoID)
}

// publicoCarpetaHandler navega DENTRO de una carpeta compartida: /c/{token}/a/carpeta/{cid}.
func (s *Servidor) publicoCarpetaHandler(w http.ResponseWriter, r *http.Request) {
	e := s.publicoEnlaceArchivos(w, r, compartir.RecursoCarpeta)
	if e == nil {
		return
	}
	cid, _ := strconv.ParseInt(r.PathValue("cid"), 10, 64)
	s.pintarCarpetaPublica(w, r, e, cid)
}

func (s *Servidor) pintarCarpetaPublica(w http.ResponseWriter, r *http.Request, e *compartir.EnlacePublico, carpetaID int64) {
	alm := s.almacenArchivos()
	// La carpeta pedida tiene que ser la raíz compartida o una descendiente suya (del dueño).
	dentro, err := alm.CarpetaDentroDe(r.Context(), e.UsuarioID, e.RecursoID, carpetaID)
	if err != nil || !dentro {
		http.NotFound(w, r)
		return
	}
	// N-14: ni la carpeta compartida ni la que se navega pueden estar en la PAPELERA
	// (ObtenerCarpetaCualquiera filtra borrado=0: si está borrada, devuelve nil → 404).
	if c, _ := alm.ObtenerCarpetaCualquiera(r.Context(), carpetaID); c == nil {
		http.NotFound(w, r)
		return
	}
	if c, _ := alm.ObtenerCarpetaCualquiera(r.Context(), e.RecursoID); c == nil {
		http.NotFound(w, r)
		return
	}
	subs, err := alm.SubcarpetasDe(r.Context(), e.UsuarioID, carpetaID)
	if err != nil {
		http.Error(w, "error interno", http.StatusInternalServerError)
		return
	}
	fichs, err := alm.ArchivosDeCarpeta(r.Context(), e.UsuarioID, carpetaID)
	if err != nil {
		http.Error(w, "error interno", http.StatusInternalServerError)
		return
	}
	// Migas DENTRO de lo compartido (desde la raíz del enlace, no desde la raíz del dueño).
	migasCompletas, _ := alm.Migas(r.Context(), e.UsuarioID, carpetaID)
	var migas []archivos.Carpeta
	visto := false
	for _, c := range migasCompletas {
		if c.ID == e.RecursoID {
			visto = true
		}
		if visto {
			migas = append(migas, c)
		}
	}

	var fv []ficheroVista
	for _, f := range fichs {
		fv = append(fv, ficheroVista{
			Archivo:    f,
			Icono:      archivos.IconoDe(f.Mime, f.Nombre),
			VerEnLinea: archivos.SePuedeVerEnLinea(f.Mime),
			TamanoTxt:  tamanoLegible(f.Tamano),
		})
	}
	base := s.prefijo(r) + "/c/" + e.Token
	s.render(w, r, "publico_carpeta.html", map[string]any{
		"Titulo":         e.Titulo,
		"Base":           base,
		"RaizID":         e.RecursoID,
		"CarpetaID":      carpetaID,
		"Migas":          migas,
		"Subcarpetas":    subs,
		"Archivos":       fv,
		"PuedeDescargar": e.PuedeDescargar(),
		"Publico":        true,
	})
}

// --- Página de un FICHERO compartido suelto --------------------------------------------------

func (s *Servidor) publicoFicheroRaiz(w http.ResponseWriter, r *http.Request, e *compartir.EnlacePublico) {
	f, _ := s.almacenArchivos().ObtenerCualquiera(r.Context(), e.RecursoID)
	if f == nil {
		http.NotFound(w, r)
		return
	}
	base := s.prefijo(r) + "/c/" + e.Token
	s.render(w, r, "publico_fichero.html", map[string]any{
		"Titulo":         e.Titulo,
		"Base":           base,
		"FicheroID":      f.ID,
		"Nombre":         f.Nombre,
		"Icono":          archivos.IconoDe(f.Mime, f.Nombre),
		"TamanoTxt":      tamanoLegible(f.Tamano),
		"VerEnLinea":     archivos.SePuedeVerEnLinea(f.Mime),
		"EsPDF":          archivos.EsPDF(f.Mime),
		"PuedeDescargar": e.PuedeDescargar(),
		"Publico":        true,
	})
}

// --- Servir ficheros de un enlace (carpeta o fichero) ----------------------------------------

// publicoArchivoPermitido comprueba que el fichero pedido pertenece de verdad a lo compartido.
func (s *Servidor) publicoArchivoPermitido(r *http.Request, e *compartir.EnlacePublico, archivoID int64) (*archivos.Archivo, bool) {
	alm := s.almacenArchivos()
	if e.TipoRecurso == compartir.RecursoFichero {
		if archivoID != e.RecursoID {
			return nil, false
		}
	} else {
		dentro, err := alm.ArchivoDentroDe(r.Context(), e.UsuarioID, e.RecursoID, archivoID)
		if err != nil || !dentro {
			return nil, false
		}
	}
	f, _ := alm.ObtenerCualquiera(r.Context(), archivoID)
	if f == nil {
		return nil, false
	}
	return f, true
}

// publicoArchivoVerHandler sirve un fichero EN LÍNEA (solo PDF e imágenes; lo demás, 404: hay que
// descargarlo). Las imágenes van SIN EXIF.
func (s *Servidor) publicoArchivoVerHandler(w http.ResponseWriter, r *http.Request) {
	e := s.publicoEnlaceArchivos(w, r, compartir.RecursoCarpeta, compartir.RecursoFichero)
	if e == nil {
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	f, ok := s.publicoArchivoPermitido(r, e, id)
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	switch {
	case archivos.EsPDF(f.Mime):
		fichero, err := os.Open(f.Ruta)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer fichero.Close()
		info, _ := fichero.Stat()
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Disposition", `inline; filename="`+nombreSeguro(f.Nombre)+`"`)
		http.ServeContent(w, r, f.Nombre, info.ModTime(), fichero)
	case archivos.EsImagenPrevisualizable(f.Mime):
		// N-15: imagen limpia servida por caché + semáforo (no re-limpiar en cada vista).
		s.servirLimpioCacheado(w, r, "img", f.Hash, f.Ruta, f.Mime, nombreSeguro(f.Nombre), false)
	default:
		http.NotFound(w, r) // no previsualizable
	}
}

// publicoArchivoDescargarHandler descarga un fichero del enlace (si permite descargar). Las
// imágenes van SIN EXIF; PDF y demás, tal cual, siempre como adjunto y con nosniff.
func (s *Servidor) publicoArchivoDescargarHandler(w http.ResponseWriter, r *http.Request) {
	e := s.publicoEnlaceArchivos(w, r, compartir.RecursoCarpeta, compartir.RecursoFichero)
	if e == nil {
		return
	}
	if !e.PuedeDescargar() {
		http.Error(w, "este enlace solo permite ver, no descargar", http.StatusForbidden)
		return
	}
	if !s.permisoDescargaPublica(w, r) { // N-15: tope por IP de descargas
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	f, ok := s.publicoArchivoPermitido(r, e, id)
	if !ok {
		http.NotFound(w, r)
		return
	}
	nombre := nombreSeguro(f.Nombre)
	if nombre == "" {
		nombre = "archivo"
	}
	if archivos.EsImagenPrevisualizable(f.Mime) || f.Mime == "image/webp" || f.Mime == "image/heic" || f.Mime == "image/heif" || f.Mime == "image/avif" {
		// N-15: imagen limpia servida por caché + semáforo.
		s.servirLimpioCacheado(w, r, "img", f.Hash, f.Ruta, f.Mime, nombre, true)
		return
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Disposition", `attachment; filename="`+nombre+`"`)
	// PDF y cualquier otro: servir el original tal cual (no se recomprime ni se toca).
	fichero, err := os.Open(f.Ruta)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer fichero.Close()
	info, _ := fichero.Stat()
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeContent(w, r, nombre, info.ModTime(), fichero)
}

// publicoCarpetaZipHandler descarga una carpeta compartida (o una subcarpeta) en zip, si el
// enlace permite descargar. Las imágenes van SIN EXIF.
func (s *Servidor) publicoCarpetaZipHandler(w http.ResponseWriter, r *http.Request) {
	e := s.publicoEnlaceArchivos(w, r, compartir.RecursoCarpeta)
	if e == nil {
		return
	}
	if !e.PuedeDescargar() {
		http.Error(w, "este enlace solo permite ver, no descargar", http.StatusForbidden)
		return
	}
	if !s.permisoDescargaPublica(w, r) { // N-15: tope por IP
		return
	}
	// Un zip público limpia EXIF de muchas imágenes: ocupa un hueco del semáforo global para que
	// no se lancen varios a la vez y tumben la Pi.
	if !s.tomarSemLimpieza(r.Context()) {
		http.Error(w, "La nube está ocupada preparando descargas. Prueba dentro de unos segundos.", http.StatusTooManyRequests)
		return
	}
	defer s.soltarSemLimpieza()
	alm := s.almacenArchivos()
	carpetaID := e.RecursoID
	if v := r.PathValue("cid"); v != "" {
		carpetaID, _ = strconv.ParseInt(v, 10, 64)
	}
	dentro, err := alm.CarpetaDentroDe(r.Context(), e.UsuarioID, e.RecursoID, carpetaID)
	if err != nil || !dentro {
		http.NotFound(w, r)
		return
	}
	c, _ := alm.ObtenerCarpetaCualquiera(r.Context(), carpetaID)
	if c == nil { // N-14: carpeta en la papelera → no se sirve el zip
		http.NotFound(w, r)
		return
	}
	// comprobar también que la raíz compartida no esté en la papelera
	if raiz, _ := alm.ObtenerCarpetaCualquiera(r.Context(), e.RecursoID); raiz == nil {
		http.NotFound(w, r)
		return
	}
	nombre := e.Titulo
	if c != nil {
		nombre = c.Nombre
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Disposition", `attachment; filename="`+nombreSeguro(nombre)+`.zip"`)
	if err := alm.EscribirZipCarpeta(r.Context(), w, e.UsuarioID, carpetaID, true); err != nil {
		s.registro.Error("zip público de carpeta", "carpeta", carpetaID, "error", err)
	}
}

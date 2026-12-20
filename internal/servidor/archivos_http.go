// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Handlers de ARCHIVOS, CARPETAS y DOCUMENTOS (fase 4) para gente CON cuenta. Un gestor de
// archivos tipo «Mis archivos» de una nube: carpetas y subcarpetas (crear, renombrar, mover,
// borrar a la papelera), subir ficheros de cualquier tipo (arrastrar y soltar, varios a la vez,
// barra de progreso y subida REANUDABLE por trozos reutilizando el motor de la app), descargar un
// fichero o una carpeta entera en zip, y previsualizar PDF e imágenes en el navegador.
//
// SEGURIDAD: cada acción comprueba en el servidor que el recurso es del usuario (aislamiento), hay
// CSRF en todo lo que cambia estado, se respeta la CUOTA, y el contenido se sirve SIEMPRE con
// «X-Content-Type-Options: nosniff»; lo que no sea PDF o imagen se descarga (nunca se sirve en
// línea HTML/SVG subido). El servidor solo entrega bytes: no ejecuta nada de lo subido.
package servidor

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"hispanube/internal/archivos"
)

func (s *Servidor) almacenArchivos() archivos.Almacen {
	return archivos.Almacen{BD: s.bd, RutaArchivos: s.cfg.RutaArchivos}
}

// --- Página del gestor de archivos -----------------------------------------------------------

// ficheroVista adapta un archivo para la plantilla (icono y si se puede ver en línea).
type ficheroVista struct {
	archivos.Archivo
	Icono      string
	VerEnLinea bool
	TamanoTxt  string
}

func (s *Servidor) archivosPaginaHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	alm := s.almacenArchivos()
	carpetaID, _ := strconv.ParseInt(r.URL.Query().Get("c"), 10, 64)

	// Validar que la carpeta (si no es la raíz) es suya y está activa.
	var carpetaActualNombre string
	if carpetaID != 0 {
		c, err := alm.ObtenerCarpeta(r.Context(), carpetaID, u.ID)
		if err != nil {
			s.registro.Error("obtener carpeta", "error", err)
			http.Error(w, "error interno", http.StatusInternalServerError)
			return
		}
		if c == nil {
			http.NotFound(w, r)
			return
		}
		carpetaActualNombre = c.Nombre
	}

	subs, err := alm.SubcarpetasDe(r.Context(), u.ID, carpetaID)
	if err != nil {
		s.registro.Error("listar subcarpetas", "error", err)
		http.Error(w, "error interno", http.StatusInternalServerError)
		return
	}
	fichs, err := alm.ArchivosDeCarpeta(r.Context(), u.ID, carpetaID)
	if err != nil {
		s.registro.Error("listar archivos", "error", err)
		http.Error(w, "error interno", http.StatusInternalServerError)
		return
	}
	migas, _ := alm.Migas(r.Context(), u.ID, carpetaID)
	todas, _ := alm.TodasCarpetas(r.Context(), u.ID)

	var fv []ficheroVista
	for _, f := range fichs {
		fv = append(fv, ficheroVista{
			Archivo:    f,
			Icono:      archivos.IconoDe(f.Mime, f.Nombre),
			VerEnLinea: archivos.SePuedeVerEnLinea(f.Mime),
			TamanoTxt:  tamanoLegible(f.Tamano),
		})
	}

	s.render(w, r, "archivos.html", map[string]any{
		"Titulo":        "Mis archivos",
		"CarpetaID":     carpetaID,
		"CarpetaNombre": carpetaActualNombre,
		"Migas":         migas,
		"Subcarpetas":   subs,
		"Archivos":      fv,
		"TodasCarpetas": todas,
		"Aviso":         r.URL.Query().Get("msg"),
		"Error":         r.URL.Query().Get("err"),
	})
}

// volverAArchivos redirige al gestor en la carpeta indicada, con un mensaje o un error.
func (s *Servidor) volverAArchivos(w http.ResponseWriter, r *http.Request, carpetaID int64, msg, errMsg string) {
	destino := s.prefijo(r) + "/archivos"
	q := url.Values{}
	if carpetaID != 0 {
		q.Set("c", strconv.FormatInt(carpetaID, 10))
	}
	if errMsg != "" {
		q.Set("err", errMsg)
	} else if msg != "" {
		q.Set("msg", msg)
	}
	if len(q) > 0 {
		destino += "?" + q.Encode()
	}
	http.Redirect(w, r, destino, http.StatusSeeOther)
}

func carpetaDeForm(r *http.Request, campo string) int64 {
	id, _ := strconv.ParseInt(strings.TrimSpace(r.PostForm.Get(campo)), 10, 64)
	return id
}

// --- Carpetas: crear, renombrar, mover, borrar, restaurar, purgar ----------------------------

func (s *Servidor) archCrearCarpetaHandler(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	u := usuarioActual(r)
	padre := carpetaDeForm(r, "padre_id")
	nombre := r.PostForm.Get("nombre")
	if _, err := s.almacenArchivos().CrearCarpeta(r.Context(), u.ID, padre, nombre); err != nil {
		s.volverAArchivos(w, r, padre, "", err.Error())
		return
	}
	s.volverAArchivos(w, r, padre, "Carpeta creada.", "")
}

func (s *Servidor) archRenombrarCarpetaHandler(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	u := usuarioActual(r)
	id := idDeRuta(r)
	vuelta := carpetaDeForm(r, "volver_a")
	if err := s.almacenArchivos().RenombrarCarpeta(r.Context(), u.ID, id, r.PostForm.Get("nombre")); err != nil {
		s.volverAArchivos(w, r, vuelta, "", err.Error())
		return
	}
	s.volverAArchivos(w, r, vuelta, "Carpeta renombrada.", "")
}

func (s *Servidor) archMoverCarpetaHandler(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	u := usuarioActual(r)
	id := idDeRuta(r)
	destino := carpetaDeForm(r, "destino")
	vuelta := carpetaDeForm(r, "volver_a")
	if err := s.almacenArchivos().MoverCarpeta(r.Context(), u.ID, id, destino); err != nil {
		s.volverAArchivos(w, r, vuelta, "", err.Error())
		return
	}
	s.volverAArchivos(w, r, vuelta, "Carpeta movida.", "")
}

func (s *Servidor) archBorrarCarpetaHandler(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	u := usuarioActual(r)
	id := idDeRuta(r)
	vuelta := carpetaDeForm(r, "volver_a")
	if err := s.almacenArchivos().BorrarCarpeta(r.Context(), u.ID, id); err != nil {
		s.volverAArchivos(w, r, vuelta, "", err.Error())
		return
	}
	s.volverAArchivos(w, r, vuelta, "Carpeta enviada a la papelera.", "")
}

func (s *Servidor) archRestaurarCarpetaHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	if err := s.almacenArchivos().RestaurarCarpeta(r.Context(), u.ID, idDeRuta(r)); err != nil {
		s.volverAPapelera(w, r, err.Error())
		return
	}
	s.volverAPapelera(w, r, "")
}

func (s *Servidor) archPurgarCarpetaHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	if err := s.almacenArchivos().PurgarCarpeta(r.Context(), u.ID, idDeRuta(r)); err != nil {
		s.volverAPapelera(w, r, err.Error())
		return
	}
	s.volverAPapelera(w, r, "")
}

// --- Ficheros: renombrar, mover, borrar, restaurar, purgar -----------------------------------

func (s *Servidor) archRenombrarHandler(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	u := usuarioActual(r)
	vuelta := carpetaDeForm(r, "volver_a")
	if err := s.almacenArchivos().Renombrar(r.Context(), u.ID, idDeRuta(r), r.PostForm.Get("nombre")); err != nil {
		s.volverAArchivos(w, r, vuelta, "", err.Error())
		return
	}
	s.volverAArchivos(w, r, vuelta, "Fichero renombrado.", "")
}

func (s *Servidor) archMoverHandler(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	u := usuarioActual(r)
	destino := carpetaDeForm(r, "destino")
	vuelta := carpetaDeForm(r, "volver_a")
	if err := s.almacenArchivos().Mover(r.Context(), u.ID, idDeRuta(r), destino); err != nil {
		s.volverAArchivos(w, r, vuelta, "", err.Error())
		return
	}
	s.volverAArchivos(w, r, vuelta, "Fichero movido.", "")
}

func (s *Servidor) archBorrarHandler(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	u := usuarioActual(r)
	vuelta := carpetaDeForm(r, "volver_a")
	if err := s.almacenArchivos().Borrar(r.Context(), u.ID, idDeRuta(r)); err != nil {
		s.volverAArchivos(w, r, vuelta, "", err.Error())
		return
	}
	s.volverAArchivos(w, r, vuelta, "Fichero enviado a la papelera.", "")
}

func (s *Servidor) archRestaurarHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	if err := s.almacenArchivos().Restaurar(r.Context(), u.ID, idDeRuta(r)); err != nil {
		s.volverAPapelera(w, r, err.Error())
		return
	}
	s.volverAPapelera(w, r, "")
}

func (s *Servidor) archPurgarHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	if err := s.almacenArchivos().Purgar(r.Context(), u.ID, idDeRuta(r)); err != nil {
		s.volverAPapelera(w, r, err.Error())
		return
	}
	s.volverAPapelera(w, r, "")
}

// --- Papelera --------------------------------------------------------------------------------

func (s *Servidor) papeleraPaginaHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	alm := s.almacenArchivos()
	carpetas, err := alm.CarpetasEnPapelera(r.Context(), u.ID)
	if err != nil {
		http.Error(w, "error interno", http.StatusInternalServerError)
		return
	}
	fichs, err := alm.ArchivosEnPapelera(r.Context(), u.ID)
	if err != nil {
		http.Error(w, "error interno", http.StatusInternalServerError)
		return
	}
	var fv []ficheroVista
	for _, f := range fichs {
		fv = append(fv, ficheroVista{Archivo: f, Icono: archivos.IconoDe(f.Mime, f.Nombre), TamanoTxt: tamanoLegible(f.Tamano)})
	}
	s.render(w, r, "papelera.html", map[string]any{
		"Titulo":   "Papelera",
		"Carpetas": carpetas,
		"Archivos": fv,
		"Error":    r.URL.Query().Get("err"),
	})
}

func (s *Servidor) volverAPapelera(w http.ResponseWriter, r *http.Request, errMsg string) {
	destino := s.prefijo(r) + "/papelera"
	if errMsg != "" {
		destino += "?err=" + url.QueryEscape(errMsg)
	}
	http.Redirect(w, r, destino, http.StatusSeeOther)
}

func (s *Servidor) papeleraVaciarHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	alm := s.almacenArchivos()
	// Purga lo que quede en la papelera (carpetas «raíz» y ficheros sueltos; lo anidado cae con
	// su carpeta por la cascada).
	carpetas, _ := alm.CarpetasEnPapelera(r.Context(), u.ID)
	for _, c := range carpetas {
		_ = alm.PurgarCarpeta(r.Context(), u.ID, c.ID)
	}
	fichs, _ := alm.ArchivosEnPapelera(r.Context(), u.ID)
	for _, f := range fichs {
		_ = alm.Purgar(r.Context(), u.ID, f.ID)
	}
	s.volverAPapelera(w, r, "")
}

// --- Servir y descargar ----------------------------------------------------------------------

func (s *Servidor) archVerHandler(w http.ResponseWriter, r *http.Request) {
	s.servirArchivoPropio(w, r, false)
}

func (s *Servidor) archDescargarHandler(w http.ResponseWriter, r *http.Request) {
	s.servirArchivoPropio(w, r, true)
}

func (s *Servidor) servirArchivoPropio(w http.ResponseWriter, r *http.Request, descarga bool) {
	u := usuarioActual(r)
	f, err := s.almacenArchivos().Obtener(r.Context(), idDeRuta(r), u.ID)
	if err != nil || f == nil {
		http.NotFound(w, r)
		return
	}
	servirContenidoArchivo(w, r, f.Ruta, f.Nombre, f.Mime, descarga)
}

// archZipCarpetaHandler descarga una carpeta entera (o la raíz) del usuario como .zip al vuelo.
func (s *Servidor) archZipCarpetaHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	alm := s.almacenArchivos()
	id := idDeRuta(r)
	nombre := "Mis archivos"
	if id != 0 {
		c, err := alm.ObtenerCarpeta(r.Context(), id, u.ID)
		if err != nil || c == nil {
			http.NotFound(w, r)
			return
		}
		nombre = c.Nombre
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", `attachment; filename="`+nombreSeguro(nombre)+`.zip"`)
	if err := alm.EscribirZipCarpeta(r.Context(), w, u.ID, id, false); err != nil {
		s.registro.Error("zip de carpeta", "carpeta", id, "error", err)
		// Si ya empezó a escribir no se puede cambiar la respuesta; el registro basta.
		return
	}
}

// servirContenidoArchivo entrega el contenido de un fichero con cabeceras seguras. NUNCA sirve en
// línea nada que no sea PDF o imagen (lo demás, descarga): así un .html o .svg subido no se
// ejecuta. Siempre «nosniff».
func servirContenidoArchivo(w http.ResponseWriter, r *http.Request, ruta, nombre, mime string, descarga bool) {
	fichero, err := os.Open(ruta)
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
	w.Header().Set("X-Content-Type-Options", "nosniff")
	nombre = nombreSeguro(nombre)
	if nombre == "" {
		nombre = "archivo"
	}
	enLinea := !descarga && archivos.SePuedeVerEnLinea(mime)
	if enLinea {
		w.Header().Set("Content-Type", mime)
		w.Header().Set("Content-Disposition", `inline; filename="`+nombre+`"`)
	} else {
		// Forzar descarga para todo lo demás (incluye HTML, SVG y tipos desconocidos).
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", `attachment; filename="`+nombre+`"`)
	}
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeContent(w, r, nombre, info.ModTime(), fichero)
}

// --- Subida NO reanudable (respaldo sin JavaScript) ------------------------------------------

// archSubirMultipartHandler recibe uno o varios ficheros por un formulario multipart normal (para
// cuando no hay JavaScript). La subida reanudable por trozos va por la API de abajo.
func (s *Servidor) archSubirMultipartHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	alm := s.almacenArchivos()
	// Límite de memoria del parser; los ficheros grandes van a disco temporal del propio parser.
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		s.volverAArchivos(w, r, 0, "", "no se pudo recibir la subida")
		return
	}
	carpetaID := carpetaDeForm(r, "carpeta_id")
	if r.MultipartForm == nil || len(r.MultipartForm.File["fichero"]) == 0 {
		s.volverAArchivos(w, r, carpetaID, "", "no se recibió ningún fichero")
		return
	}
	dirTmp := filepath.Join(s.cfg.RutaDatos, "tmp")
	_ = os.MkdirAll(dirTmp, 0o750)
	var guardados, errores int
	for _, fh := range r.MultipartForm.File["fichero"] {
		if fh.Size > tamanoMaxFichero {
			errores++
			continue
		}
		src, err := fh.Open()
		if err != nil {
			errores++
			continue
		}
		tmp, err := os.CreateTemp(dirTmp, "arch-*")
		if err != nil {
			src.Close()
			errores++
			continue
		}
		rutaTmp := tmp.Name()
		n, cerr := io.Copy(tmp, io.LimitReader(src, tamanoMaxFichero+1))
		tmp.Close()
		src.Close()
		if cerr != nil || n > tamanoMaxFichero {
			os.Remove(rutaTmp)
			errores++
			continue
		}
		// Cuota: contar como nuevos solo si el contenido no estaba ya (dedupe por hash).
		nuevos := n
		if h := sha256DeFichero(rutaTmp); h != "" && alm.BlobExiste(r.Context(), u.ID, h) {
			nuevos = 0
		}
		if s.cuotaSupera(r.Context(), u, nuevos) {
			os.Remove(rutaTmp)
			s.volverAArchivos(w, r, carpetaID, "", "se ha alcanzado el límite de espacio de tu cuenta")
			return
		}
		_, err = alm.Ingerir(r.Context(), u.ID, carpetaID, filepath.Base(fh.Filename), rutaTmp, "")
		os.Remove(rutaTmp)
		if err != nil {
			s.registro.Error("ingerir archivo (multipart)", "error", err)
			errores++
			continue
		}
		guardados++
	}
	msg := itoa(guardados) + " fichero(s) subidos."
	if errores > 0 {
		msg += " " + itoa(errores) + " con error."
	}
	s.volverAArchivos(w, r, carpetaID, msg, "")
}

// --- Subida REANUDABLE por trozos (API, reutiliza el motor de la app) ------------------------

// apiArchSubidaIniciarHandler abre (o recupera) una subida reanudable por (usuario, hash). Si el
// usuario ya tiene ese contenido, crea la referencia al instante sin subir nada (dedupe).
func (s *Servidor) apiArchSubidaIniciarHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	var ent struct {
		Hash      string `json:"hash"`
		Nombre    string `json:"nombre"`
		Tamano    int64  `json:"tamano"`
		CarpetaID int64  `json:"carpeta_id"`
	}
	if !decodificarJSON(w, r, &ent, 8<<10) {
		return
	}
	ent.Hash = strings.TrimSpace(strings.ToLower(ent.Hash))
	ent.Nombre = filepath.Base(ent.Nombre)
	if !esHashHex64(ent.Hash) { // N-21: sha256 en hex, no solo 64 de largo
		escribirJSON(w, http.StatusBadRequest, map[string]string{"error": "hash no válido"})
		return
	}
	if ent.Tamano < 0 || ent.Tamano > tamanoMaxFichero {
		escribirJSON(w, http.StatusBadRequest, map[string]string{"error": "tamaño no válido o demasiado grande"})
		return
	}
	alm := s.almacenArchivos()

	// Dedupe: si el contenido ya está, crear la referencia y listo (no ocupa bytes nuevos).
	if id, hecho, err := alm.CrearReferenciaSiExiste(r.Context(), u.ID, ent.CarpetaID, ent.Nombre, ent.Hash); err != nil {
		escribirJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	} else if hecho {
		escribirJSON(w, http.StatusOK, map[string]any{"estado": "duplicado", "id": id})
		return
	}

	// Subida NUEVA: tope de subidas abiertas + cuota (que ya cuenta las subidas a medias). Al
	// reanudar la misma (mismo hash) no se vuelve a limitar ni a contar su tamaño (N-20).
	if existe, _ := s.almacenSubidas().PorHash(r.Context(), u.ID, ent.Hash); existe == nil {
		if !s.permiteNuevaSubida(w, r, u, ent.Tamano) {
			return
		}
	}

	// Las subidas de archivos (no fotos) no tienen procedencia de carrete: origen vacío.
	sub, err := s.almacenSubidas().Iniciar(r.Context(), u.ID, ent.Hash, ent.Nombre, ent.Tamano, 0, "")
	if err != nil {
		s.registro.Error("iniciar subida de archivo", "error", err)
		escribirJSON(w, http.StatusInternalServerError, map[string]string{"error": "no se pudo iniciar la subida"})
		return
	}
	escribirJSON(w, http.StatusOK, map[string]any{
		"estado": "continuar", "subida_id": sub.ID, "recibido": sub.Recibido, "tamano": sub.Tamano,
	})
}

func (s *Servidor) apiArchSubidaTrozoHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	alm := s.almacenSubidas()
	sub, err := alm.Obtener(r.Context(), r.PathValue("id"), u.ID)
	if err != nil {
		escribirJSON(w, http.StatusInternalServerError, map[string]string{"error": "error interno"})
		return
	}
	if sub == nil {
		escribirJSON(w, http.StatusNotFound, map[string]string{"error": "subida desconocida"})
		return
	}
	offset, _ := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 64)
	r.Body = http.MaxBytesReader(w, r.Body, topeTrozo)
	recibido, err := alm.EscribirTrozo(r.Context(), sub, offset, r.Body, sub.Tamano)
	if err != nil {
		// 409 con «recibido» para que el cliente reanude desde ahí.
		escribirJSON(w, http.StatusConflict, map[string]any{"error": "offset incorrecto o fallo", "recibido": recibido})
		return
	}
	escribirJSON(w, http.StatusOK, map[string]any{"recibido": recibido, "tamano": sub.Tamano})
}

func (s *Servidor) apiArchSubidaCompletarHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	alm := s.almacenSubidas()
	sub, err := alm.Obtener(r.Context(), r.PathValue("id"), u.ID)
	if err != nil {
		escribirJSON(w, http.StatusInternalServerError, map[string]string{"error": "error interno"})
		return
	}
	if sub == nil {
		escribirJSON(w, http.StatusNotFound, map[string]string{"error": "subida desconocida"})
		return
	}
	var ent struct {
		CarpetaID int64  `json:"carpeta_id"`
		Nombre    string `json:"nombre"`
	}
	_ = decodificarJSON(w, r, &ent, 8<<10)
	if err := alm.Verificar(sub); err != nil {
		s.registro.Info("verificación de subida de archivo fallida", "subida", sub.ID, "error", err)
		escribirJSON(w, http.StatusBadRequest, map[string]any{"error": "la subida no está completa o no coincide", "recibido": sub.Recibido})
		return
	}
	nombre := sub.Nombre
	if strings.TrimSpace(ent.Nombre) != "" {
		nombre = filepath.Base(ent.Nombre)
	}
	res, err := s.almacenArchivos().Ingerir(r.Context(), u.ID, ent.CarpetaID, nombre, sub.RutaTmp, "")
	if err != nil {
		s.registro.Error("ingerir archivo (trozos)", "error", err)
		escribirJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	alm.Cerrar(r.Context(), sub)
	escribirJSON(w, http.StatusOK, map[string]any{"estado": res.Estado, "id": res.ID})
}

// Nota: el botón «Compartir» de una carpeta o un fichero usa las MISMAS rutas /api/compartir/*
// que álbumes y fotos (con tipo 'carpeta' o 'fichero'); el motor de la fase 3 ya las reconoce, así
// que aquí no hace falta ningún handler nuevo.

// --- utilidades ------------------------------------------------------------------------------

func tamanoLegible(b int64) string {
	const u = 1024
	if b < u {
		return itoa(int(b)) + " B"
	}
	exp := 0
	val := float64(b)
	for val >= u && exp < 4 {
		val /= u
		exp++
	}
	sufijos := []string{"KB", "MB", "GB", "TB"}
	// Un decimal para que se lea bien.
	entero := int(val)
	dec := int((val-float64(entero))*10 + 0.5)
	if dec >= 10 {
		entero++
		dec = 0
	}
	return itoa(entero) + "," + itoa(dec) + " " + sufijos[exp-1]
}

// sha256DeFichero calcula el sha256 (hex) de un fichero (para el dedupe de la cuota en la subida
// por formulario). Devuelve "" si no se pudo leer.
func sha256DeFichero(ruta string) string {
	f, err := os.Open(ruta)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}

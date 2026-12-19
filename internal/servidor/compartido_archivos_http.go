// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Ver (y, con permiso de editar, añadir a) una CARPETA que otra persona de la nube me ha
// compartido (fase 4). El aislamiento se respeta SIEMPRE en el servidor:
//   - solo se entra a una carpeta (o descendiente) que me han compartido, o a un fichero que está
//     dentro de algo compartido conmigo (se comprueba en cada acción, no basta con ocultar),
//   - 'ver'  → navegar, previsualizar, descargar (fichero o carpeta en zip),
//   - 'editar' → además AÑADIR: subir ficheros y crear subcarpetas (pasan a ser del dueño, como
//     las fotos que se añaden a un álbum compartido). Borrar queda para el dueño.
//
// La gente con la que se comparte es de confianza (familia), así que —igual que en los álbumes
// compartidos— se sirve el original tal cual (con su EXIF); el borrado de EXIF es solo para los
// enlaces PÚBLICOS (gente sin cuenta).
package servidor

import (
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"

	"hispanube/internal/archivos"
	"hispanube/internal/compartir"
	"hispanube/internal/usuarios"
)

// carpetaCompartidaAcceso comprueba que el usuario tiene acceso (no como dueño) a una carpeta
// compartida y devuelve el id del DUEÑO y el permiso. Si no, responde 404 y ok=false.
func (s *Servidor) carpetaCompartidaAcceso(w http.ResponseWriter, r *http.Request, carpetaID int64) (owner int64, permiso string, ok bool) {
	u := usuarioActual(r)
	dueno, permiso, acc := compartir.PermisoSobreCarpeta(r.Context(), s.bd, u.ID, carpetaID)
	if !acc || dueno {
		// Si es suya, que use su gestor normal; si no tiene acceso, 404.
		http.NotFound(w, r)
		return 0, "", false
	}
	if err := s.bd.QueryRowContext(r.Context(),
		`SELECT usuario_id FROM carpetas WHERE id = ? AND borrado = 0`, carpetaID).Scan(&owner); err != nil {
		http.NotFound(w, r)
		return 0, "", false
	}
	return owner, permiso, true
}

func (s *Servidor) compartidoCarpetaPaginaHandler(w http.ResponseWriter, r *http.Request) {
	id := idDeRuta(r)
	owner, permiso, ok := s.carpetaCompartidaAcceso(w, r, id)
	if !ok {
		return
	}
	alm := s.almacenArchivos()
	c, _ := alm.ObtenerCarpetaCualquiera(r.Context(), id)
	if c == nil {
		http.NotFound(w, r)
		return
	}
	subs, _ := alm.SubcarpetasDe(r.Context(), owner, id)
	fichs, _ := alm.ArchivosDeCarpeta(r.Context(), owner, id)
	var fv []ficheroVista
	for _, f := range fichs {
		fv = append(fv, ficheroVista{
			Archivo:    f,
			Icono:      archivos.IconoDe(f.Mime, f.Nombre),
			VerEnLinea: archivos.SePuedeVerEnLinea(f.Mime),
			TamanoTxt:  tamanoLegible(f.Tamano),
		})
	}
	var duenoNombre string
	_ = s.bd.QueryRowContext(r.Context(), `SELECT usuario FROM usuarios WHERE id = ?`, owner).Scan(&duenoNombre)

	s.render(w, r, "compartido_carpeta.html", map[string]any{
		"Titulo":      c.Nombre,
		"CarpetaID":   id,
		"Nombre":      c.Nombre,
		"Dueno":       duenoNombre,
		"Migas":       s.migasCompartidas(r, id),
		"Subcarpetas": subs,
		"Archivos":    fv,
		"PuedeEditar": permiso == compartir.PermisoEditar,
		"Aviso":       r.URL.Query().Get("msg"),
		"Error":       r.URL.Query().Get("err"),
	})
}

// migasCompartidas construye las migas DENTRO de lo que me han compartido: sube por la cadena
// mientras el usuario siga teniendo acceso compartido (se detiene al salir del subárbol).
func (s *Servidor) migasCompartidas(r *http.Request, carpetaID int64) []archivos.Carpeta {
	u := usuarioActual(r)
	alm := s.almacenArchivos()
	var cadena []archivos.Carpeta
	visto := map[int64]bool{}
	id := carpetaID
	for id != 0 {
		if visto[id] {
			break
		}
		visto[id] = true
		if _, _, ok := compartir.PermisoSobreCarpeta(r.Context(), s.bd, u.ID, id); !ok {
			break
		}
		c, err := alm.ObtenerCarpetaCualquiera(r.Context(), id)
		if err != nil || c == nil {
			break
		}
		cadena = append([]archivos.Carpeta{*c}, cadena...)
		id = c.PadreID
	}
	return cadena
}

func (s *Servidor) compartidoCarpetaZipHandler(w http.ResponseWriter, r *http.Request) {
	id := idDeRuta(r)
	owner, _, ok := s.carpetaCompartidaAcceso(w, r, id)
	if !ok {
		return
	}
	alm := s.almacenArchivos()
	c, _ := alm.ObtenerCarpetaCualquiera(r.Context(), id)
	nombre := "carpeta"
	if c != nil {
		nombre = c.Nombre
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", `attachment; filename="`+nombreSeguro(nombre)+`.zip"`)
	if err := alm.EscribirZipCarpeta(r.Context(), w, owner, id, false); err != nil {
		s.registro.Error("zip de carpeta compartida", "carpeta", id, "error", err)
	}
}

func (s *Servidor) compartidoArchivoVerHandler(w http.ResponseWriter, r *http.Request) {
	s.servirArchivoCompartido(w, r, false)
}
func (s *Servidor) compartidoArchivoDescargarHandler(w http.ResponseWriter, r *http.Request) {
	s.servirArchivoCompartido(w, r, true)
}

func (s *Servidor) servirArchivoCompartido(w http.ResponseWriter, r *http.Request, descarga bool) {
	u := usuarioActual(r)
	id := idDeRuta(r)
	ok, _ := compartir.PuedeVerArchivoCompartido(r.Context(), s.bd, u.ID, id)
	if !ok {
		http.NotFound(w, r)
		return
	}
	f, _ := s.almacenArchivos().ObtenerCualquiera(r.Context(), id)
	if f == nil {
		http.NotFound(w, r)
		return
	}
	servirContenidoArchivo(w, r, f.Ruta, f.Nombre, f.Mime, descarga)
}

// --- Editar (añadir) en una carpeta compartida -----------------------------------------------

func (s *Servidor) volverACompartidoCarpeta(w http.ResponseWriter, r *http.Request, id int64, msg, errMsg string) {
	destino := s.prefijo(r) + "/compartido/carpeta/" + strconv.FormatInt(id, 10)
	q := url.Values{}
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

func (s *Servidor) compartidoCarpetaNuevaHandler(w http.ResponseWriter, r *http.Request) {
	id := idDeRuta(r)
	owner, permiso, ok := s.carpetaCompartidaAcceso(w, r, id)
	if !ok {
		return
	}
	if permiso != compartir.PermisoEditar {
		s.volverACompartidoCarpeta(w, r, id, "", "no tienes permiso para añadir aquí")
		return
	}
	_ = r.ParseForm()
	if _, err := s.almacenArchivos().CrearCarpeta(r.Context(), owner, id, r.PostForm.Get("nombre")); err != nil {
		s.volverACompartidoCarpeta(w, r, id, "", err.Error())
		return
	}
	s.volverACompartidoCarpeta(w, r, id, "Carpeta creada.", "")
}

func (s *Servidor) compartidoCarpetaSubirHandler(w http.ResponseWriter, r *http.Request) {
	id := idDeRuta(r)
	owner, permiso, ok := s.carpetaCompartidaAcceso(w, r, id)
	if !ok {
		return
	}
	if permiso != compartir.PermisoEditar {
		s.volverACompartidoCarpeta(w, r, id, "", "no tienes permiso para añadir aquí")
		return
	}
	ownerU, err := usuarios.ObtenerPorID(r.Context(), s.bd, owner)
	if err != nil || ownerU == nil {
		s.volverACompartidoCarpeta(w, r, id, "", "no se pudo subir")
		return
	}
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		s.volverACompartidoCarpeta(w, r, id, "", "no se pudo recibir la subida")
		return
	}
	if r.MultipartForm == nil || len(r.MultipartForm.File["fichero"]) == 0 {
		s.volverACompartidoCarpeta(w, r, id, "", "no se recibió ningún fichero")
		return
	}
	alm := s.almacenArchivos()
	dirTmp := filepath.Join(s.cfg.RutaDatos, "tmp")
	_ = os.MkdirAll(dirTmp, 0o750)
	var guardados int
	for _, fh := range r.MultipartForm.File["fichero"] {
		if fh.Size > tamanoMaxFichero {
			continue
		}
		src, err := fh.Open()
		if err != nil {
			continue
		}
		tmp, err := os.CreateTemp(dirTmp, "cshare-*")
		if err != nil {
			src.Close()
			continue
		}
		rutaTmp := tmp.Name()
		n, cerr := io.Copy(tmp, io.LimitReader(src, tamanoMaxFichero+1))
		tmp.Close()
		src.Close()
		if cerr != nil || n > tamanoMaxFichero {
			os.Remove(rutaTmp)
			continue
		}
		// Cuota del DUEÑO (el fichero pasa a su espacio).
		nuevos := fh.Size
		if h := sha256DeFichero(rutaTmp); h != "" && alm.BlobExiste(r.Context(), owner, h) {
			nuevos = 0
		}
		if s.cuotaSupera(r.Context(), ownerU, nuevos) {
			os.Remove(rutaTmp)
			s.volverACompartidoCarpeta(w, r, id, "", "el dueño de la carpeta no tiene espacio libre")
			return
		}
		if _, err := alm.Ingerir(r.Context(), owner, id, filepath.Base(fh.Filename), rutaTmp, ""); err != nil {
			os.Remove(rutaTmp)
			s.registro.Error("ingerir en carpeta compartida", "error", err)
			continue
		}
		os.Remove(rutaTmp)
		guardados++
	}
	s.volverACompartidoCarpeta(w, r, id, itoa(guardados)+" fichero(s) añadidos.", "")
}

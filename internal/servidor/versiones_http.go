// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Handlers de VERSIONES de ficheros (fase 5a): ver el histórico de un fichero, ver/descargar una
// versión anterior y restaurarla. Todo acotado al usuario (aislamiento).
package servidor

import (
	"net/http"
	"strconv"

	"hispanube/internal/archivos"
)

type versionVista struct {
	archivos.Version
	TamanoTxt string
	FechaTxt  string
}

func (s *Servidor) archVersionesPaginaHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	alm := s.almacenArchivos()
	f, err := alm.Obtener(r.Context(), idDeRuta(r), u.ID)
	if err != nil || f == nil {
		http.NotFound(w, r)
		return
	}
	vs, err := alm.Versiones(r.Context(), u.ID, f.ID)
	if err != nil {
		http.Error(w, "error interno", http.StatusInternalServerError)
		return
	}
	var vv []versionVista
	for _, v := range vs {
		vv = append(vv, versionVista{Version: v, TamanoTxt: tamanoLegible(v.Tamano), FechaTxt: fechaBonita(v.Creado)})
	}
	s.render(w, r, "versiones.html", map[string]any{
		"Titulo":    "Versiones de " + f.Nombre,
		"Archivo":   f,
		"TamanoTxt": tamanoLegible(f.Tamano),
		"Versiones": vv,
	})
}

func (s *Servidor) archVersionVerHandler(w http.ResponseWriter, r *http.Request) {
	s.servirVersion(w, r, false)
}

func (s *Servidor) archVersionDescargarHandler(w http.ResponseWriter, r *http.Request) {
	s.servirVersion(w, r, true)
}

func (s *Servidor) servirVersion(w http.ResponseWriter, r *http.Request, descarga bool) {
	u := usuarioActual(r)
	v, err := s.almacenArchivos().ObtenerVersion(r.Context(), u.ID, idDeRuta(r))
	if err != nil || v == nil {
		http.NotFound(w, r)
		return
	}
	servirContenidoArchivo(w, r, v.Ruta, v.Nombre, v.Mime, descarga)
}

func (s *Servidor) archVersionRestaurarHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	versionID := idDeRuta(r)
	v, err := s.almacenArchivos().ObtenerVersion(r.Context(), u.ID, versionID)
	if err != nil || v == nil {
		http.NotFound(w, r)
		return
	}
	archID := v.ArchivoID
	if err := s.almacenArchivos().RestaurarVersion(r.Context(), u.ID, versionID); err != nil {
		http.Redirect(w, r, s.prefijo(r)+"/archivos/"+strconv.FormatInt(archID, 10)+"/versiones?err="+urlMsg(err.Error()), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, s.prefijo(r)+"/archivos/"+strconv.FormatInt(archID, 10)+"/versiones?msg="+urlMsg("Versión restaurada."), http.StatusSeeOther)
}

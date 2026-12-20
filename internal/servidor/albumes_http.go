// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Handlers de álbumes: listar, crear, ver, añadir/quitar fotos y borrar.
package servidor

import (
	"encoding/json"
	"net/http"
	"strconv"

	"hispanube/internal/albumes"
)

func (s *Servidor) albumesPaginaHandler(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "albumes.html", map[string]any{"Titulo": "Mis álbumes"})
}

func (s *Servidor) apiListarAlbumesHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	lista, err := albumes.Listar(r.Context(), s.bd, u.ID)
	if err != nil {
		escribirJSON(w, http.StatusInternalServerError, map[string]string{"error": "no se pudieron leer los álbumes"})
		return
	}
	if lista == nil {
		lista = []albumes.Album{}
	}
	escribirJSON(w, http.StatusOK, map[string]any{"albumes": lista})
}

func (s *Servidor) apiCrearAlbumHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	nombre := ""
	if cuerpo := leerJSON(r); cuerpo != nil {
		nombre, _ = cuerpo["nombre"].(string)
	}
	id, err := albumes.Crear(r.Context(), s.bd, u.ID, nombre)
	if err != nil {
		escribirJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	escribirJSON(w, http.StatusOK, map[string]any{"id": id})
}

func (s *Servidor) albumPaginaHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	id := idDeRuta(r)
	a, err := albumes.Obtener(r.Context(), s.bd, id, u.ID)
	if err != nil || a == nil {
		http.NotFound(w, r)
		return
	}
	s.render(w, r, "album.html", map[string]any{
		"Titulo":  a.Nombre,
		"AlbumID": a.ID,
		"Nombre":  a.Nombre,
	})
}

func (s *Servidor) apiAnadirAlbumHandler(w http.ResponseWriter, r *http.Request) {
	s.apiAlbumFotos(w, r, true)
}

func (s *Servidor) apiQuitarAlbumHandler(w http.ResponseWriter, r *http.Request) {
	s.apiAlbumFotos(w, r, false)
}

func (s *Servidor) apiAlbumFotos(w http.ResponseWriter, r *http.Request, anadir bool) {
	u := usuarioActual(r)
	albumID, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	cuerpo := leerJSON(r)
	ids := idsDeJSON(cuerpo)
	if len(ids) == 0 {
		escribirJSON(w, http.StatusBadRequest, map[string]string{"error": "no se indicaron fotos"})
		return
	}
	if anadir {
		n, err := albumes.Anadir(r.Context(), s.bd, albumID, u.ID, ids)
		if err != nil {
			escribirJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		escribirJSON(w, http.StatusOK, map[string]any{"anadidas": n})
		return
	}
	if err := albumes.Quitar(r.Context(), s.bd, albumID, u.ID, ids); err != nil {
		escribirJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	escribirJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Servidor) apiBorrarAlbumHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	albumID, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err := albumes.Borrar(r.Context(), s.bd, albumID, u.ID); err != nil {
		escribirJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	escribirJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// apiFotosDeAlbum (usado por la página del álbum para traer sus fotos).
func (s *Servidor) apiFotosDeAlbumHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	albumID, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	// N-23: si el álbum no es del usuario (o no existe), 404 uniforme, como el resto de endpoints
	// de álbum; no responder 200 {"fotos":[]} (que mezcla «ajeno» con «vacío»). albumes.Obtener
	// filtra por usuario_id, así que devuelve nil tanto si no existe como si no es suyo.
	if a, err := albumes.Obtener(r.Context(), s.bd, albumID, u.ID); err != nil || a == nil {
		escribirJSON(w, http.StatusNotFound, map[string]string{"error": "no encontrado"})
		return
	}
	lista, err := albumes.FotosDe(r.Context(), s.bd, albumID, u.ID)
	if err != nil {
		escribirJSON(w, http.StatusInternalServerError, map[string]string{"error": "no se pudo leer el álbum"})
		return
	}
	if lista == nil {
		lista = []albumes.FotoEnAlbum{}
	}
	escribirJSON(w, http.StatusOK, map[string]any{"fotos": lista})
}

// --- utilidades JSON -------------------------------------------------------------------------

func leerJSON(r *http.Request) map[string]any {
	defer r.Body.Close()
	var m map[string]any
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	if err := dec.Decode(&m); err != nil {
		return nil
	}
	return m
}

func idsDeJSON(cuerpo map[string]any) []int64 {
	if cuerpo == nil {
		return nil
	}
	bruto, ok := cuerpo["fotos"].([]any)
	if !ok {
		return nil
	}
	var ids []int64
	for _, v := range bruto {
		switch n := v.(type) {
		case float64:
			ids = append(ids, int64(n))
		case string:
			if x, err := strconv.ParseInt(n, 10, 64); err == nil {
				ids = append(ids, x)
			}
		}
	}
	return ids
}

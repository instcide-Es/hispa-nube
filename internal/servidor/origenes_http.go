// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Handlers de la organización por PROCEDENCIA: las colecciones vivas por origen (Cámara, WhatsApp,
// Capturas, Descargas, Telegram, Importadas…). No hay tablas que mantener: todo se calcula en vivo
// con un GROUP BY, así cada colección se rellena y se actualiza sola según entran fotos nuevas.
// Al entrar en una colección se reutiliza la MISMA línea de tiempo (con su visor y su cuadrícula),
// filtrada por ese origen.
package servidor

import (
	"net/http"
	"strconv"
	"strings"

	"hispanube/internal/fotos"
)

// origenesPaginaHandler pinta la vista «Por origen»: las colecciones con su portada y recuento.
func (s *Servidor) origenesPaginaHandler(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "origenes.html", map[string]any{"Titulo": "Por origen"})
}

// apiOrigenesHandler devuelve en JSON las colecciones por origen del usuario (consulta en vivo).
func (s *Servidor) apiOrigenesHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	lista, err := fotos.Origenes(r.Context(), s.bd, u.ID)
	if err != nil {
		s.registro.Error("al leer las colecciones por origen", "error", err)
		escribirJSON(w, http.StatusInternalServerError, map[string]string{"error": "no se pudieron leer"})
		return
	}
	if lista == nil {
		lista = []fotos.Coleccion{}
	}
	escribirJSON(w, http.StatusOK, map[string]any{"colecciones": lista})
}

// origenPaginaHandler pinta una colección concreta (su línea de tiempo filtrada por origen). El
// origen llega por el parámetro ?o= para admitir cualquier nombre (con espacios, acentos…).
func (s *Servidor) origenPaginaHandler(w http.ResponseWriter, r *http.Request) {
	origen := strings.TrimSpace(r.URL.Query().Get("o"))
	if origen == "" {
		http.Redirect(w, r, s.prefijo(r)+"/origenes", http.StatusSeeOther)
		return
	}
	s.render(w, r, "origen.html", map[string]any{
		"Titulo": origen,
		"Origen": origen,
	})
}

// apiFotosIDsHandler devuelve TODOS los id de los medios activos del usuario (opcionalmente de un
// origen) para que «Seleccionar todo» de la web pueda marcar una colección entera o toda la
// galería de una vez, sin ir foto a foto ni esperar al scroll.
func (s *Servidor) apiFotosIDsHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	origen := strings.TrimSpace(r.URL.Query().Get("origen"))
	tope, _ := strconv.Atoi(r.URL.Query().Get("tope"))
	ids, err := fotos.IDsActivos(r.Context(), s.bd, u.ID, origen, tope)
	if err != nil {
		s.registro.Error("al leer los ids para seleccionar todo", "error", err)
		escribirJSON(w, http.StatusInternalServerError, map[string]string{"error": "no se pudieron leer"})
		return
	}
	escribirJSON(w, http.StatusOK, map[string]any{"ids": ids})
}

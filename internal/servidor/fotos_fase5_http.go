// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Handlers de la fase 5a de fotos: PAPELERA de fotos, FAVORITOS, BUSCAR, RECUERDOS, «puede que
// REPETIDAS» y AVISOS. Páginas en español, botones grandes, pensadas para gente mayor.
package servidor

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"hispanube/internal/ajustes"
	"hispanube/internal/archivos"
	"hispanube/internal/avisos"
	"hispanube/internal/fotos"
)

// contextoFondo da un contexto independiente de la petición, para recalcular avisos en segundo
// plano sin que se cancele al terminar la respuesta.
func contextoFondo() context.Context { return context.Background() }

// esFetch distingue una llamada desde JavaScript (manda el token CSRF por cabecera) de un envío de
// formulario normal (lo manda en un campo). Sirve para responder JSON o redirigir según el caso.
func esFetch(r *http.Request) bool {
	return r.Header.Get("X-CSRF-Token") != ""
}

// --- Borrar / restaurar / purgar / favorito una foto -----------------------------------------

// apiFotosBorrarHandler envía a la papelera una LISTA de fotos de una sola vez (borrado en bloque
// de una selección: un día, una colección por origen o un rango). Es el MISMO borrado blando que
// el individual (borrado = 1); nada se destruye y todo se recupera desde la papelera. Una sola
// petición en vez de mil, acotada al usuario.
func (s *Servidor) apiFotosBorrarHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	ids := idsDeJSON(leerJSON(r))
	if len(ids) == 0 {
		escribirJSON(w, http.StatusBadRequest, map[string]string{"error": "no se indicaron fotos"})
		return
	}
	n, err := fotos.BorrarVarios(r.Context(), s.bd, ids, u.ID)
	if err != nil {
		s.registro.Error("borrado en bloque de fotos", "error", err)
		escribirJSON(w, http.StatusInternalServerError, map[string]string{"error": "no se pudieron borrar"})
		return
	}
	go s.recalcularAvisos(contextoFondo(), u)
	escribirJSON(w, http.StatusOK, map[string]any{"borradas": n})
}

func (s *Servidor) fotoBorrarHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	if err := fotos.Borrar(r.Context(), s.bd, idDeRuta(r), u.ID); err != nil {
		if esFetch(r) {
			escribirJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		} else {
			http.Error(w, err.Error(), http.StatusBadRequest)
		}
		return
	}
	go s.recalcularAvisos(contextoFondo(), u)
	if esFetch(r) {
		escribirJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	http.Redirect(w, r, s.prefijo(r)+"/fotos", http.StatusSeeOther)
}

func (s *Servidor) fotoRestaurarHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	_ = fotos.Restaurar(r.Context(), s.bd, idDeRuta(r), u.ID)
	go s.recalcularAvisos(contextoFondo(), u)
	http.Redirect(w, r, s.prefijo(r)+"/papelera-fotos", http.StatusSeeOther)
}

func (s *Servidor) fotoPurgarHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	hash, ruta, err := fotos.Purgar(r.Context(), s.bd, idDeRuta(r), u.ID)
	if err == nil {
		s.borrarOriginalYMiniaturas(hash, ruta)
	}
	http.Redirect(w, r, s.prefijo(r)+"/papelera-fotos", http.StatusSeeOther)
}

func (s *Servidor) fotoFavoritoHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	nuevo, err := fotos.AlternarFavorito(r.Context(), s.bd, idDeRuta(r), u.ID)
	if err != nil {
		if esFetch(r) {
			escribirJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		} else {
			http.Error(w, err.Error(), http.StatusBadRequest)
		}
		return
	}
	if esFetch(r) {
		escribirJSON(w, http.StatusOK, map[string]any{"favorito": nuevo})
		return
	}
	volver := r.PostFormValue("volver")
	if volver == "" {
		volver = s.prefijo(r) + "/favoritos"
	}
	http.Redirect(w, r, volver, http.StatusSeeOther)
}

// --- Papelera de fotos -----------------------------------------------------------------------

// papeleraFotoVista es una foto de la papelera lista para pintar: su fecha (la de la foto) y
// cuántos días le quedan antes de que la auto-purga (BarrerPapelera) la borre del todo.
type papeleraFotoVista struct {
	ID             int64
	Tipo           string
	Tomada         time.Time
	DiasRestantes  int
	SinAutoborrado bool // true si la nube no vacía la papelera sola (ajuste a 0)
}

// papeleraPorPagina: cuántas fotos se enseñan por página. Carlos tiene ~528 en la papelera y antes
// iban TODAS en una sola página; se parte en trozos cómodos (mejora 4).
const papeleraPorPagina = 60

func (s *Servidor) papeleraFotosPaginaHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	lista, err := fotos.FotosEnPapelera(r.Context(), s.bd, u.ID)
	if err != nil {
		http.Error(w, "error interno", http.StatusInternalServerError)
		return
	}
	dias := ajustes.Entero(r.Context(), s.bd, ajustes.PapeleraDias, 30)

	total := len(lista)
	paginas := (total + papeleraPorPagina - 1) / papeleraPorPagina
	if paginas < 1 {
		paginas = 1
	}
	pag, _ := strconv.Atoi(r.URL.Query().Get("p"))
	if pag < 1 {
		pag = 1
	}
	if pag > paginas {
		pag = paginas
	}
	inicio := (pag - 1) * papeleraPorPagina
	fin := inicio + papeleraPorPagina
	if fin > total {
		fin = total
	}

	ahora := time.Now()
	var vista []papeleraFotoVista
	for _, f := range lista[inicio:fin] {
		v := papeleraFotoVista{ID: f.ID, Tipo: f.Tipo, Tomada: f.Tomada}
		if dias <= 0 {
			v.SinAutoborrado = true
		} else {
			// Días que le quedan = días de retención − días que ya lleva en la papelera (nunca < 0).
			transcurridos := int(ahora.Sub(f.BorradoEn).Hours() / 24)
			restan := dias - transcurridos
			if restan < 0 {
				restan = 0
			}
			v.DiasRestantes = restan
		}
		vista = append(vista, v)
	}

	s.render(w, r, "papelera_fotos.html", map[string]any{
		"Titulo":  "Papelera de fotos",
		"Fotos":   vista,
		"Total":   total,
		"Dias":    dias,
		"Pagina":  pag,
		"Paginas": paginas,
		"PagAnt":  pag - 1,
		"PagSig":  pag + 1,
		"HayAnt":  pag > 1,
		"HaySig":  pag < paginas,
	})
}

// papeleraFotosRestaurarTodasHandler devuelve a la galería todo lo que hay en la papelera de fotos.
func (s *Servidor) papeleraFotosRestaurarTodasHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	if _, err := fotos.RestaurarTodas(r.Context(), s.bd, u.ID); err != nil {
		s.registro.Error("restaurar toda la papelera de fotos", "error", err)
	}
	go s.recalcularAvisos(contextoFondo(), u)
	http.Redirect(w, r, s.prefijo(r)+"/papelera-fotos", http.StatusSeeOther)
}

func (s *Servidor) papeleraFotosVaciarHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	lista, _ := fotos.FotosEnPapelera(r.Context(), s.bd, u.ID)
	for _, f := range lista {
		hash, ruta, err := fotos.Purgar(r.Context(), s.bd, f.ID, u.ID)
		if err == nil {
			s.borrarOriginalYMiniaturas(hash, ruta)
		}
	}
	http.Redirect(w, r, s.prefijo(r)+"/papelera-fotos", http.StatusSeeOther)
}

// --- Favoritos -------------------------------------------------------------------------------

func (s *Servidor) favoritosPaginaHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	fs, err := fotos.Favoritas(r.Context(), s.bd, u.ID)
	if err != nil {
		http.Error(w, "error interno", http.StatusInternalServerError)
		return
	}
	fichs, _ := s.almacenArchivos().Favoritos(r.Context(), u.ID)
	var fv []ficheroVista
	for _, f := range fichs {
		fv = append(fv, ficheroVista{
			Archivo:    f,
			Icono:      archivos.IconoDe(f.Mime, f.Nombre),
			VerEnLinea: archivos.SePuedeVerEnLinea(f.Mime),
			TamanoTxt:  tamanoLegible(f.Tamano),
		})
	}
	s.render(w, r, "favoritos.html", map[string]any{
		"Titulo":   "Favoritos",
		"Fotos":    fs,
		"Archivos": fv,
		"VolverA":  s.prefijo(r) + "/favoritos",
	})
}

// archFavoritoHandler marca/desmarca un fichero como favorito (desde la lista de archivos o de
// favoritos). Vuelve a la página de donde se pulsó.
func (s *Servidor) archFavoritoHandler(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	u := usuarioActual(r)
	_, err := s.almacenArchivos().AlternarFavorito(r.Context(), u.ID, idDeRuta(r))
	if err != nil && esFetch(r) {
		escribirJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if esFetch(r) {
		escribirJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	volver := r.PostForm.Get("volver")
	if volver == "" {
		volver = s.prefijo(r) + "/archivos"
	}
	http.Redirect(w, r, volver, http.StatusSeeOther)
}

// --- Buscar ----------------------------------------------------------------------------------

func (s *Servidor) buscarPaginaHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	tipo := r.URL.Query().Get("tipo") // "", "fotos", "archivos"
	desde := fechaDeTexto(r.URL.Query().Get("desde"))
	hasta := fechaDeTexto(r.URL.Query().Get("hasta"))
	if !hasta.IsZero() {
		hasta = hasta.Add(24*time.Hour - time.Second) // incluir todo el día
	}

	datos := map[string]any{
		"Titulo":   "Buscar",
		"Q":        q,
		"Tipo":     tipo,
		"DesdeTxt": r.URL.Query().Get("desde"),
		"HastaTxt": r.URL.Query().Get("hasta"),
		"Buscado":  q != "" || !desde.IsZero() || !hasta.IsZero(),
	}

	if q != "" || !desde.IsZero() || !hasta.IsZero() {
		if tipo != "archivos" {
			ff, _ := fotos.Buscar(r.Context(), s.bd, u.ID, q, desde, hasta, 0, 500)
			datos["Fotos"] = ff
		}
		if tipo != "fotos" && q != "" {
			fichs, _ := s.almacenArchivos().Buscar(r.Context(), u.ID, q, 500)
			var fv []ficheroVista
			for _, f := range fichs {
				fv = append(fv, ficheroVista{Archivo: f, Icono: archivos.IconoDe(f.Mime, f.Nombre), VerEnLinea: archivos.SePuedeVerEnLinea(f.Mime), TamanoTxt: tamanoLegible(f.Tamano)})
			}
			datos["Archivos"] = fv
			carps, _ := s.almacenArchivos().BuscarCarpetas(r.Context(), u.ID, q, 500)
			datos["Carpetas"] = carps
		}
	}
	s.render(w, r, "buscar.html", datos)
}

// --- Recuerdos -------------------------------------------------------------------------------

func (s *Servidor) recuerdosPaginaHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	recs, err := fotos.Recuerdos(r.Context(), s.bd, u.ID, time.Now())
	if err != nil {
		http.Error(w, "error interno", http.StatusInternalServerError)
		return
	}
	s.render(w, r, "recuerdos.html", map[string]any{
		"Titulo":    "Recuerdos",
		"Recuerdos": recs,
		"Hoy":       fechaHoyBonita(),
	})
}

// --- «Puede que repetidas» -------------------------------------------------------------------

func (s *Servidor) repetidasPaginaHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	grupos, err := fotos.Repetidas(r.Context(), s.bd, u.ID)
	if err != nil {
		http.Error(w, "error interno", http.StatusInternalServerError)
		return
	}
	s.render(w, r, "repetidas.html", map[string]any{
		"Titulo": "Puede que repetidas",
		"Grupos": grupos,
		"Aviso":  r.URL.Query().Get("msg"),
	})
}

func (s *Servidor) repetidasBorrarHandler(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	u := usuarioActual(r)
	n := 0
	for _, v := range r.PostForm["borrar"] {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			continue
		}
		if fotos.Borrar(r.Context(), s.bd, id, u.ID) == nil {
			n++
		}
	}
	go s.recalcularAvisos(contextoFondo(), u)
	msg := "No se envió ninguna a la papelera."
	if n > 0 {
		msg = itoa(n) + " enviada(s) a la papelera. Puedes recuperarlas desde la papelera de fotos."
	}
	http.Redirect(w, r, s.prefijo(r)+"/repetidas?msg="+url.QueryEscape(msg), http.StatusSeeOther)
}

// --- Avisos ----------------------------------------------------------------------------------

func (s *Servidor) avisosPaginaHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	lista, _ := avisos.Listar(r.Context(), s.bd, u.ID)
	avisos.MarcarLeidos(r.Context(), s.bd, u.ID)
	s.render(w, r, "avisos.html", map[string]any{
		"Titulo":      "Avisos",
		"ListaAvisos": lista,
	})
}

// --- utilidades ------------------------------------------------------------------------------

func fechaDeTexto(s string) time.Time {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}
	}
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return time.Time{}
	}
	return t
}

func fechaHoyBonita() string {
	t := time.Now()
	meses := []string{"", "enero", "febrero", "marzo", "abril", "mayo", "junio",
		"julio", "agosto", "septiembre", "octubre", "noviembre", "diciembre"}
	return itoa(t.Day()) + " de " + meses[int(t.Month())]
}

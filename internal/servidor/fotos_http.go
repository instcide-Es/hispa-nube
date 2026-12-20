// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Handlers de fotos: línea de tiempo, subida, miniaturas, original y descarga.
package servidor

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"hispanube/internal/cola"
	"hispanube/internal/fotos"
	"hispanube/internal/medios"
	"hispanube/internal/sesiones"
)

// tamañoMaxFichero: tope por fichero subido (coincide con el client_max_body_size de nginx).
const tamanoMaxFichero = 2 << 30 // 2 GiB

// fotosPaginaHandler pinta la página de la línea de tiempo (el contenido lo trae el JS por páginas).
func (s *Servidor) fotosPaginaHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	n, _ := fotos.Contar(r.Context(), s.bd, u.ID)
	datos := map[string]any{
		"Titulo":   "Mis fotos",
		"NumFotos": n,
	}
	// Recién llegado desde la app: se dice UNA vez con qué cuenta se ha entrado (W-2), para que
	// nadie acabe mirando —o subiendo fotos a— la cuenta de otra persona sin darse cuenta.
	if sesiones.TomarSaludo(r.Context(), s.bd, s.cookieSesionActual(r)) {
		datos["SaludoApp"] = u.Nombre
		w.Header().Set("Cache-Control", "no-store")
	}
	s.render(w, r, "fotos.html", datos)
}

// apiFotosHandler devuelve una página de la línea de tiempo en JSON (keyset por cursor).
func (s *Servidor) apiFotosHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	cursor := r.URL.Query().Get("cursor")
	limite, _ := strconv.Atoi(r.URL.Query().Get("limite"))
	origen := strings.TrimSpace(r.URL.Query().Get("origen")) // vacío = toda la galería
	pagina, err := fotos.Linea(r.Context(), s.bd, u.ID, cursor, limite, origen)
	if err != nil {
		s.registro.Error("al leer la línea de tiempo", "error", err)
		escribirJSON(w, http.StatusInternalServerError, map[string]string{"error": "no se pudo leer"})
		return
	}
	escribirJSON(w, http.StatusOK, pagina)
}

func (s *Servidor) subirPaginaHandler(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "subir.html", map[string]any{
		"Titulo":   "Subir fotos",
		"Formatos": strings.Join(acceptFormatos(), ","),
	})
}

// resultadoSubida es lo que se devuelve por cada fichero subido.
type resultadoSubida struct {
	Nombre string `json:"nombre"`
	Estado string `json:"estado"` // guardada|duplicada|error
	ID     int64  `json:"id,omitempty"`
	Error  string `json:"error,omitempty"`
}

// apiSubirHandler recibe UN fichero por petición (la web manda uno por uno para ver el progreso),
// junto a un campo opcional «lastmod» (fecha de modificación en el móvil) como fecha de respaldo.
func (s *Servidor) apiSubirHandler(w http.ResponseWriter, r *http.Request) {
	mr, err := r.MultipartReader()
	if err != nil {
		escribirJSON(w, http.StatusBadRequest, map[string]string{"error": "esperaba un envío multipart"})
		return
	}

	var fechaRespaldo time.Time
	var resultados []resultadoSubida

	for {
		parte, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			break
		}
		switch parte.FormName() {
		case "lastmod":
			b, _ := io.ReadAll(io.LimitReader(parte, 32))
			if ms, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64); err == nil && ms > 0 {
				fechaRespaldo = time.UnixMilli(ms)
			}
		case "fichero":
			nombre := filepath.Base(parte.FileName())
			res := s.ingerirParte(r, parte, nombre, fechaRespaldo)
			resultados = append(resultados, res)
		default:
			_, _ = io.Copy(io.Discard, parte)
		}
	}

	if len(resultados) == 0 {
		escribirJSON(w, http.StatusBadRequest, map[string]string{"error": "no se recibió ningún fichero"})
		return
	}
	// Avisar a la cola de que hay miniaturas nuevas que hacer.
	s.cola.Despertar()
	escribirJSON(w, http.StatusOK, map[string]any{"resultados": resultados})
}

// ingerirParte vuelca el fichero subido a un temporal (en el NVMe) y lo ingiere. Valida la
// extensión antes de nada y limita el tamaño por fichero.
func (s *Servidor) ingerirParte(r *http.Request, parte io.Reader, nombre string, fechaRespaldo time.Time) resultadoSubida {
	u := usuarioActual(r)
	res := resultadoSubida{Nombre: nombre}

	if _, _, ok := medios.Reconocer(nombre); !ok {
		res.Estado, res.Error = "error", "formato no admitido"
		return res
	}

	dirTmp := filepath.Join(s.cfg.RutaDatos, "tmp")
	if err := os.MkdirAll(dirTmp, 0o750); err != nil {
		res.Estado, res.Error = "error", "no se pudo preparar el almacén"
		s.registro.Error("crear dir temporal", "error", err)
		return res
	}
	tmp, err := os.CreateTemp(dirTmp, "subida-*")
	if err != nil {
		res.Estado, res.Error = "error", "no se pudo preparar el almacén"
		return res
	}
	rutaTmp := tmp.Name()
	defer os.Remove(rutaTmp) // si la ingesta lo mueve, Remove no encontrará nada (ok)

	limitado := io.LimitReader(parte, tamanoMaxFichero+1)
	n, err := io.Copy(tmp, limitado)
	tmp.Close()
	if err != nil {
		res.Estado, res.Error = "error", "fallo al recibir el fichero"
		return res
	}
	if n > tamanoMaxFichero {
		res.Estado, res.Error = "error", "el fichero es demasiado grande"
		return res
	}

	// Cuota de espacio: que nadie llene el disco.
	if s.cuotaSupera(r.Context(), u, n) {
		res.Estado, res.Error = "error", "se ha alcanzado el límite de espacio de tu cuenta"
		return res
	}

	// Lo que se sube a mano por la web forma su propia colección «Subida web» (no vino de la app
	// con una carpeta de origen ni es un original importado de Nextcloud).
	r2, err := s.ingesta.Ingerir(r.Context(), u.ID, u.Usuario, rutaTmp, nombre, fechaRespaldo, "Subida web")
	if err != nil {
		res.Estado, res.Error = "error", "no se pudo guardar"
		s.registro.Error("ingesta", "nombre", nombre, "error", err)
		return res
	}
	res.Estado = r2.Estado
	res.ID = r2.ID
	return res
}

// miniaturaHandler sirve una miniatura (rejilla o grande) de una foto del usuario.
func (s *Servidor) miniaturaHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	id := idDeRuta(r)
	f, err := fotos.Obtener(r.Context(), s.bd, id, u.ID)
	if err != nil || f == nil {
		http.NotFound(w, r)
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
	w.Header().Set("Cache-Control", "private, max-age=86400")
	http.ServeContent(w, r, "", info.ModTime(), fichero)
}

// miniaturaProvisional dibuja un recuadro gris mientras la miniatura aún se está generando
// (o si dio error). Así la cuadrícula no se ve rota.
func (s *Servidor) miniaturaProvisional(w http.ResponseWriter, f *fotos.Foto) {
	w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	icono := "⏳"
	texto := "preparando…"
	if f.MiniEstado == "error" {
		icono, texto = "⚠", "no se pudo"
	}
	fmt.Fprintf(w, `<svg xmlns="http://www.w3.org/2000/svg" width="400" height="400" viewBox="0 0 400 400">`+
		`<rect width="400" height="400" fill="#1d2d44"/>`+
		`<text x="200" y="185" font-size="70" text-anchor="middle" dominant-baseline="middle">%s</text>`+
		`<text x="200" y="250" font-size="26" fill="#9fb3cc" font-family="sans-serif" text-anchor="middle">%s</text>`+
		`</svg>`, icono, texto)
}

// originalHandler sirve el original para verlo (en línea).
func (s *Servidor) originalHandler(w http.ResponseWriter, r *http.Request) {
	s.servirOriginal(w, r, false)
}

// descargarHandler sirve el original como descarga (con su nombre).
func (s *Servidor) descargarHandler(w http.ResponseWriter, r *http.Request) {
	s.servirOriginal(w, r, true)
}

func (s *Servidor) servirOriginal(w http.ResponseWriter, r *http.Request, descarga bool) {
	u := usuarioActual(r)
	id := idDeRuta(r)
	f, err := fotos.Obtener(r.Context(), s.bd, id, u.ID)
	if err != nil || f == nil {
		http.NotFound(w, r)
		return
	}
	fichero, err := os.Open(f.Ruta)
	if err != nil {
		s.registro.Error("no se pudo abrir el original", "foto", id, "error", err)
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
	w.Header().Set("Cache-Control", "private, max-age=86400")
	http.ServeContent(w, r, nombre, info.ModTime(), fichero)
}

// fotoPaginaHandler: página simple de una foto (respaldo sin JavaScript; la vista normal es el visor).
func (s *Servidor) fotoPaginaHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	id := idDeRuta(r)
	f, err := fotos.Obtener(r.Context(), s.bd, id, u.ID)
	if err != nil || f == nil {
		http.NotFound(w, r)
		return
	}
	s.render(w, r, "foto.html", map[string]any{
		"Titulo": "Foto",
		"ID":     f.ID,
		"Tipo":   f.Tipo,
		"Nombre": f.NombreOriginal,
		"Tomada": fechaBonita(f.Tomada),
	})
}

// --- utilidades ------------------------------------------------------------------------------

func idDeRuta(r *http.Request) int64 {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id
}

func acceptFormatos() []string {
	// Para el atributo accept del input (tipos MIME amplios + extensiones).
	return []string{"image/*", "video/mp4", "video/quicktime", ".heic", ".heif", ".avif"}
}

func nombreSeguro(n string) string {
	n = strings.ReplaceAll(n, `"`, "")
	n = strings.ReplaceAll(n, "\n", "")
	n = strings.ReplaceAll(n, "\r", "")
	return n
}

func fechaBonita(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	meses := []string{"", "enero", "febrero", "marzo", "abril", "mayo", "junio",
		"julio", "agosto", "septiembre", "octubre", "noviembre", "diciembre"}
	return fmt.Sprintf("%d de %s de %d, %02d:%02d",
		t.Day(), meses[int(t.Month())], t.Year(), t.Hour(), t.Minute())
}

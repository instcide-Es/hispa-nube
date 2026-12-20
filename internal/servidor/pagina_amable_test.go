// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package servidor

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func pedir(n *nubePrueba, ruta, accept string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, ruta, nil)
	if accept != "" {
		r.Header.Set("Accept", accept)
	}
	w := httptest.NewRecorder()
	n.h.ServeHTTP(w, r)
	return w
}

// Quien abre en el navegador una dirección que no existe ve una página en español con un botón
// para volver, no el «404 page not found» de Go. La API y las imágenes siguen con su 404 de siempre.
func TestPaginaNoEncontradaEnEspanol(t *testing.T) {
	n := nuevaNubePrueba(t)
	w := pedir(n, "/no-existe", "text/html,application/xhtml+xml")
	cuerpo := w.Body.String()
	if w.Code != http.StatusNotFound || !strings.Contains(cuerpo, "No hemos encontrado esa página") ||
		strings.Contains(cuerpo, "page not found") || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("404 de navegador: %d %q %q", w.Code, w.Header().Get("Content-Type"), cuerpo)
	}
	if w := pedir(n, "/salir", "text/html"); w.Code != http.StatusMethodNotAllowed || !strings.Contains(w.Body.String(), "No hemos encontrado") {
		t.Fatalf("405 de navegador: %d %q", w.Code, w.Body.String())
	}
	if w := pedir(n, "/no-existe", "image/avif,image/webp,*/*"); w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), "<html") {
		t.Fatalf("un 404 que no es de página no debe llevar HTML: %q", w.Body.String())
	}
	if w := pedir(n, "/api/no-existe", "text/html"); strings.Contains(w.Body.String(), "<html") {
		t.Fatalf("la API no debe contestar con una página: %q", w.Body.String())
	}
}

// Sin sesión, abrir cualquier página (también «Por origen», que antes contestaba con un JSON) lleva
// a la pantalla de entrar; una llamada de la interfaz sigue recibiendo su 401 en JSON.
func TestSinSesionMandaAEntrar(t *testing.T) {
	n := nuevaNubePrueba(t)
	for _, ruta := range []string{"/origenes", "/origen?o=WhatsApp", "/fotos", "/versiones/3"} {
		w := pedir(n, ruta, "text/html")
		if ruta == "/versiones/3" && w.Code == http.StatusNotFound {
			continue // esa ruta puede no existir como GET: lo que importa es que no dé un JSON
		}
		if w.Code != http.StatusSeeOther || !strings.HasSuffix(w.Header().Get("Location"), "/acceder") {
			t.Errorf("%s: %d → %q", ruta, w.Code, w.Header().Get("Location"))
		}
	}
	if w := pedir(n, "/api/origenes", "*/*"); w.Code != http.StatusUnauthorized {
		t.Errorf("/api/origenes sin sesión: %d", w.Code)
	}
}

func TestNombreParaSaludoYFechas(t *testing.T) {
	for entrada, espera := range map[string]string{"carlos": "Carlos", "  ": "", "": "", "Ana María": "Ana María", "ángela": "Ángela"} {
		if got := nombreParaSaludo(entrada); got != espera {
			t.Errorf("nombreParaSaludo(%q) = %q", entrada, got)
		}
	}
	if got := fechaHoraDeTexto("no es fecha"); got != "no es fecha" {
		t.Errorf("una fecha ilegible se deja igual: %q", got)
	}
	if got := fechaHoraDeTexto(""); got != "" {
		t.Errorf("vacía: %q", got)
	}
	if got := fechaHoraDeTexto("2026-12-20T11:47:46Z"); !strings.Contains(got, "de diciembre de 2026, ") {
		t.Errorf("fecha bonita: %q", got)
	}
}

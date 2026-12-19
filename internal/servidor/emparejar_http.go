// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// «Conectar un móvil» por QR: el usuario con sesión genera un QR; la app lo escanea y queda
// configurada sola (sin teclear la dirección ni la contraseña). El QR lleva la dirección pública
// y un código de UN SOLO USO y corta caducidad; la app lo canjea por su token de app.
package servidor

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"hispanube/internal/emparejamiento"
	"hispanube/internal/tokensapp"
	"hispanube/internal/usuarios"

	"github.com/skip2/go-qrcode"
)

// duracionEmparejamiento: cuánto vale el código del QR (corto a propósito).
const duracionEmparejamiento = 5 * time.Minute

// urlPublica es la dirección que se mete en el QR (la que usará la app). Se toma del config
// (url_publica); si está vacía, se deduce de la petición. NUNCA se escribe en el repositorio.
func (s *Servidor) urlPublica(r *http.Request) string {
	if s.cfg.UrlPublica != "" {
		return s.cfg.UrlPublica
	}
	esquema := "https"
	if !esHTTPS(r) {
		esquema = "http"
	}
	return esquema + "://" + r.Host + s.prefijo(r)
}

// conectarMovilPaginaHandler muestra la página con el QR (la imagen la sirve el endpoint de abajo).
// Solo con sesión (es como dar acceso a tu cuenta): cualquier usuario genera el de SU móvil.
func (s *Servidor) conectarMovilPaginaHandler(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "conectar_movil.html", map[string]any{
		"Titulo":  "Conectar un móvil",
		"Minutos": int(duracionEmparejamiento.Minutes()),
	})
}

// conectarMovilQrHandler crea un código de emparejamiento nuevo y devuelve el QR como PNG.
func (s *Servidor) conectarMovilQrHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	codigo, err := emparejamiento.Crear(r.Context(), s.bd, u.ID, duracionEmparejamiento)
	if err != nil {
		s.registro.Error("crear código de emparejamiento", "error", err)
		http.Error(w, "no se pudo generar el código", http.StatusInternalServerError)
		return
	}
	// Lo que lee la app del QR: dirección pública + código de un solo uso.
	payload, _ := json.Marshal(map[string]string{"url": s.urlPublica(r), "codigo": codigo})
	png, err := qrcode.Encode(string(payload), qrcode.Medium, 512)
	if err != nil {
		s.registro.Error("generar QR", "error", err)
		http.Error(w, "no se pudo generar el QR", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(png)
}

// apiEmparejarHandler canjea el código del QR por un token de app. No necesita Bearer: el propio
// código es la credencial (de un solo uso y corta caducidad). Al canjear se crea un token normal.
func (s *Servidor) apiEmparejarHandler(w http.ResponseWriter, r *http.Request) {
	var ent struct {
		Codigo      string `json:"codigo"`
		Dispositivo string `json:"dispositivo"`
	}
	if !decodificarJSON(w, r, &ent, 8<<10) {
		return
	}
	ip := ipCliente(r)
	if ok, falta := s.frenoIP.Permitido("emparejar:" + ip); !ok {
		escribirJSON(w, http.StatusTooManyRequests, map[string]string{
			"error": "Demasiados intentos. Prueba otra vez dentro de " + redondearMin(falta) + "."})
		return
	}

	usuarioID, ok, err := emparejamiento.Canjear(r.Context(), s.bd, strings.TrimSpace(ent.Codigo))
	if err != nil {
		s.registro.Error("canjear emparejamiento", "error", err)
		escribirJSON(w, http.StatusInternalServerError, map[string]string{"error": "error interno"})
		return
	}
	if !ok {
		s.frenoIP.Fallo("emparejar:" + ip)
		escribirJSON(w, http.StatusUnauthorized, map[string]string{
			"error": "El código del QR no vale (caducado o ya usado). Genera uno nuevo en la web."})
		return
	}
	u, err := usuarios.ObtenerPorID(r.Context(), s.bd, usuarioID)
	if err != nil || u == nil {
		escribirJSON(w, http.StatusUnauthorized, map[string]string{"error": "cuenta no válida"})
		return
	}
	if !u.Habilitado {
		escribirJSON(w, http.StatusForbidden, map[string]string{"error": "Esta cuenta está deshabilitada."})
		return
	}
	token, err := tokensapp.Crear(r.Context(), s.bd, u.ID, ent.Dispositivo)
	if err != nil {
		s.registro.Error("crear token tras emparejar", "error", err)
		escribirJSON(w, http.StatusInternalServerError, map[string]string{"error": "no se pudo emparejar"})
		return
	}
	s.frenoIP.Exito("emparejar:" + ip)
	s.registro.Info("móvil emparejado por QR", "usuario", u.Usuario, "ip", ip, "dispositivo", ent.Dispositivo)
	escribirJSON(w, http.StatusOK, map[string]any{
		"token":   token,
		"usuario": u.Usuario,
		"nombre":  u.Nombre,
	})
}

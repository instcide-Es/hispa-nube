// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Segundo factor (2FA/TOTP): el SEGUNDO PASO del acceso y la página «Seguridad» donde cada usuario
// activa/desactiva su segundo factor y gestiona sus códigos de recuperación. El secreto se guarda
// CIFRADO (clave local, nunca en el repositorio). Ventana de tiempo ±1 paso y anti-reuso.
package servidor

import (
	"net/http"
	"net/url"
	"strings"
	"time"

	"hispanube/internal/contrasenasapp"
	"hispanube/internal/totp"
	"hispanube/internal/usuarios"

	"github.com/skip2/go-qrcode"
)

// nowFunc devuelve la hora actual (aparte por si algún día se quiere inyectar en pruebas).
func nowFunc() time.Time { return time.Now() }

// urlMsg escapa un texto para meterlo en la query de una redirección.
func urlMsg(s string) string { return url.QueryEscape(s) }

const numCodigosRecuperacion = 10

// --- Segundo paso del acceso -----------------------------------------------------------------

func (s *Servidor) acceder2FAHandler(w http.ResponseWriter, r *http.Request) {
	ip := ipCliente(r)
	c, err := r.Cookie(cookie2FA)
	if err != nil || c.Value == "" {
		http.Redirect(w, r, s.prefijo(r)+"/acceder", http.StatusSeeOther)
		return
	}
	usuarioID, ok := s.tomarPendiente2FA(c.Value)
	if !ok {
		http.Redirect(w, r, s.prefijo(r)+"/acceder", http.StatusSeeOther)
		return
	}

	errorPaso2 := func(msg string) {
		s.render(w, r, "acceder.html", map[string]any{"Titulo": "Entrar", "Paso2": true, "Error": msg})
	}

	// Freno de fuerza bruta también en el segundo paso.
	if okf, falta := s.frenoIP.Permitido(ip); !okf {
		errorPaso2("Demasiados intentos. Prueba otra vez dentro de " + redondearMin(falta) + ".")
		return
	}
	if okf, falta := s.frenoCuenta.Permitido("2fa:" + itoa(int(usuarioID))); !okf {
		errorPaso2("Demasiados intentos. Prueba otra vez dentro de " + redondearMin(falta) + ".")
		return
	}

	_ = r.ParseForm()
	codigo := strings.TrimSpace(r.PostForm.Get("codigo"))

	u, err := usuarios.ObtenerPorID(r.Context(), s.bd, usuarioID)
	if err != nil || u == nil || !u.Habilitado {
		http.Redirect(w, r, s.prefijo(r)+"/acceder", http.StatusSeeOther)
		return
	}

	if s.comprobarSegundoFactor(r, u, codigo) {
		s.frenoIP.Exito(ip)
		s.frenoCuenta.Exito("2fa:" + itoa(int(usuarioID)))
		s.cerrarPendiente2FA(c.Value)
		http.SetCookie(w, s.cookie(r, cookie2FA, "", -1)) // borrar la cookie del paso intermedio
		s.iniciarSesionYRedirigir(w, r, u, ip)
		return
	}
	s.frenoIP.Fallo(ip)
	s.frenoCuenta.Fallo("2fa:" + itoa(int(usuarioID)))
	s.registro.Info("segundo factor fallido", "usuario", u.Usuario, "ip", ip)
	errorPaso2("El código no es correcto. Mira la app de códigos o usa un código de recuperación.")
}

// comprobarSegundoFactor valida un código TOTP (con anti-reuso) o un código de recuperación de un
// solo uso. Devuelve true si vale.
func (s *Servidor) comprobarSegundoFactor(r *http.Request, u *usuarios.Usuario, codigo string) bool {
	if codigo == "" {
		return false
	}
	secretoCifrado, activo, ultimoPaso, err := usuarios.Datos2FA(r.Context(), s.bd, u.ID)
	if err != nil || !activo || secretoCifrado == "" {
		return false
	}
	secreto, err := totp.Descifrar(s.claveTOTP(), secretoCifrado)
	if err != nil {
		s.registro.Error("no se pudo descifrar el secreto 2FA", "error", err)
		return false
	}
	// 1) ¿Código TOTP válido?
	if paso, ok := totp.Verificar(secreto, codigo, nowFunc(), ultimoPaso); ok {
		_ = usuarios.FijarUltimoPaso2FA(r.Context(), s.bd, u.ID, paso)
		return true
	}
	// 2) ¿Código de recuperación (un solo uso)?
	norm := totp.NormalizarCodigo(codigo)
	if len(norm) >= 8 {
		ok, _ := usuarios.ConsumirCodigoRecuperacion(r.Context(), s.bd, u.ID, norm, func(hash, cod string) bool {
			v, _ := usuarios.VerificarContrasena(hash, cod)
			return v
		})
		if ok {
			return true
		}
	}
	return false
}

// --- Página «Seguridad» ----------------------------------------------------------------------

func (s *Servidor) seguridadPaginaHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	s.render(w, r, "seguridad.html", s.datosSeguridad(r, u, nil, r.URL.Query().Get("msg"), r.URL.Query().Get("err")))
}

// datosSeguridad arma los datos de la página de seguridad. codigosNuevos, si no es nil, se muestra
// UNA vez (recién generados; no se vuelven a poder ver).
func (s *Servidor) datosSeguridad(r *http.Request, u *usuarios.Usuario, codigosNuevos []string, msg, errMsg string) map[string]any {
	secretoCifrado, activo, _, _ := usuarios.Datos2FA(r.Context(), s.bd, u.ID)
	pendiente := !activo && secretoCifrado != "" // secreto generado pero aún sin confirmar
	d := map[string]any{
		"Titulo":        "Seguridad",
		"Activo":        activo,
		"Pendiente":     pendiente,
		"NumRecup":      usuarios.ContarCodigosRecuperacion(r.Context(), s.bd, u.ID),
		"CodigosNuevos": codigosNuevos,
		"Aviso":         msg,
		"Error":         errMsg,
		"Exigido":       r.URL.Query().Get("exigir") == "1",
	}
	// Contraseñas de aplicación y datos para conectar el móvil (fase 5b).
	appPasses, _ := contrasenasapp.Listar(r.Context(), s.bd, u.ID)
	d["AppPasses"] = appPasses
	d["DAVServidor"] = r.Host
	return d
}

// seguridad2FAIniciarHandler genera un secreto nuevo (pendiente de confirmar) y muestra el QR.
func (s *Servidor) seguridad2FAIniciarHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	secreto, err := totp.GenerarSecreto()
	if err != nil {
		s.render(w, r, "seguridad.html", s.datosSeguridad(r, u, nil, "", "No se pudo preparar el segundo factor."))
		return
	}
	cifrado, err := totp.Cifrar(s.claveTOTP(), secreto)
	if err != nil || len(s.claveTOTP()) == 0 {
		s.render(w, r, "seguridad.html", s.datosSeguridad(r, u, nil, "", "No se pudo preparar el segundo factor."))
		return
	}
	if err := usuarios.GuardarSecreto2FA(r.Context(), s.bd, u.ID, cifrado); err != nil {
		s.render(w, r, "seguridad.html", s.datosSeguridad(r, u, nil, "", "No se pudo guardar el segundo factor."))
		return
	}
	http.Redirect(w, r, s.prefijo(r)+"/seguridad", http.StatusSeeOther)
}

// seguridad2FAQrHandler sirve el QR del secreto PENDIENTE (solo mientras se está configurando).
func (s *Servidor) seguridad2FAQrHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	secretoCifrado, activo, _, err := usuarios.Datos2FA(r.Context(), s.bd, u.ID)
	if err != nil || activo || secretoCifrado == "" {
		http.NotFound(w, r) // no hay nada que configurar (o ya está activo: no se re-enseña)
		return
	}
	secreto, err := totp.Descifrar(s.claveTOTP(), secretoCifrado)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	url := totp.URLOtpauth("Hispa Nube", u.Usuario, secreto)
	png, err := qrcode.Encode(url, qrcode.Medium, 320)
	if err != nil {
		http.Error(w, "error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(png)
}

// seguridad2FAActivarHandler confirma el código y activa el segundo factor; genera y muestra los
// códigos de recuperación (una sola vez).
func (s *Servidor) seguridad2FAActivarHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	_ = r.ParseForm()
	codigo := strings.TrimSpace(r.PostForm.Get("codigo"))

	secretoCifrado, activo, _, err := usuarios.Datos2FA(r.Context(), s.bd, u.ID)
	if err != nil || activo || secretoCifrado == "" {
		s.render(w, r, "seguridad.html", s.datosSeguridad(r, u, nil, "", "No hay ningún segundo factor pendiente de activar."))
		return
	}
	secreto, err := totp.Descifrar(s.claveTOTP(), secretoCifrado)
	if err != nil {
		s.render(w, r, "seguridad.html", s.datosSeguridad(r, u, nil, "", "No se pudo leer el segundo factor."))
		return
	}
	paso, ok := totp.Verificar(secreto, codigo, nowFunc(), 0)
	if !ok {
		s.render(w, r, "seguridad.html", s.datosSeguridad(r, u, nil, "", "El código no es correcto. Prueba con el que muestra ahora la app."))
		return
	}
	_ = usuarios.FijarUltimoPaso2FA(r.Context(), s.bd, u.ID, paso)
	if err := usuarios.Activar2FA(r.Context(), s.bd, u.ID); err != nil {
		s.render(w, r, "seguridad.html", s.datosSeguridad(r, u, nil, "", "No se pudo activar."))
		return
	}
	codigos := s.regenerarCodigosRecuperacion(r, u)
	s.registro.Info("segundo factor activado", "usuario", u.Usuario)
	s.render(w, r, "seguridad.html", s.datosSeguridad(r, u, codigos, "Segundo factor activado. Guarda estos códigos de recuperación en un lugar seguro.", ""))
}

// seguridad2FADesactivarHandler apaga el segundo factor (pide un código válido antes).
func (s *Servidor) seguridad2FADesactivarHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	_ = r.ParseForm()
	codigo := strings.TrimSpace(r.PostForm.Get("codigo"))
	if !s.comprobarSegundoFactor(r, u, codigo) {
		s.render(w, r, "seguridad.html", s.datosSeguridad(r, u, nil, "", "Para desactivarlo, teclea un código válido (o uno de recuperación)."))
		return
	}
	if err := usuarios.Desactivar2FA(r.Context(), s.bd, u.ID); err != nil {
		s.render(w, r, "seguridad.html", s.datosSeguridad(r, u, nil, "", "No se pudo desactivar."))
		return
	}
	s.registro.Info("segundo factor desactivado", "usuario", u.Usuario)
	http.Redirect(w, r, s.prefijo(r)+"/seguridad?msg="+urlMsg("Segundo factor desactivado."), http.StatusSeeOther)
}

// seguridad2FARecuperacionHandler regenera los códigos de recuperación (pide un código válido).
func (s *Servidor) seguridad2FARecuperacionHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	_ = r.ParseForm()
	codigo := strings.TrimSpace(r.PostForm.Get("codigo"))
	if !s.comprobarSegundoFactor(r, u, codigo) {
		s.render(w, r, "seguridad.html", s.datosSeguridad(r, u, nil, "", "Para generar nuevos códigos, teclea primero un código válido."))
		return
	}
	codigos := s.regenerarCodigosRecuperacion(r, u)
	s.render(w, r, "seguridad.html", s.datosSeguridad(r, u, codigos, "Códigos de recuperación nuevos. Los anteriores ya no sirven.", ""))
}

// regenerarCodigosRecuperacion crea n códigos, guarda sus hashes y devuelve los códigos en claro
// para enseñarlos una sola vez.
func (s *Servidor) regenerarCodigosRecuperacion(r *http.Request, u *usuarios.Usuario) []string {
	codigos, err := totp.GenerarCodigosRecuperacion(numCodigosRecuperacion)
	if err != nil {
		return nil
	}
	var hashes []string
	for _, c := range codigos {
		h, err := usuarios.HashContrasena(totp.NormalizarCodigo(c))
		if err != nil {
			return nil
		}
		hashes = append(hashes, h)
	}
	if err := usuarios.GuardarCodigosRecuperacion(r.Context(), s.bd, u.ID, hashes); err != nil {
		return nil
	}
	return codigos
}

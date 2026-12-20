// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Segundo factor (2FA/TOTP): el SEGUNDO PASO del acceso y la página «Seguridad» donde cada usuario
// activa/desactiva su segundo factor y gestiona sus códigos de recuperación. El secreto se guarda
// CIFRADO (clave local, nunca en el repositorio). Ventana de tiempo ±1 paso y anti-reuso.
package servidor

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"

	"hispanube/internal/contrasenas"
	"hispanube/internal/contrasenasapp"
	"hispanube/internal/sesiones"
	"hispanube/internal/tokensapp"
	"hispanube/internal/totp"
	"hispanube/internal/usuarios"

	"github.com/skip2/go-qrcode"
)

// nowFunc devuelve la hora actual (es una variable para poder adelantar el reloj en las pruebas).
var nowFunc = time.Now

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
	if okf, falta := s.frenoCuenta.Permitido("2fa:" + itoa(int(usuarioID)) + "|" + ip); !okf {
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

	if s.comprobarSegundoFactor(r.Context(), u, codigo) {
		s.frenoIP.Acierto(ip)
		s.frenoCuenta.Exito("2fa:" + itoa(int(usuarioID)) + "|" + ip)
		desdeApp := s.pendiente2FADesdeApp(c.Value)
		s.cerrarPendiente2FA(c.Value)
		http.SetCookie(w, s.cookie(r, cookie2FA, "", -1)) // borrar la cookie del paso intermedio
		if desdeApp {
			// Llegó con un pase de la app y ha dado el código, pero la contraseña no se ha escrito
			// aquí: la sesión es «de la app» (12 horas; lo delicado pide la contraseña).
			s.iniciarSesionDesdeApp(w, r, u, ip)
			return
		}
		s.iniciarSesionYRedirigir(w, r, u, ip)
		return
	}
	s.frenoIP.Fallo(ip)
	s.frenoCuenta.Fallo("2fa:" + itoa(int(usuarioID)) + "|" + ip)
	s.registro.Info("segundo factor fallido", "usuario", u.Usuario, "ip", ip)
	errorPaso2("El código no es correcto. Mira la app de códigos o usa un código de recuperación.")
}

// comprobarSegundoFactor valida un código TOTP (con anti-reuso) o un código de recuperación de un
// solo uso. Devuelve true si vale.
func (s *Servidor) comprobarSegundoFactor(ctx context.Context, u *usuarios.Usuario, codigo string) bool {
	if codigo == "" {
		return false
	}
	secretoCifrado, activo, ultimoPaso, err := usuarios.Datos2FA(ctx, s.bd, u.ID)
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
		_ = usuarios.FijarUltimoPaso2FA(ctx, s.bd, u.ID, paso)
		return true
	}
	// 2) ¿Código de recuperación (un solo uso)?
	norm := totp.NormalizarCodigo(codigo)
	if len(norm) >= 8 {
		ok, _ := usuarios.ConsumirCodigoRecuperacion(ctx, s.bd, u.ID, norm, func(hash, cod string) bool {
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
		// Sesión abierta desde la app: se ve la página, pero para cambiar algo se pide la contraseña.
		"DesdeApp": sesionDesdeApp(r),
	}
	// Contraseñas de aplicación y datos para conectar el móvil (fase 5b).
	appPasses, _ := contrasenasapp.Listar(r.Context(), s.bd, u.ID)
	d["AppPasses"] = appPasses
	d["DAVServidor"] = r.Host
	d["LargoMin"] = contrasenas.LargoMinimo

	// Mis dispositivos y sesiones (N-12): sesiones web y fichas de la app, para ver y revocar.
	// Cada sesión se identifica por su id PÚBLICO (prefijo del hash), nunca por el valor de la
	// cookie (R-1): así el HTML y los formularios no exponen ninguna cookie de sesión.
	sess, _ := sesiones.ListarDeUsuario(r.Context(), s.bd, u.ID)
	d["Sesiones"] = sess
	d["SesionActual"] = sesiones.PublicoDeCookie(s.cookieSesionActual(r))
	disp, _ := tokensapp.ListarDeUsuario(r.Context(), s.bd, u.ID)
	d["Dispositivos"] = disp
	return d
}

// cookieSesionActual devuelve el VALOR de la cookie de sesión de este navegador (uso interno;
// nunca se manda al HTML ni al registro). De aquí sale el id público con sesiones.PublicoDeCookie.
func (s *Servidor) cookieSesionActual(r *http.Request) string {
	if c, err := r.Cookie(cookieSesion); err == nil {
		return c.Value
	}
	return ""
}

// --- Cambiar MI contraseña (N-2) -------------------------------------------------------------

// miContrasenaHandler deja que el propio usuario cambie su contraseña pidiéndole la ACTUAL. Aplica
// la misma política (longitud, no común/filtrada, argon2id) y, como RestablecerContrasena cierra
// TODAS las sesiones y revoca fichas y contraseñas de aplicación, al terminar re-abrimos la sesión
// de este navegador para no echar al propio usuario que acaba de cambiarla.
func (s *Servidor) miContrasenaHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	_ = r.ParseForm()
	actual := r.PostForm.Get("actual")
	nueva := r.PostForm.Get("nueva")
	repetir := r.PostForm.Get("repetir")

	// Freno de los intentos de «contraseña actual» (menor b): un atacante con la sesión abierta no
	// puede probar la contraseña actual sin fin. Por usuario + IP (como el login).
	frenoContra := "micontra:" + itoa(int(u.ID)) + "|" + ipCliente(r)
	if ok, falta := s.frenoCuenta.Permitido(frenoContra); !ok {
		s.render(w, r, "seguridad.html", s.datosSeguridad(r, u, nil, "",
			"Demasiados intentos. Prueba otra vez dentro de "+redondearMin(falta)+"."))
		return
	}

	vale, _ := usuarios.VerificarContrasena(u.Hash, actual)
	if !vale {
		s.frenoCuenta.Fallo(frenoContra)
		s.render(w, r, "seguridad.html", s.datosSeguridad(r, u, nil, "", "La contraseña actual no es correcta."))
		return
	}
	s.frenoCuenta.Exito(frenoContra)
	if nueva != repetir {
		s.render(w, r, "seguridad.html", s.datosSeguridad(r, u, nil, "", "Las dos contraseñas nuevas no coinciden."))
		return
	}
	if err := contrasenas.Validar(u.Usuario, nueva); err != nil {
		s.render(w, r, "seguridad.html", s.datosSeguridad(r, u, nil, "", err.Error()))
		return
	}
	if err := usuarios.RestablecerContrasena(r.Context(), s.bd, u.ID, nueva); err != nil {
		s.render(w, r, "seguridad.html", s.datosSeguridad(r, u, nil, "", "No se pudo cambiar la contraseña."))
		return
	}
	s.davCacheLimpiarUsuario(u.ID) // corte inmediato de los clientes DAV cacheados
	s.registro.Info("contraseña cambiada por el usuario", "usuario", u.Usuario)
	// Re-abrir la sesión de este navegador (las demás han quedado cerradas).
	s.iniciarSesionYRedirigir(w, r, u, ipCliente(r))
}

// --- Mis dispositivos y sesiones (N-12) ------------------------------------------------------

func (s *Servidor) cerrarOtrasSesionesHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	_ = sesiones.BorrarDeUsuarioExceptoActual(r.Context(), s.bd, u.ID, s.cookieSesionActual(r))
	http.Redirect(w, r, s.prefijo(r)+"/seguridad?msg="+urlMsg("Cerradas las demás sesiones."), http.StatusSeeOther)
}

func (s *Servidor) cerrarTodasSesionesHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	_ = sesiones.BorrarDeUsuario(r.Context(), s.bd, u.ID)
	_ = tokensapp.RevocarDeUsuario(r.Context(), s.bd, u.ID)
	s.davCacheLimpiarUsuario(u.ID)
	// Esta también se cierra: borramos la cookie y mandamos a la pantalla de acceso.
	http.SetCookie(w, s.cookie(r, cookieSesion, "", -1))
	http.Redirect(w, r, s.prefijo(r)+"/acceder", http.StatusSeeOther)
}

func (s *Servidor) cerrarUnaSesionHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	publico := r.PathValue("id") // es el id PÚBLICO (prefijo del hash), nunca el valor de la cookie
	_ = sesiones.BorrarUnaPublica(r.Context(), s.bd, u.ID, publico)
	// Si se cierra la propia, borrar la cookie y mandar a la pantalla de acceso.
	if publico == sesiones.PublicoDeCookie(s.cookieSesionActual(r)) {
		http.SetCookie(w, s.cookie(r, cookieSesion, "", -1))
		http.Redirect(w, r, s.prefijo(r)+"/acceder", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, s.prefijo(r)+"/seguridad?msg="+urlMsg("Sesión cerrada."), http.StatusSeeOther)
}

func (s *Servidor) revocarTokenAppHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	_ = tokensapp.RevocarUnaDeUsuario(r.Context(), s.bd, u.ID, atoi64(r.PathValue("id")))
	http.Redirect(w, r, s.prefijo(r)+"/seguridad?msg="+urlMsg("Dispositivo desconectado."), http.StatusSeeOther)
}

// seguridad2FAIniciarHandler genera un secreto nuevo (pendiente de confirmar) y muestra el QR.
func (s *Servidor) seguridad2FAIniciarHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	// Si el 2FA YA está activo, NO se puede re-iniciar sin más: generar un secreto nuevo dejaría el
	// 2FA en «pendiente» (apagado de hecho) sin pedir ningún código, que es justo el agujero N-3.
	// Para cambiarlo hay que desactivarlo primero (y eso SÍ pide un código válido).
	if _, activo, _, _ := usuarios.Datos2FA(r.Context(), s.bd, u.ID); activo {
		s.render(w, r, "seguridad.html", s.datosSeguridad(r, u, nil, "",
			"Ya tienes el segundo factor activado. Para cambiarlo, desactívalo primero (te pedirá un código)."))
		return
	}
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
	if !s.comprobarSegundoFactor(r.Context(), u, codigo) {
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
	if !s.comprobarSegundoFactor(r.Context(), u, codigo) {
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

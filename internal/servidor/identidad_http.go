// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Sesiones abiertas desde la app y «confirmar que eres tú» (W-1).
//
// «Abrir la nube en el navegador» da una sesión web a quien tiene la ficha de la app, que no
// caduca y no pasa por el segundo factor. Sin más, un móvil perdido (o una ficha robada) sería la
// cuenta entera: Administración incluida, saltándose el 2FA. Por eso esas sesiones:
//
//   - quedan MARCADAS (origen «app»), duran 12 horas y no se renuevan;
//   - sirven para lo de todos los días (ver, bajar, subir, organizar);
//   - NO sirven para Administración ni para cambiar nada de Seguridad (contraseñas de aplicación,
//     emparejar otro móvil, segundo factor, contraseña, cerrar sesiones): ahí se pide la contraseña
//     —y el código del segundo factor si la cuenta lo tiene— y, si es correcta, la sesión pasa a
//     ser una sesión normal (identificador nuevo).
package servidor

import (
	"net/http"
	"net/url"
	"strings"

	"hispanube/internal/avisos"
	"hispanube/internal/sesiones"
	"hispanube/internal/tokensapp"
	"hispanube/internal/usuarios"
)

// sesionDesdeApp dice si la petición viene con una sesión abierta con un pase de la app.
func sesionDesdeApp(r *http.Request) bool {
	ses, _ := r.Context().Value(ctxSesion).(*sesiones.Sesion)
	return ses.DesdeApp()
}

// conIdentidad es conAuth y, además, exige que la contraseña se haya escrito en este navegador:
// una sesión abierta desde la app no pasa hasta confirmarla. Es para las rutas delicadas.
func (s *Servidor) conIdentidad(h http.HandlerFunc) http.Handler {
	return s.conAuth(func(w http.ResponseWriter, r *http.Request) {
		if sesionDesdeApp(r) {
			s.pedirIdentidad(w, r)
			return
		}
		h(w, r)
	})
}

// pedirIdentidad corta una petición delicada hecha con una sesión de la app y manda a la pantalla
// que pide la contraseña (o responde 403 si lo que se pedía no era una página).
func (s *Servidor) pedirIdentidad(w http.ResponseWriter, r *http.Request) {
	s.registro.Info("sesión de la app: hace falta la contraseña", "ruta", r.URL.Path, "ip", ipCliente(r))
	if r.Method == http.MethodGet && !esPagina(r.URL.Path) {
		http.Error(w, "Has entrado desde la app: para esto tienes que escribir antes tu contraseña.", http.StatusForbidden)
		return
	}
	http.Redirect(w, r,
		s.prefijo(r)+"/confirmar?volver="+url.QueryEscape(paginaDeVuelta(r.URL.Path)), http.StatusSeeOther)
}

// paginaDeVuelta es la página a la que se vuelve tras confirmar, según lo que se intentaba hacer.
// Siempre es una de las nuestras (nunca una dirección que venga de fuera).
func paginaDeVuelta(ruta string) string {
	switch {
	case strings.HasPrefix(ruta, "/admin/compartido"):
		return "/admin/compartido"
	case ruta == "/admin" || strings.HasPrefix(ruta, "/admin/"):
		return "/admin"
	case strings.HasPrefix(ruta, "/conectar-movil"):
		return "/conectar-movil"
	}
	return "/seguridad"
}

func (s *Servidor) confirmarFormHandler(w http.ResponseWriter, r *http.Request) {
	volver := paginaDeVuelta(r.URL.Query().Get("volver"))
	if !sesionDesdeApp(r) { // ya es una sesión normal: no hay nada que confirmar
		http.Redirect(w, r, s.prefijo(r)+volver, http.StatusSeeOther)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	s.render(w, r, "acceder.html", s.datosConfirmar(r, volver, ""))
}

func (s *Servidor) datosConfirmar(r *http.Request, volver, errMsg string) map[string]any {
	u := usuarioActual(r)
	return map[string]any{
		"Titulo":     "Confirma que eres tú",
		"Confirmar":  true,
		"Volver":     volver,
		"Cuenta":     u.Nombre,
		"PideCodigo": u.TotpActivo,
		"Error":      errMsg,
	}
}

// confirmarHacerHandler comprueba la contraseña (y el segundo factor, si la cuenta lo tiene) de
// quien entró desde la app. Si es correcta, cierra la sesión «de la app» y abre una NORMAL, con
// identificador nuevo: a partir de ahí ese navegador es como si hubiera entrado con su contraseña.
func (s *Servidor) confirmarHacerHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	_ = r.ParseForm()
	volver := paginaDeVuelta(r.PostForm.Get("volver"))
	if !sesionDesdeApp(r) {
		http.Redirect(w, r, s.prefijo(r)+volver, http.StatusSeeOther)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	ip := ipCliente(r)
	freno := "confirmar:" + itoa(int(u.ID)) + "|" + ip

	// Mismo freno que el acceso: quien tenga una sesión de la app no puede probar contraseñas sin fin.
	okIP, faltaIP := s.frenoIP.Permitido(ip)
	okCuenta, faltaCuenta := s.frenoCuenta.Permitido(freno)
	if !okIP || !okCuenta {
		falta := faltaIP
		if faltaCuenta > falta {
			falta = faltaCuenta
		}
		s.render(w, r, "acceder.html", s.datosConfirmar(r, volver,
			"Demasiados intentos. Prueba otra vez dentro de "+redondearMin(falta)+"."))
		return
	}

	vale, _ := usuarios.VerificarContrasena(u.Hash, r.PostForm.Get("contrasena"))
	// El código solo se mira si la contraseña es buena (un código válido no se gasta en balde).
	if vale && u.TotpActivo {
		vale = s.comprobarSegundoFactor(r.Context(), u, strings.TrimSpace(r.PostForm.Get("codigo")))
	}
	if !vale {
		s.frenoIP.Fallo(ip)
		s.frenoCuenta.Fallo(freno)
		s.registro.Info("confirmación de identidad fallida", "usuario", u.Usuario, "ip", ip)
		msg := "La contraseña no es correcta."
		if u.TotpActivo {
			msg = "La contraseña o el código no son correctos."
		}
		s.render(w, r, "acceder.html", s.datosConfirmar(r, volver, msg))
		return
	}
	s.frenoIP.Acierto(ip)
	s.frenoCuenta.Exito(freno)

	// Fuera la sesión de la app; dentro una normal, con identificador recién creado.
	_ = sesiones.Borrar(r.Context(), s.bd, s.cookieSesionActual(r))
	id, err := sesiones.Crear(r.Context(), s.bd, u.ID)
	if err != nil {
		s.registro.Error("no se pudo crear la sesión", "error", err)
		http.Error(w, "error interno", http.StatusInternalServerError)
		return
	}
	http.SetCookie(w, s.cookie(r, cookieSesion, id, int(sesiones.Duracion.Seconds())))
	s.registro.Info("identidad confirmada: la sesión de la app pasa a ser normal", "usuario", u.Usuario, "ip", ip)
	http.Redirect(w, r, s.prefijo(r)+volver, http.StatusSeeOther)
}

// iniciarSesionDesdeApp abre la sesión de quien llega con un pase de la app: marcada, de 12 horas
// y sin renovación (la cookie dura lo mismo), y lo lleva a sus fotos.
func (s *Servidor) iniciarSesionDesdeApp(w http.ResponseWriter, r *http.Request, u *usuarios.Usuario, ip string) {
	id, err := sesiones.CrearDesdeApp(r.Context(), s.bd, u.ID)
	if err != nil {
		s.registro.Error("no se pudo crear la sesión", "error", err)
		http.Error(w, "error interno", http.StatusInternalServerError)
		return
	}
	http.SetCookie(w, s.cookie(r, cookieSesion, id, int(sesiones.DuracionApp.Seconds())))
	s.registro.Info("acceso correcto desde la app (sesión de 12 horas)", "usuario", u.Usuario, "ip", ip)
	http.Redirect(w, r, s.prefijo(r)+"/fotos", http.StatusSeeOther)
}

// avisarEntradaApp deja en los Avisos del usuario que se ha entrado en la web con un pase de la
// app, con el móvil, el día y la hora (W-1 d). Hay un solo aviso de este tipo: guarda la última vez.
func (s *Servidor) avisarEntradaApp(r *http.Request, u *usuarios.Usuario, tokenID int64) {
	movil := "móvil"
	if nombre := tokensapp.NombreDispositivo(r.Context(), s.bd, tokenID); nombre != "" {
		movil = "móvil «" + nombre + "»"
	}
	texto := "Se ha entrado en la web desde la app (" + movil + ") el " +
		nowFunc().Format("02/01/2006") + " a las " + nowFunc().Format("15:04") +
		". Si no has sido tú, desconecta ese móvil en Seguridad y cambia tu contraseña."
	if err := avisos.Poner(r.Context(), s.bd, u.ID, avisos.TipoEntradaApp, texto, "/seguridad"); err != nil {
		s.registro.Error("no se pudo apuntar el aviso de entrada desde la app", "error", err)
	}
}

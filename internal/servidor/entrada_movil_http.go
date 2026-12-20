// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Pase de la app a la web: «Abrir la nube en el navegador» sin volver a pedir la contraseña.
//
// El navegador del móvil no comparte nada con la app: no tiene la cookie de la web, así que antes
// la web volvía a pedir usuario y contraseña a quien ya estaba dentro en la app. Ahora:
//
//	POST /api/v1/web-entrada      (la app, con su ficha «Bearer») → pase de un solo uso, 60 s
//	GET  /entrar-movil?codigo=…   (el navegador) → canjea el pase, abre sesión web y va a /fotos
//
// Seguridad: el pase es aleatorio (256 bits), de UN SOLO USO y dura un minuto; la ficha larga de
// la app nunca viaja en una dirección; el canje solo vale por HTTPS; la sesión que se abre es
// SIEMPRE nueva (identificador recién generado: no hay fijación de sesión); y si en ese navegador
// ya hay abierta la sesión de OTRA persona no se cambia a ciegas: se pregunta antes (evita que un
// enlace ajeno te cambie de cuenta).
//
// La sesión que sale de un pase NO es una sesión completa (W-1): la ficha de la app no caduca ni
// pasa por el segundo factor, así que quien tenga el móvil tendría la cuenta entera. Por eso:
//   - queda marcada como «desde la app», dura 12 horas y no se renueva;
//   - no entra en Administración ni cambia nada de Seguridad sin escribir la contraseña (ver
//     identidad_http.go);
//   - si la cuenta tiene segundo factor, el pase no entra directo: se pide el código;
//   - cada canje queda apuntado en los Avisos del usuario, y «Mis fotos» dice una vez con qué
//     cuenta se ha entrado (W-2).
package servidor

import (
	"errors"
	"net/http"
	"net/url"
	"strings"

	"hispanube/internal/entradaweb"
	"hispanube/internal/sesiones"
	"hispanube/internal/usuarios"
)

// apiWebEntradaHandler da a la app un pase de un solo uso para abrir la web ya dentro.
func (s *Servidor) apiWebEntradaHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	tokenID, _ := r.Context().Value(ctxTokenID).(int64)
	w.Header().Set("Cache-Control", "no-store")
	codigo, err := entradaweb.Crear(r.Context(), s.bd, u.ID, tokenID)
	if errors.Is(err, entradaweb.ErrDemasiados) {
		escribirJSON(w, http.StatusTooManyRequests, map[string]string{
			"error": "Has pedido abrir la web muchas veces seguidas. Espera un minuto y vuelve a probar."})
		return
	}
	if err != nil {
		s.registro.Error("crear pase de la app a la web", "error", err)
		escribirJSON(w, http.StatusInternalServerError, map[string]string{"error": "no se pudo preparar la entrada"})
		return
	}
	escribirJSON(w, http.StatusOK, map[string]any{
		"codigo":    codigo,
		"ruta":      "/entrar-movil?codigo=" + url.QueryEscape(codigo),
		"caduca_en": int(entradaweb.Duracion.Seconds()),
	})
}

// paseNoValido manda al acceso normal con un aviso suave (el pase caducó, ya se usó o no existe).
func (s *Servidor) paseNoValido(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, s.prefijo(r)+"/acceder?aviso=movil", http.StatusSeeOther)
}

// entrarMovilHandler canjea el pase que trae el navegador (GET) y abre la sesión web. Si en el
// navegador ya hay una sesión de OTRO usuario, no canjea todavía: enseña una pregunta, y el canje
// se hace al confirmar (POST, con su comprobación CSRF).
func (s *Servidor) entrarMovilHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	confirmado := r.Method == http.MethodPost
	codigo := ""
	if confirmado {
		_ = r.ParseForm()
		codigo = strings.TrimSpace(r.PostForm.Get("codigo"))
	} else {
		codigo = strings.TrimSpace(r.URL.Query().Get("codigo"))
	}
	ip := ipCliente(r)
	claveFreno := "entrar-movil:" + ip
	ctx := r.Context()

	// Solo por HTTPS: un pase que ha viajado en claro no se canjea (y se quema, por si acaso).
	if !esHTTPS(r) {
		_, _, _, _ = entradaweb.Canjear(ctx, s.bd, codigo)
		s.paseNoValido(w, r)
		return
	}
	if ok, _ := s.frenoIP.Permitido(claveFreno); !ok {
		s.paseNoValido(w, r)
		return
	}

	// ¿De quién es el pase? (sin consumirlo aún).
	usuarioID, ok, err := entradaweb.Consultar(ctx, s.bd, codigo)
	if err != nil {
		s.registro.Error("consultar pase de la app a la web", "error", err)
		http.Error(w, "error interno", http.StatusInternalServerError)
		return
	}
	if !ok {
		s.frenoIP.Fallo(claveFreno)
		s.paseNoValido(w, r)
		return
	}

	// Si este navegador ya tiene abierta la sesión de OTRA persona, preguntar antes de cambiarla.
	actual, sesionAbierta := s.sesionActual(r)
	if actual != nil && actual.ID != usuarioID && !confirmado {
		nuevo, _ := usuarios.ObtenerPorID(ctx, s.bd, usuarioID)
		if nuevo == nil {
			s.paseNoValido(w, r)
			return
		}
		s.render(w, r, "acceder.html", map[string]any{
			"Titulo":       "Entrar",
			"PaseMovil":    true,
			"PaseCodigo":   codigo,
			"PaseDe":       nuevo.Nombre,
			"SesionActual": actual.Nombre,
		})
		return
	}

	// Canje atómico (un solo uso): de aquí no pasan dos peticiones con el mismo pase.
	usuarioID, tokenID, ok, err := entradaweb.Canjear(ctx, s.bd, codigo)
	if err != nil {
		s.registro.Error("canjear pase de la app a la web", "error", err)
		http.Error(w, "error interno", http.StatusInternalServerError)
		return
	}
	if !ok {
		s.frenoIP.Fallo(claveFreno)
		s.paseNoValido(w, r)
		return
	}
	s.frenoIP.Exito(claveFreno)

	u, err := usuarios.ObtenerPorID(ctx, s.bd, usuarioID)
	if err != nil || u == nil || !u.Habilitado {
		s.paseNoValido(w, r)
		return
	}

	// El pase se ha canjeado: queda apuntado en los Avisos de la cuenta, con el día y la hora.
	s.registro.Info("pase de la app canjeado", "usuario", u.Usuario, "ip", ip)
	s.avisarEntradaApp(r, u, tokenID)

	valorCookie := s.cookieSesionActual(r)
	// Ya estaba dentro con esta misma cuenta y con una sesión normal (entró con su contraseña):
	// no hace falta otra sesión, directo a sus fotos.
	if actual != nil && actual.ID == u.ID && !sesionAbierta.DesdeApp() {
		sesiones.PonerSaludo(ctx, s.bd, valorCookie)
		http.Redirect(w, r, s.prefijo(r)+"/fotos", http.StatusSeeOther)
		return
	}
	// Había otra sesión en este navegador (la de otra persona, con el cambio ya confirmado, o una
	// anterior de la app de esta misma cuenta, que caduca pronto): se cierra antes de abrir la nueva.
	if actual != nil {
		_ = sesiones.Borrar(ctx, s.bd, valorCookie)
		http.SetCookie(w, s.cookie(r, cookieSesion, "", -1))
	}
	// Cuenta con segundo factor: el pase NO entra directo. Se pide el código y solo al acertarlo
	// se abre la sesión (que seguirá siendo «de la app»).
	if u.TotpActivo {
		pid := s.crearPendiente2FADe(u.ID, true)
		http.SetCookie(w, s.cookie(r, cookie2FA, pid, int(duracionPendiente2FA.Seconds())))
		s.render(w, r, "acceder.html", map[string]any{
			"Titulo": "Entrar",
			"Paso2":  true,
			"Aviso":  "Vienes de la app como " + u.Nombre + ". Tu cuenta tiene segundo factor: escribe el código para terminar de entrar.",
		})
		return
	}
	// Sesión NUEVA (identificador recién creado), marcada como «desde la app»: 12 horas, sin renovar.
	s.iniciarSesionDesdeApp(w, r, u, ip)
}

// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Handlers de acceso: entrar y salir. Con freno de fuerza bruta (IP + cuenta) y tiempo
// de respuesta parejo exista o no el usuario (no se puede adivinar qué cuentas hay).
package servidor

import (
	"context"
	"net/http"
	"strings"
	"time"

	"hispanube/internal/sesiones"
	"hispanube/internal/usuarios"
)

func (s *Servidor) accederFormHandler(w http.ResponseWriter, r *http.Request) {
	// Si ya está dentro, a sus fotos.
	if s.usuarioDeSesion(r) != nil {
		http.Redirect(w, r, s.prefijo(r)+"/fotos", http.StatusSeeOther)
		return
	}
	datos := map[string]any{
		"Titulo":          "Entrar",
		"Usuario_intento": "",
	}
	// Llega de un pase de la app que ya no vale (caducado, usado o desconocido): aviso suave.
	if r.URL.Query().Get("aviso") == "movil" {
		datos["Aviso"] = "No se ha podido entrar automáticamente desde la app (el pase dura un minuto y sirve una sola vez). " +
			"Vuelve a pulsar «Abrir la nube en el navegador» en la app, o entra aquí con tu usuario y contraseña."
	}
	s.render(w, r, "acceder.html", datos)
}

func (s *Servidor) accederHacerHandler(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	usuario := strings.TrimSpace(r.PostForm.Get("usuario"))
	contrasena := r.PostForm.Get("contrasena")
	ip := ipCliente(r)

	claveCuenta := claveCuentaIP(usuario, ip)

	// Tope global por cuenta (menor a): si la cuenta está «caliente» (muchos fallos recientes de
	// cualquier IP), retrasa un poco este intento. No bloquea.
	s.retrasaSiCuentaCaliente(r.Context(), usuario)

	errorVista := func() {
		s.render(w, r, "acceder.html", map[string]any{
			"Titulo":          "Entrar",
			"Error":           "Usuario o contraseña incorrectos.",
			"Usuario_intento": usuario,
		})
	}

	// Freno por IP y por cuenta+IP (fail-open: si algo va raro, deja pasar).
	if ok, falta := s.frenoIP.Permitido(ip); !ok {
		s.render(w, r, "acceder.html", map[string]any{
			"Titulo":          "Entrar",
			"Usuario_intento": usuario,
			"Error":           "Demasiados intentos. Prueba otra vez dentro de " + redondearMin(falta) + ".",
		})
		return
	}
	if ok, falta := s.frenoCuenta.Permitido(claveCuenta); !ok {
		s.render(w, r, "acceder.html", map[string]any{
			"Titulo":          "Entrar",
			"Usuario_intento": usuario,
			"Error":           "Demasiados intentos con ese usuario. Prueba otra vez dentro de " + redondearMin(falta) + ".",
		})
		return
	}

	ctx := r.Context()
	u, err := usuarios.ObtenerPorUsuario(ctx, s.bd, usuario)
	if err != nil {
		s.registro.Error("error al buscar usuario en el acceso", "error", err)
	}

	// Verificar SIEMPRE contra un hash (el real o uno de relleno) para que tarde lo mismo.
	hash := usuarios.HashRelleno()
	if u != nil {
		hash = u.Hash
	}
	valido, _ := usuarios.VerificarContrasena(hash, contrasena)

	if u == nil || !valido {
		s.frenoIP.Fallo(ip)
		s.frenoCuenta.Fallo(claveCuenta)
		s.frenoCuentaGlobal.Fallo(claveGlobal(usuario)) // tope global por cuenta (menor a)
		s.registro.Info("acceso fallido", "ip", ip, "usuario", usuarioParaRegistro(usuario, u != nil))
		errorVista()
		return
	}

	// Correcto: la cuenta+IP se limpia; la IP y el contador global solo se rebajan (N-6, menor a).
	s.frenoIP.Acierto(ip)
	s.frenoCuenta.Exito(claveCuenta)
	s.frenoCuentaGlobal.Acierto(claveGlobal(usuario))

	// Cuenta deshabilitada por el administrador: no puede entrar (aunque la contraseña sea buena).
	if !u.Habilitado {
		s.render(w, r, "acceder.html", map[string]any{
			"Titulo":          "Entrar",
			"Usuario_intento": usuario,
			"Error":           "Esta cuenta está deshabilitada. Habla con el administrador.",
		})
		return
	}

	// Si la cuenta tiene segundo factor, aún NO entra: se guarda el login a medias y se pide el
	// código TOTP en un segundo paso (la contraseña no vuelve a viajar).
	if u.TotpActivo {
		pid := s.crearPendiente2FA(u.ID)
		http.SetCookie(w, s.cookie(r, cookie2FA, pid, int(duracionPendiente2FA.Seconds())))
		s.render(w, r, "acceder.html", map[string]any{
			"Titulo": "Entrar",
			"Paso2":  true,
		})
		return
	}

	s.iniciarSesionYRedirigir(w, r, u, ip)
}

// iniciarSesionYRedirigir crea la sesión del usuario, pone la cookie y lo lleva a sus fotos.
func (s *Servidor) iniciarSesionYRedirigir(w http.ResponseWriter, r *http.Request, u *usuarios.Usuario, ip string) {
	id, err := sesiones.Crear(r.Context(), s.bd, u.ID)
	if err != nil {
		s.registro.Error("no se pudo crear la sesión", "error", err)
		http.Error(w, "error interno", http.StatusInternalServerError)
		return
	}
	http.SetCookie(w, s.cookie(r, cookieSesion, id, int(sesiones.Duracion.Seconds())))
	s.registro.Info("acceso correcto", "usuario", u.Usuario, "ip", ip)
	http.Redirect(w, r, s.prefijo(r)+"/fotos", http.StatusSeeOther)
}

func (s *Servidor) salirHandler(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(cookieSesion); err == nil {
		_ = sesiones.Borrar(r.Context(), s.bd, c.Value)
	}
	// Borrar la cookie.
	borrar := s.cookie(r, cookieSesion, "", -1)
	http.SetCookie(w, borrar)
	http.Redirect(w, r, s.prefijo(r)+"/acceder", http.StatusSeeOther)
}

// Tope global por cuenta (menor a): a partir de este número de fallos en una hora sumando TODAS
// las IP, cada intento de esa cuenta se retrasa (no se bloquea), para encarecer una ráfaga
// distribuida sin dejar nunca al dueño sin poder entrar.
const topeGlobalCuenta = 100
const retrasoGlobalCuenta = 2 * time.Second

func claveGlobal(usuario string) string { return "glob:" + strings.ToLower(strings.TrimSpace(usuario)) }

// retrasaSiCuentaCaliente duerme un poco (respetando el contexto) si la cuenta acumula demasiados
// fallos recientes de cualquier IP. Solo retrasa; nunca impide entrar.
func (s *Servidor) retrasaSiCuentaCaliente(ctx context.Context, usuario string) {
	if s.frenoCuentaGlobal.Fallos(claveGlobal(usuario)) >= topeGlobalCuenta {
		select {
		case <-time.After(retrasoGlobalCuenta):
		case <-ctx.Done():
		}
	}
}

// claveCuentaIP arma la clave del freno POR CUENTA Y POR IP (N-5). Antes el freno era solo por
// cuenta, así que alguien desde internet podía dejar a Carlos sin entrar llenando de fallos SU
// usuario. Atando el bloqueo a la cuenta+IP, un atacante solo se bloquea a sí mismo en su IP y el
// dueño sigue pudiendo entrar desde otra (p. ej. su casa). El freno por IP a secas sigue vivo.
func claveCuentaIP(usuario, ip string) string {
	return "cuenta:" + strings.ToLower(strings.TrimSpace(usuario)) + "|" + ip
}

// usuarioParaRegistro decide qué se escribe en el registro tras un acceso fallido (N-11): si la
// cuenta EXISTE, su nombre; si NO existe, no lo registramos tal cual (podría ser que el usuario
// tecleara su contraseña en la casilla del usuario). Así nunca cae una contraseña al registro.
func usuarioParaRegistro(usuario string, existe bool) string {
	if existe {
		return usuario
	}
	return "(cuenta inexistente)"
}

func redondearMin(d time.Duration) string {
	m := int(d.Minutes()) + 1
	if m <= 1 {
		return "un minuto"
	}
	return itoa(m) + " minutos"
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

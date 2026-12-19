// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Handlers de acceso: entrar y salir. Con freno de fuerza bruta (IP + cuenta) y tiempo
// de respuesta parejo exista o no el usuario (no se puede adivinar qué cuentas hay).
package servidor

import (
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
	s.render(w, r, "acceder.html", map[string]any{
		"Titulo":          "Entrar",
		"Usuario_intento": "",
	})
}

func (s *Servidor) accederHacerHandler(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	usuario := strings.TrimSpace(r.PostForm.Get("usuario"))
	contrasena := r.PostForm.Get("contrasena")
	ip := ipCliente(r)

	errorVista := func() {
		s.render(w, r, "acceder.html", map[string]any{
			"Titulo":          "Entrar",
			"Error":           "Usuario o contraseña incorrectos.",
			"Usuario_intento": usuario,
		})
	}

	// Freno por IP y por cuenta (fail-open: si algo va raro, deja pasar).
	if ok, falta := s.frenoIP.Permitido(ip); !ok {
		s.render(w, r, "acceder.html", map[string]any{
			"Titulo":          "Entrar",
			"Usuario_intento": usuario,
			"Error":           "Demasiados intentos. Prueba otra vez dentro de " + redondearMin(falta) + ".",
		})
		return
	}
	if ok, falta := s.frenoCuenta.Permitido("cuenta:" + strings.ToLower(usuario)); !ok {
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
		s.frenoCuenta.Fallo("cuenta:" + strings.ToLower(usuario))
		s.registro.Info("acceso fallido", "ip", ip, "usuario", usuario)
		errorVista()
		return
	}

	// Correcto: limpiar frenos.
	s.frenoIP.Exito(ip)
	s.frenoCuenta.Exito("cuenta:" + strings.ToLower(usuario))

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

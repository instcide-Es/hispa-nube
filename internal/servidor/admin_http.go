// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Panel de administración (solo para el usuario administrador): gestionar CUENTAS y GRUPOS
// desde la web, sin la consola. La comprobación de administrador se hace EN EL SERVIDOR en cada
// acción (no basta con ocultar el menú), todo pasa por CSRF (ver conCSRF) y hay un freno por IP
// para las acciones que cambian cosas. En español y con botones grandes.
package servidor

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"hispanube/internal/ajustes"
	"hispanube/internal/contrasenas"
	"hispanube/internal/grupos"
	"hispanube/internal/usuarios"
)

// conAdmin exige sesión válida Y que el usuario sea administrador. Un usuario normal que llame a
// mano a estas rutas recibe 403. Además frena por IP las peticiones que cambian estado.
func (s *Servidor) conAdmin(h http.HandlerFunc) http.Handler {
	return s.conAuth(func(w http.ResponseWriter, r *http.Request) {
		u := usuarioActual(r)
		if u == nil || !u.EsAdmin {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`<!doctype html><html lang="es"><meta charset="utf-8">` +
				`<body style="font-family:sans-serif;padding:2rem"><h1>No autorizado</h1>` +
				`<p>Esta parte es solo para el administrador.</p></body></html>`))
			return
		}
		// Con una sesión abierta desde la app no se entra en Administración: antes hay que
		// escribir la contraseña (y el segundo factor, si lo hay) en este navegador (W-1).
		if sesionDesdeApp(r) {
			s.pedirIdentidad(w, r)
			return
		}
		if esMetodoInseguro(r.Method) {
			if ok, falta := s.frenoAdmin.Permitido("admin:" + ipCliente(r)); !ok {
				http.Error(w, "Demasiadas acciones seguidas. Prueba otra vez dentro de "+redondearMin(falta)+".",
					http.StatusTooManyRequests)
				return
			}
		}
		h(w, r)
	})
}

// --- Página del panel ------------------------------------------------------------------------

type grupoVista struct {
	Grupo      grupos.Grupo
	Miembros   []grupos.Miembro
	NoMiembros []grupos.Miembro
}

// usuarioVista añade a cada usuario su uso de disco y su cuota (para mostrarlos en el panel).
type usuarioVista struct {
	U        usuarios.Usuario
	UsoMB    int64  // espacio usado en MB
	UsoGB    string // el mismo uso en GB, ya en texto y en español (p. ej. «3,15 GB»)
	CuotaMB  int    // cuota propia (0 = usa la del servidor)
	LimiteMB int64  // límite efectivo en MB (0 = sin límite)
	LimiteGB string // el límite en GB en texto (vacío = sin límite)
}

// gbTexto pasa un tamaño en MB a «X,XX GB» en español (coma decimal). Pensado para enseñar el
// espacio de un vistazo (Carlos lo quería en GB), guardando el detalle en MB para quien lo mire.
func gbTexto(mb int64) string {
	gb := float64(mb) / 1024.0
	return strings.Replace(strconv.FormatFloat(gb, 'f', 2, 64), ".", ",", 1) + " GB"
}

func (s *Servidor) adminPaginaHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	lista, err := usuarios.Listar(ctx, s.bd)
	if err != nil {
		s.registro.Error("listar usuarios (admin)", "error", err)
		http.Error(w, "error interno", http.StatusInternalServerError)
		return
	}
	gs, err := grupos.Listar(ctx, s.bd)
	if err != nil {
		s.registro.Error("listar grupos (admin)", "error", err)
		http.Error(w, "error interno", http.StatusInternalServerError)
		return
	}
	var vistas []grupoVista
	for _, g := range gs {
		miembros, _ := grupos.Miembros(ctx, s.bd, g.ID)
		noMiembros, _ := grupos.NoMiembros(ctx, s.bd, g.ID)
		vistas = append(vistas, grupoVista{Grupo: g, Miembros: miembros, NoMiembros: noMiembros})
	}
	var usuariosVista []usuarioVista
	for _, u := range lista {
		uu := u
		uso := s.usoTotalBytes(ctx, u.ID)
		usoMB := uso / (1024 * 1024)
		limiteMB := s.cuotaBytes(&uu) / (1024 * 1024)
		limiteGB := ""
		if limiteMB > 0 {
			limiteGB = gbTexto(limiteMB)
		}
		usuariosVista = append(usuariosVista, usuarioVista{
			U:        uu,
			UsoMB:    usoMB,
			UsoGB:    gbTexto(usoMB),
			CuotaMB:  u.CuotaMB,
			LimiteMB: limiteMB,
			LimiteGB: limiteGB,
		})
	}
	s.render(w, r, "admin.html", map[string]any{
		"Titulo":        "Administración",
		"Usuarios":      usuariosVista,
		"Grupos":        vistas,
		"Aviso":         r.URL.Query().Get("msg"),
		"Error":         r.URL.Query().Get("err"),
		"YoID":          usuarioActual(r).ID,
		"LargoMin":      contrasenas.LargoMinimo,
		"PapeleraDias":  ajustes.Entero(ctx, s.bd, ajustes.PapeleraDias, 30),
		"Exigir2FA":     ajustes.Bool(ctx, s.bd, ajustes.Exigir2FA),
		"VersionesMax":  ajustes.Entero(ctx, s.bd, ajustes.VersionesMax, 10),
		"VersionesDias": ajustes.Entero(ctx, s.bd, ajustes.VersionesDias, 90),
	})
}

// volverAlPanel redirige al panel con un mensaje (aviso) o un error.
func (s *Servidor) volverAlPanel(w http.ResponseWriter, r *http.Request, msg, err string) {
	destino := s.prefijo(r) + "/admin"
	q := url.Values{}
	if err != "" {
		q.Set("err", err)
	} else if msg != "" {
		q.Set("msg", msg)
	}
	if len(q) > 0 {
		destino += "?" + q.Encode()
	}
	http.Redirect(w, r, destino, http.StatusSeeOther)
}

func idDeRutaAdmin(r *http.Request) int64 {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id
}

// --- Cuentas ---------------------------------------------------------------------------------

func (s *Servidor) adminCrearUsuarioHandler(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	usuario := strings.TrimSpace(r.PostForm.Get("usuario"))
	nombre := strings.TrimSpace(r.PostForm.Get("nombre"))
	contrasena := r.PostForm.Get("contrasena")
	admin := r.PostForm.Get("es_admin") == "si"
	if nombre == "" {
		nombre = usuario
	}
	if usuario == "" {
		s.volverAlPanel(w, r, "", "El nombre de acceso no puede estar vacío.")
		return
	}
	if err := contrasenas.Validar(usuario, contrasena); err != nil {
		s.volverAlPanel(w, r, "", err.Error())
		return
	}
	if err := usuarios.Crear(r.Context(), s.bd, usuario, nombre, contrasena, admin); err != nil {
		s.volverAlPanel(w, r, "", err.Error())
		return
	}
	s.registro.Info("admin: usuario creado", "por", usuarioActual(r).Usuario, "nuevo", usuario, "admin", admin)
	s.volverAlPanel(w, r, "Cuenta «"+usuario+"» creada.", "")
}

func (s *Servidor) adminAdminUsuarioHandler(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	id := idDeRutaAdmin(r)
	quiere := r.PostForm.Get("valor") == "si"
	yo := usuarioActual(r)
	if !quiere {
		// No dejar que un administrador se quite el administrador a sí mismo ni que quede
		// la nube sin ningún administrador.
		if id == yo.ID {
			s.volverAlPanel(w, r, "", "No puedes quitarte a ti mismo el administrador.")
			return
		}
		if n, _ := usuarios.ContarAdmins(r.Context(), s.bd); n <= 1 {
			s.volverAlPanel(w, r, "", "Tiene que quedar al menos un administrador.")
			return
		}
	}
	if err := usuarios.EstablecerAdmin(r.Context(), s.bd, id, quiere); err != nil {
		s.volverAlPanel(w, r, "", "No se pudo cambiar el administrador.")
		return
	}
	s.volverAlPanel(w, r, "Permisos de administrador actualizados.", "")
}

func (s *Servidor) adminHabilitarUsuarioHandler(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	id := idDeRutaAdmin(r)
	habilitar := r.PostForm.Get("valor") == "si"
	yo := usuarioActual(r)
	if !habilitar {
		if id == yo.ID {
			s.volverAlPanel(w, r, "", "No puedes deshabilitar tu propia cuenta.")
			return
		}
		// Si el que se deshabilita es administrador, que no quede la nube sin ninguno.
		u, _ := usuarios.ObtenerPorID(r.Context(), s.bd, id)
		if u != nil && u.EsAdmin {
			if n, _ := usuarios.ContarAdmins(r.Context(), s.bd); n <= 1 {
				s.volverAlPanel(w, r, "", "Tiene que quedar al menos un administrador habilitado.")
				return
			}
		}
	}
	if err := usuarios.EstablecerHabilitado(r.Context(), s.bd, id, habilitar); err != nil {
		s.volverAlPanel(w, r, "", "No se pudo cambiar el estado de la cuenta.")
		return
	}
	estado := "habilitada"
	if !habilitar {
		estado = "deshabilitada"
		// EstablecerHabilitado ya borró sesiones y revocó fichas de app en la base; aquí vaciamos
		// además la caché DAV en memoria de ese usuario para que el corte sea inmediato (N-1).
		s.davCacheLimpiarUsuario(id)
	}
	s.volverAlPanel(w, r, "Cuenta "+estado+".", "")
}

func (s *Servidor) adminResetUsuarioHandler(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	id := idDeRutaAdmin(r)
	nueva := r.PostForm.Get("contrasena")
	u, err := usuarios.ObtenerPorID(r.Context(), s.bd, id)
	if err != nil || u == nil {
		s.volverAlPanel(w, r, "", "No se encontró la cuenta.")
		return
	}
	if err := contrasenas.Validar(u.Usuario, nueva); err != nil {
		s.volverAlPanel(w, r, "", err.Error())
		return
	}
	if err := usuarios.RestablecerContrasena(r.Context(), s.bd, id, nueva); err != nil {
		s.volverAlPanel(w, r, "", "No se pudo cambiar la contraseña.")
		return
	}
	// Cambiar la contraseña cerró sesiones y revocó fichas/contraseñas de app en la base; vaciamos
	// también la caché DAV en memoria de ese usuario para que el corte sea inmediato (N-2).
	s.davCacheLimpiarUsuario(id)
	s.registro.Info("admin: contraseña restablecida", "por", usuarioActual(r).Usuario, "cuenta", u.Usuario)
	s.volverAlPanel(w, r, "Contraseña de «"+u.Usuario+"» cambiada.", "")
}

// adminNombreUsuarioHandler cambia el «nombre a mostrar» de una cuenta (lo que se ve en la barra y
// en el saludo). Útil, p. ej., para que «carlos» salga como «Carlos». No toca el nombre de acceso.
func (s *Servidor) adminNombreUsuarioHandler(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	id := idDeRutaAdmin(r)
	nombre := strings.TrimSpace(r.PostForm.Get("nombre"))
	if nombre == "" {
		s.volverAlPanel(w, r, "", "El nombre a mostrar no puede estar vacío.")
		return
	}
	if err := usuarios.EstablecerNombre(r.Context(), s.bd, id, nombre); err != nil {
		s.volverAlPanel(w, r, "", "No se pudo cambiar el nombre a mostrar.")
		return
	}
	s.volverAlPanel(w, r, "Nombre a mostrar actualizado.", "")
}

func (s *Servidor) adminCuotaUsuarioHandler(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	id := idDeRutaAdmin(r)
	mb, err := strconv.Atoi(strings.TrimSpace(r.PostForm.Get("cuota_mb")))
	if err != nil || mb < 0 {
		s.volverAlPanel(w, r, "", "La cuota debe ser un número de MB (0 = usar el valor por defecto).")
		return
	}
	if err := usuarios.EstablecerCuota(r.Context(), s.bd, id, mb); err != nil {
		s.volverAlPanel(w, r, "", "No se pudo cambiar la cuota.")
		return
	}
	s.volverAlPanel(w, r, "Cuota actualizada.", "")
}

func (s *Servidor) adminEliminarUsuarioHandler(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	id := idDeRutaAdmin(r)
	yo := usuarioActual(r)
	if id == yo.ID {
		s.volverAlPanel(w, r, "", "No puedes eliminar tu propia cuenta.")
		return
	}
	if r.PostForm.Get("confirmar") != "si" {
		s.volverAlPanel(w, r, "", "Para eliminar una cuenta hay que marcar la casilla de confirmación.")
		return
	}
	u, err := usuarios.ObtenerPorID(r.Context(), s.bd, id)
	if err != nil || u == nil {
		s.volverAlPanel(w, r, "", "No se encontró la cuenta.")
		return
	}
	if u.EsAdmin {
		if n, _ := usuarios.ContarAdmins(r.Context(), s.bd); n <= 1 {
			s.volverAlPanel(w, r, "", "Tiene que quedar al menos un administrador.")
			return
		}
	}
	// Elimina la cuenta y sus filas (fotos, sesiones, tokens, grupos) en cascada. Los ficheros
	// ORIGINALES de sus fotos NO se borran del disco: quedan guardados (se avisa en la página).
	if err := usuarios.Eliminar(r.Context(), s.bd, id); err != nil {
		s.volverAlPanel(w, r, "", "No se pudo eliminar la cuenta.")
		return
	}
	s.registro.Info("admin: usuario eliminado", "por", yo.Usuario, "cuenta", u.Usuario)
	s.volverAlPanel(w, r, "Cuenta «"+u.Usuario+"» eliminada. Sus archivos originales siguen guardados en el disco.", "")
}

// --- Grupos ----------------------------------------------------------------------------------

func (s *Servidor) adminCrearGrupoHandler(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	nombre := r.PostForm.Get("nombre")
	if _, err := grupos.Crear(r.Context(), s.bd, nombre); err != nil {
		s.volverAlPanel(w, r, "", err.Error())
		return
	}
	s.volverAlPanel(w, r, "Grupo creado.", "")
}

func (s *Servidor) adminRenombrarGrupoHandler(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	if err := grupos.Renombrar(r.Context(), s.bd, idDeRutaAdmin(r), r.PostForm.Get("nombre")); err != nil {
		s.volverAlPanel(w, r, "", err.Error())
		return
	}
	s.volverAlPanel(w, r, "Grupo renombrado.", "")
}

func (s *Servidor) adminBorrarGrupoHandler(w http.ResponseWriter, r *http.Request) {
	if err := grupos.Borrar(r.Context(), s.bd, idDeRutaAdmin(r)); err != nil {
		s.volverAlPanel(w, r, "", "No se pudo borrar el grupo.")
		return
	}
	s.volverAlPanel(w, r, "Grupo borrado.", "")
}

func (s *Servidor) adminAnadirAGrupoHandler(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	usuarioID, _ := strconv.ParseInt(r.PostForm.Get("usuario_id"), 10, 64)
	if err := grupos.Asignar(r.Context(), s.bd, idDeRutaAdmin(r), usuarioID); err != nil {
		s.volverAlPanel(w, r, "", "No se pudo añadir al grupo.")
		return
	}
	s.volverAlPanel(w, r, "Persona añadida al grupo.", "")
}

func (s *Servidor) adminQuitarDeGrupoHandler(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	usuarioID, _ := strconv.ParseInt(r.PostForm.Get("usuario_id"), 10, 64)
	if err := grupos.Quitar(r.Context(), s.bd, idDeRutaAdmin(r), usuarioID); err != nil {
		s.volverAlPanel(w, r, "", "No se pudo quitar del grupo.")
		return
	}
	s.volverAlPanel(w, r, "Persona quitada del grupo.", "")
}

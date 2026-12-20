// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Agenda en la WEB: ver y editar (básico) contactos y calendario, exportar/importar .vcf/.ics, y
// gestionar las contraseñas de aplicación. La sincronización de verdad con el móvil va por
// CardDAV/CalDAV (ver dav_http.go); esta web es para mirar y como red de seguridad del export.
package servidor

import (
	"context"
	"net/http"
	"strings"

	"hispanube/internal/agenda"
	"hispanube/internal/contrasenasapp"
	"hispanube/internal/usuarios"
)

// agendaCabeNuevo dice si un objeto NUEVO de agenda (contacto/evento) de «tam» bytes cabe: por
// debajo del tope de número por usuario y de la cuota de espacio (N-22).
func (s *Servidor) agendaCabeNuevo(ctx context.Context, u *usuarios.Usuario, tam int) bool {
	if agenda.ContarObjetosDeUsuario(ctx, s.bd, u.ID) >= maxObjetosAgenda {
		return false
	}
	return !s.cuotaSupera(ctx, u, int64(tam))
}

// agendaHaySitio es agendaCabeNuevo para las rutas DAV: si no cabe, responde 507 y devuelve false.
func (s *Servidor) agendaHaySitio(w http.ResponseWriter, ctx context.Context, u *usuarios.Usuario, tam int) bool {
	if s.agendaCabeNuevo(ctx, u, tam) {
		return true
	}
	http.Error(w, "no hay sitio para más contactos o eventos (límite alcanzado)", http.StatusInsufficientStorage)
	return false
}

// --- Helpers de colecciones por defecto ------------------------------------------------------

func (s *Servidor) libretaDe(r *http.Request, u *usuarios.Usuario) *agenda.Libreta {
	_ = agenda.AsegurarColecciones(r.Context(), s.bd, u.ID)
	l, _ := agenda.LibretaPorSlug(r.Context(), s.bd, u.ID, "principal")
	return l
}

func (s *Servidor) calendarioDe(r *http.Request, u *usuarios.Usuario) *agenda.Calendario {
	_ = agenda.AsegurarColecciones(r.Context(), s.bd, u.ID)
	c, _ := agenda.CalendarioPorSlug(r.Context(), s.bd, u.ID, "principal")
	return c
}

// --- Contactos --------------------------------------------------------------------------------

func (s *Servidor) contactosPaginaHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	lib := s.libretaDe(r, u)
	cs, _ := agenda.ListarContactos(r.Context(), s.bd, lib.ID)
	s.render(w, r, "contactos.html", map[string]any{
		"Titulo":    "Contactos",
		"Contactos": cs,
		"Num":       len(cs),
		"Mensaje":   r.URL.Query().Get("msg"),
	})
}

func (s *Servidor) contactoNuevoFormHandler(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "contacto_editar.html", map[string]any{
		"Titulo": "Nuevo contacto",
		"Accion": s.prefijo(r) + "/contactos/nuevo",
		"Nuevo":  true,
	})
}

func (s *Servidor) contactoNuevoGuardarHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	lib := s.libretaDe(r, u)
	_ = r.ParseForm()
	uid := agenda.NuevoUID("contacto")
	datos := agenda.ConstruirVCard(uid,
		strings.TrimSpace(r.PostForm.Get("nombre")),
		strings.TrimSpace(r.PostForm.Get("apellidos")),
		strings.TrimSpace(r.PostForm.Get("telefono")),
		strings.TrimSpace(r.PostForm.Get("correo")),
		strings.TrimSpace(r.PostForm.Get("notas")))
	if len(datos) > topeObjetoAgenda {
		http.Error(w, "el contacto es demasiado grande", http.StatusRequestEntityTooLarge)
		return
	}
	if !s.agendaCabeNuevo(r.Context(), u, len(datos)) {
		http.Error(w, "no hay sitio para más contactos o eventos (límite alcanzado)", http.StatusInsufficientStorage)
		return
	}
	if _, err := agenda.GuardarContacto(r.Context(), s.bd, lib, uid+".vcf", datos); err != nil {
		s.registro.Error("guardar contacto web", "error", err)
		http.Error(w, "no se pudo guardar", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, s.prefijo(r)+"/contactos?msg="+urlMsg("Contacto guardado."), http.StatusSeeOther)
}

func (s *Servidor) contactoEditarFormHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	id := atoi64(r.PathValue("id"))
	o, _ := agenda.ContactoPorID(r.Context(), s.bd, u.ID, id)
	if o == nil || o.Borrado {
		http.Error(w, "no encontrado", http.StatusNotFound)
		return
	}
	nombre, apellidos, tel, correo, notas := agenda.CamposContacto(o.Datos)
	s.render(w, r, "contacto_editar.html", map[string]any{
		"Titulo":    "Editar contacto",
		"Accion":    s.prefijo(r) + "/contactos/" + r.PathValue("id") + "/editar",
		"ID":        o.ID,
		"Nombre":    nombre,
		"Apellidos": apellidos,
		"Telefono":  tel,
		"Correo":    correo,
		"Notas":     notas,
	})
}

func (s *Servidor) contactoEditarGuardarHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	id := atoi64(r.PathValue("id"))
	lib := s.libretaDe(r, u)
	o, _ := agenda.ContactoPorID(r.Context(), s.bd, u.ID, id)
	if o == nil || o.Borrado {
		http.Error(w, "no encontrado", http.StatusNotFound)
		return
	}
	_ = r.ParseForm()
	datos := agenda.ConstruirVCard(o.UID,
		strings.TrimSpace(r.PostForm.Get("nombre")),
		strings.TrimSpace(r.PostForm.Get("apellidos")),
		strings.TrimSpace(r.PostForm.Get("telefono")),
		strings.TrimSpace(r.PostForm.Get("correo")),
		strings.TrimSpace(r.PostForm.Get("notas")))
	if len(datos) > topeObjetoAgenda {
		http.Error(w, "el contacto es demasiado grande", http.StatusRequestEntityTooLarge)
		return
	}
	if _, err := agenda.GuardarContacto(r.Context(), s.bd, lib, o.NombreFichero, datos); err != nil {
		http.Error(w, "no se pudo guardar", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, s.prefijo(r)+"/contactos?msg="+urlMsg("Contacto actualizado."), http.StatusSeeOther)
}

func (s *Servidor) contactoBorrarHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	id := atoi64(r.PathValue("id"))
	lib := s.libretaDe(r, u)
	o, _ := agenda.ContactoPorID(r.Context(), s.bd, u.ID, id)
	if o == nil || o.Borrado {
		http.Error(w, "no encontrado", http.StatusNotFound)
		return
	}
	_ = agenda.BorrarContacto(r.Context(), s.bd, lib, o.NombreFichero)
	http.Redirect(w, r, s.prefijo(r)+"/contactos?msg="+urlMsg("Contacto borrado."), http.StatusSeeOther)
}

func (s *Servidor) contactosExportarHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	lib := s.libretaDe(r, u)
	datos, err := agenda.ExportarContactos(r.Context(), s.bd, lib.ID)
	if err != nil {
		http.Error(w, "error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/vcard; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="contactos.vcf"`)
	_, _ = w.Write([]byte(datos))
}

func (s *Servidor) contactosImportarHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	lib := s.libretaDe(r, u)
	datos, ok := s.leerFicheroSubido(w, r, "fichero", 16<<20)
	if !ok {
		return
	}
	// N-22: respetar el tope de tamaño por objeto (saltar los enormes) y el de número/cuota (parar).
	base := agenda.ContarObjetosDeUsuario(r.Context(), s.bd, u.ID)
	var n int
	for _, v := range agenda.SepararVCards(datos) {
		if len(v) > topeObjetoAgenda {
			continue
		}
		if base+n >= maxObjetosAgenda || s.cuotaSupera(r.Context(), u, int64(len(v))) {
			break
		}
		if _, err := agenda.ImportarContacto(r.Context(), s.bd, lib, v); err == nil {
			n++
		}
	}
	http.Redirect(w, r, s.prefijo(r)+"/contactos?msg="+urlMsg(itoa(n)+" contactos importados."), http.StatusSeeOther)
}

// --- Calendario -------------------------------------------------------------------------------

func (s *Servidor) calendarioPaginaHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	cal := s.calendarioDe(r, u)
	es, _ := agenda.ListarEventos(r.Context(), s.bd, cal.ID)
	s.render(w, r, "calendario.html", map[string]any{
		"Titulo":  "Calendario",
		"Eventos": es,
		"Num":     len(es),
		"Mensaje": r.URL.Query().Get("msg"),
	})
}

func (s *Servidor) eventoNuevoFormHandler(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "evento_editar.html", map[string]any{
		"Titulo": "Nuevo evento",
		"Accion": s.prefijo(r) + "/calendario/nuevo",
		"Nuevo":  true,
	})
}

func (s *Servidor) eventoNuevoGuardarHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	cal := s.calendarioDe(r, u)
	_ = r.ParseForm()
	uid := agenda.NuevoUID("evento")
	datos := agenda.ConstruirVEvento(uid,
		strings.TrimSpace(r.PostForm.Get("resumen")),
		strings.TrimSpace(r.PostForm.Get("inicio")),
		strings.TrimSpace(r.PostForm.Get("fin")),
		strings.TrimSpace(r.PostForm.Get("descripcion")))
	if len(datos) > topeObjetoAgenda {
		http.Error(w, "el evento es demasiado grande", http.StatusRequestEntityTooLarge)
		return
	}
	if !s.agendaCabeNuevo(r.Context(), u, len(datos)) {
		http.Error(w, "no hay sitio para más contactos o eventos (límite alcanzado)", http.StatusInsufficientStorage)
		return
	}
	if _, err := agenda.GuardarEvento(r.Context(), s.bd, cal, uid+".ics", datos); err != nil {
		http.Error(w, "no se pudo guardar", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, s.prefijo(r)+"/calendario?msg="+urlMsg("Evento guardado."), http.StatusSeeOther)
}

func (s *Servidor) eventoEditarFormHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	id := atoi64(r.PathValue("id"))
	o, _ := agenda.EventoPorID(r.Context(), s.bd, u.ID, id)
	if o == nil || o.Borrado {
		http.Error(w, "no encontrado", http.StatusNotFound)
		return
	}
	resumen, inicio, fin, desc, todo := agenda.CamposEvento(o.Datos)
	s.render(w, r, "evento_editar.html", map[string]any{
		"Titulo":      "Editar evento",
		"Accion":      s.prefijo(r) + "/calendario/" + r.PathValue("id") + "/editar",
		"ID":          o.ID,
		"Resumen":     resumen,
		"Inicio":      inicio,
		"Fin":         fin,
		"Descripcion": desc,
		"TodoDia":     todo,
	})
}

func (s *Servidor) eventoEditarGuardarHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	id := atoi64(r.PathValue("id"))
	cal := s.calendarioDe(r, u)
	o, _ := agenda.EventoPorID(r.Context(), s.bd, u.ID, id)
	if o == nil || o.Borrado {
		http.Error(w, "no encontrado", http.StatusNotFound)
		return
	}
	_ = r.ParseForm()
	datos := agenda.ConstruirVEvento(o.UID,
		strings.TrimSpace(r.PostForm.Get("resumen")),
		strings.TrimSpace(r.PostForm.Get("inicio")),
		strings.TrimSpace(r.PostForm.Get("fin")),
		strings.TrimSpace(r.PostForm.Get("descripcion")))
	if len(datos) > topeObjetoAgenda {
		http.Error(w, "el evento es demasiado grande", http.StatusRequestEntityTooLarge)
		return
	}
	if _, err := agenda.GuardarEvento(r.Context(), s.bd, cal, o.NombreFichero, datos); err != nil {
		http.Error(w, "no se pudo guardar", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, s.prefijo(r)+"/calendario?msg="+urlMsg("Evento actualizado."), http.StatusSeeOther)
}

func (s *Servidor) eventoBorrarHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	id := atoi64(r.PathValue("id"))
	cal := s.calendarioDe(r, u)
	o, _ := agenda.EventoPorID(r.Context(), s.bd, u.ID, id)
	if o == nil || o.Borrado {
		http.Error(w, "no encontrado", http.StatusNotFound)
		return
	}
	_ = agenda.BorrarEvento(r.Context(), s.bd, cal, o.NombreFichero)
	http.Redirect(w, r, s.prefijo(r)+"/calendario?msg="+urlMsg("Evento borrado."), http.StatusSeeOther)
}

func (s *Servidor) calendarioExportarHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	cal := s.calendarioDe(r, u)
	datos, err := agenda.ExportarCalendario(r.Context(), s.bd, cal.ID)
	if err != nil {
		http.Error(w, "error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="calendario.ics"`)
	_, _ = w.Write([]byte(datos))
}

func (s *Servidor) calendarioImportarHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	cal := s.calendarioDe(r, u)
	datos, ok := s.leerFicheroSubido(w, r, "fichero", 16<<20)
	if !ok {
		return
	}
	base := agenda.ContarObjetosDeUsuario(r.Context(), s.bd, u.ID)
	var n int
	for _, v := range agenda.SepararVEventos(datos) {
		if len(v) > topeObjetoAgenda {
			continue
		}
		if base+n >= maxObjetosAgenda || s.cuotaSupera(r.Context(), u, int64(len(v))) {
			break
		}
		if _, err := agenda.ImportarEvento(r.Context(), s.bd, cal, v); err == nil {
			n++
		}
	}
	http.Redirect(w, r, s.prefijo(r)+"/calendario?msg="+urlMsg(itoa(n)+" eventos importados."), http.StatusSeeOther)
}

// --- Contraseñas de aplicación (en la página de Seguridad) -----------------------------------

func (s *Servidor) appPassCrearHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	_ = r.ParseForm()
	nombre := strings.TrimSpace(r.PostForm.Get("nombre"))
	clara, err := contrasenasapp.Crear(r.Context(), s.bd, u.ID, nombre)
	if err != nil {
		s.render(w, r, "seguridad.html", s.datosSeguridad(r, u, nil, "", "No se pudo crear la contraseña de aplicación."))
		return
	}
	s.registro.Info("contraseña de aplicación creada", "usuario", u.Usuario)
	d := s.datosSeguridad(r, u, nil, "", "")
	d["AppPassNueva"] = clara
	d["AppPassNombre"] = nombre
	s.render(w, r, "seguridad.html", d)
}

func (s *Servidor) appPassRevocarHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	id := atoi64(r.PathValue("id"))
	_ = contrasenasapp.Revocar(r.Context(), s.bd, u.ID, id)
	s.davCacheLimpiar() // corte inmediato: el dispositivo revocado deja de sincronizar ya
	http.Redirect(w, r, s.prefijo(r)+"/seguridad?msg="+urlMsg("Contraseña de aplicación revocada."), http.StatusSeeOther)
}

// --- Utilidades -------------------------------------------------------------------------------

// leerFicheroSubido lee un fichero de un formulario multipart. Devuelve (contenido, true) o escribe
// un error y devuelve (_, false).
func (s *Servidor) leerFicheroSubido(w http.ResponseWriter, r *http.Request, campo string, tope int64) (string, bool) {
	if err := r.ParseMultipartForm(tope); err != nil {
		http.Error(w, "no se pudo leer el fichero", http.StatusBadRequest)
		return "", false
	}
	f, _, err := r.FormFile(campo)
	if err != nil {
		http.Error(w, "falta el fichero", http.StatusBadRequest)
		return "", false
	}
	defer f.Close()
	b := make([]byte, 0, 64<<10)
	buf := make([]byte, 32<<10)
	var total int64
	for {
		n, err := f.Read(buf)
		if n > 0 {
			total += int64(n)
			if total > tope {
				http.Error(w, "fichero demasiado grande", http.StatusRequestEntityTooLarge)
				return "", false
			}
			b = append(b, buf[:n]...)
		}
		if err != nil {
			break
		}
	}
	return string(b), true
}

func atoi64(s string) int64 {
	var n int64
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0
		}
		n = n*10 + int64(c-'0')
	}
	return n
}

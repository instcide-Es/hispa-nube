// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Métodos DAV (PROPFIND, REPORT, GET, PUT, DELETE, PROPPATCH) y los constructores de propiedades
// por tipo de recurso. Ver dav_http.go (enrutado y autenticación) y dav_xml.go (XML).
package servidor

import (
	"context"
	"io"
	"net/http"
	"sort"
	"strings"

	"hispanube/internal/agenda"
	"hispanube/internal/usuarios"
)

// --- Hrefs ------------------------------------------------------------------------------------

func hrefColeccion(base, clase, usuario, slug string) string {
	return base + "/" + clase + "/" + usuario + "/" + slug + "/"
}
func hrefObjeto(base, clase, usuario, slug, fichero string) string {
	return base + "/" + clase + "/" + usuario + "/" + slug + "/" + fichero
}

// ficheroDeHref saca el último segmento (el nombre de recurso) de un href de multiget.
func ficheroDeHref(href string) string {
	href = strings.TrimRight(href, "/")
	if i := strings.LastIndexByte(href, '/'); i >= 0 {
		return href[i+1:]
	}
	return href
}

// --- Emisión de propiedades -------------------------------------------------------------------

func clavesOrdenadas(m map[string]string) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

// emitir produce el XML de las propiedades pedidas que están en «mapa», y la lista de las que no
// (para el propstat 404). Con allprop se emiten todas las de «mapa».
func emitir(ps propsPedidas, mapa map[string]string) (string, []string) {
	var ok strings.Builder
	var nf []string
	if ps.allprop {
		for _, k := range clavesOrdenadas(mapa) {
			ok.WriteString(mapa[k])
		}
		return ok.String(), nil
	}
	for n := range ps.nombres {
		if v, hay := mapa[n]; hay {
			ok.WriteString(v)
		} else {
			nf = append(nf, "<d:"+n+"/>")
		}
	}
	return ok.String(), nf
}

const privilegios = `<d:current-user-privilege-set>` +
	`<d:privilege><d:read/></d:privilege><d:privilege><d:write/></d:privilege>` +
	`<d:privilege><d:write-content/></d:privilege><d:privilege><d:write-properties/></d:privilege>` +
	`<d:privilege><d:bind/></d:privilege><d:privilege><d:unbind/></d:privilege>` +
	`<d:privilege><d:all/></d:privilege></d:current-user-privilege-set>`

const reportesContactos = `<d:supported-report-set>` +
	`<d:supported-report><d:report><d:sync-collection/></d:report></d:supported-report>` +
	`<d:supported-report><d:report><card:addressbook-multiget/></d:report></d:supported-report>` +
	`<d:supported-report><d:report><card:addressbook-query/></d:report></d:supported-report>` +
	`</d:supported-report-set>`

const reportesCalendario = `<d:supported-report-set>` +
	`<d:supported-report><d:report><d:sync-collection/></d:report></d:supported-report>` +
	`<d:supported-report><d:report><cal:calendar-multiget/></d:report></d:supported-report>` +
	`<d:supported-report><d:report><cal:calendar-query/></d:report></d:supported-report>` +
	`</d:supported-report-set>`

func (s *Servidor) propsRaiz(ps propsPedidas, base string, u *usuarios.Usuario) (string, []string) {
	mapa := map[string]string{
		"resourcetype":           `<d:resourcetype><d:collection/></d:resourcetype>`,
		"displayname":            `<d:displayname>Hispa Nube</d:displayname>`,
		"current-user-principal": `<d:current-user-principal><d:href>` + escXML(base+"/p/"+u.Usuario+"/") + `</d:href></d:current-user-principal>`,
	}
	return emitir(ps, mapa)
}

func (s *Servidor) propsPrincipal(ps propsPedidas, base string, u *usuarios.Usuario) (string, []string) {
	href := escXML(base + "/p/" + u.Usuario + "/")
	mapa := map[string]string{
		"resourcetype":           `<d:resourcetype><d:collection/><d:principal/></d:resourcetype>`,
		"displayname":            `<d:displayname>` + escXML(u.Nombre) + `</d:displayname>`,
		"current-user-principal": `<d:current-user-principal><d:href>` + href + `</d:href></d:current-user-principal>`,
		"principal-url":          `<d:principal-URL><d:href>` + href + `</d:href></d:principal-URL>`,
		"addressbook-home-set":   `<card:addressbook-home-set><d:href>` + escXML(base+"/co/"+u.Usuario+"/") + `</d:href></card:addressbook-home-set>`,
		"calendar-home-set":      `<cal:calendar-home-set><d:href>` + escXML(base+"/ca/"+u.Usuario+"/") + `</d:href></cal:calendar-home-set>`,
	}
	return emitir(ps, mapa)
}

func (s *Servidor) propsHome(ps propsPedidas, base string, u *usuarios.Usuario, nombre string) (string, []string) {
	mapa := map[string]string{
		"resourcetype":           `<d:resourcetype><d:collection/></d:resourcetype>`,
		"displayname":            `<d:displayname>` + escXML(nombre) + `</d:displayname>`,
		"current-user-principal": `<d:current-user-principal><d:href>` + escXML(base+"/p/"+u.Usuario+"/") + `</d:href></d:current-user-principal>`,
	}
	return emitir(ps, mapa)
}

func (s *Servidor) propsLibreta(ps propsPedidas, l *agenda.Libreta) (string, []string) {
	mapa := map[string]string{
		"resourcetype":               `<d:resourcetype><d:collection/><card:addressbook/></d:resourcetype>`,
		"displayname":                `<d:displayname>` + escXML(l.Nombre) + `</d:displayname>`,
		"getctag":                    `<cs:getctag>` + itoa(int(l.SyncSeq)) + `</cs:getctag>`,
		"sync-token":                 `<d:sync-token>` + escXML(syncToken(l.SyncSeq)) + `</d:sync-token>`,
		"supported-report-set":       reportesContactos,
		"current-user-privilege-set": privilegios,
		"addressbook-description":    `<card:addressbook-description>` + escXML(l.Nombre) + `</card:addressbook-description>`,
		"supported-address-data":     `<card:supported-address-data><card:address-data-type content-type="text/vcard" version="3.0"/><card:address-data-type content-type="text/vcard" version="4.0"/></card:supported-address-data>`,
	}
	return emitir(ps, mapa)
}

func (s *Servidor) propsCalendario(ps propsPedidas, c *agenda.Calendario) (string, []string) {
	mapa := map[string]string{
		"resourcetype":                     `<d:resourcetype><d:collection/><cal:calendar/></d:resourcetype>`,
		"displayname":                      `<d:displayname>` + escXML(c.Nombre) + `</d:displayname>`,
		"getctag":                          `<cs:getctag>` + itoa(int(c.SyncSeq)) + `</cs:getctag>`,
		"sync-token":                       `<d:sync-token>` + escXML(syncToken(c.SyncSeq)) + `</d:sync-token>`,
		"supported-report-set":             reportesCalendario,
		"current-user-privilege-set":       privilegios,
		"calendar-color":                   `<ical:calendar-color>` + escXML(c.Color) + `</ical:calendar-color>`,
		"supported-calendar-component-set": `<cal:supported-calendar-component-set><cal:comp name="VEVENT"/></cal:supported-calendar-component-set>`,
		"calendar-description":             `<cal:calendar-description>` + escXML(c.Nombre) + `</cal:calendar-description>`,
	}
	return emitir(ps, mapa)
}

// propsObjeto construye las propiedades de un contacto o evento. clase es "co" o "ca".
func (s *Servidor) propsObjeto(ps propsPedidas, o *agenda.Objeto, clase string) (string, []string) {
	tipoCont := "text/vcard; charset=utf-8"
	nombreDatos := "address-data"
	datosXML := `<card:address-data>` + escXML(o.Datos) + `</card:address-data>`
	if clase == "ca" {
		tipoCont = "text/calendar; charset=utf-8"
		nombreDatos = "calendar-data"
		datosXML = `<cal:calendar-data>` + escXML(o.Datos) + `</cal:calendar-data>`
	}
	mapa := map[string]string{
		"getetag":          `<d:getetag>"` + escXML(o.ETag) + `"</d:getetag>`,
		"getcontenttype":   `<d:getcontenttype>` + tipoCont + `</d:getcontenttype>`,
		"resourcetype":     `<d:resourcetype/>`,
		"getcontentlength": `<d:getcontentlength>` + itoa(len(o.Datos)) + `</d:getcontentlength>`,
	}
	// Los datos (vCard/iCal) solo si se piden explícitamente (no en allprop, para no inflar).
	if !ps.allprop && ps.nombres[nombreDatos] && o.Datos != "" {
		mapa[nombreDatos] = datosXML
	}
	return emitir(ps, mapa)
}

// --- PROPFIND ---------------------------------------------------------------------------------

func (s *Servidor) davPropfind(w http.ResponseWriter, r *http.Request, u *usuarios.Usuario, rd rutaDAV, base string) {
	cuerpo, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	ps := parsearProps(cuerpo)
	depth := r.Header.Get("Depth")
	if depth == "" {
		depth = "0"
	}
	ctx := r.Context()
	res := nuevo207()

	switch rd.tipo {
	case "raiz":
		ok, nf := s.propsRaiz(ps, base, u)
		res.bloque(base+"/", ok, nf)
	case "principal":
		ok, nf := s.propsPrincipal(ps, base, u)
		res.bloque(base+"/p/"+u.Usuario+"/", ok, nf)
	case "home-co":
		ok, nf := s.propsHome(ps, base, u, "Contactos")
		res.bloque(base+"/co/"+u.Usuario+"/", ok, nf)
		if depth != "0" {
			libs, _ := agenda.Libretas(ctx, s.bd, u.ID)
			for i := range libs {
				okc, nfc := s.propsLibreta(ps, &libs[i])
				res.bloque(hrefColeccion(base, "co", u.Usuario, libs[i].Slug), okc, nfc)
			}
		}
	case "home-ca":
		ok, nf := s.propsHome(ps, base, u, "Calendario")
		res.bloque(base+"/ca/"+u.Usuario+"/", ok, nf)
		if depth != "0" {
			cals, _ := agenda.Calendarios(ctx, s.bd, u.ID)
			for i := range cals {
				okc, nfc := s.propsCalendario(ps, &cals[i])
				res.bloque(hrefColeccion(base, "ca", u.Usuario, cals[i].Slug), okc, nfc)
			}
		}
	case "libreta":
		lib, _ := agenda.LibretaPorSlug(ctx, s.bd, u.ID, rd.slug)
		if lib == nil {
			http.Error(w, "no encontrado", http.StatusNotFound)
			return
		}
		ok, nf := s.propsLibreta(ps, lib)
		res.bloque(hrefColeccion(base, "co", u.Usuario, lib.Slug), ok, nf)
		if depth != "0" {
			cs, _ := agenda.ListarContactos(ctx, s.bd, lib.ID)
			for i := range cs {
				oko, nfo := s.propsObjeto(ps, &cs[i], "co")
				res.bloque(hrefObjeto(base, "co", u.Usuario, lib.Slug, cs[i].NombreFichero), oko, nfo)
			}
		}
	case "calendario":
		cal, _ := agenda.CalendarioPorSlug(ctx, s.bd, u.ID, rd.slug)
		if cal == nil {
			http.Error(w, "no encontrado", http.StatusNotFound)
			return
		}
		ok, nf := s.propsCalendario(ps, cal)
		res.bloque(hrefColeccion(base, "ca", u.Usuario, cal.Slug), ok, nf)
		if depth != "0" {
			es, _ := agenda.ListarEventos(ctx, s.bd, cal.ID)
			for i := range es {
				oko, nfo := s.propsObjeto(ps, &es[i], "ca")
				res.bloque(hrefObjeto(base, "ca", u.Usuario, cal.Slug, es[i].NombreFichero), oko, nfo)
			}
		}
	case "contacto":
		lib, _ := agenda.LibretaPorSlug(ctx, s.bd, u.ID, rd.slug)
		if lib == nil {
			http.Error(w, "no encontrado", http.StatusNotFound)
			return
		}
		o, _ := agenda.ContactoPorFichero(ctx, s.bd, lib.ID, rd.fichero)
		if o == nil || o.Borrado {
			http.Error(w, "no encontrado", http.StatusNotFound)
			return
		}
		ok, nf := s.propsObjeto(ps, o, "co")
		res.bloque(hrefObjeto(base, "co", u.Usuario, lib.Slug, o.NombreFichero), ok, nf)
	case "evento":
		cal, _ := agenda.CalendarioPorSlug(ctx, s.bd, u.ID, rd.slug)
		if cal == nil {
			http.Error(w, "no encontrado", http.StatusNotFound)
			return
		}
		o, _ := agenda.EventoPorFichero(ctx, s.bd, cal.ID, rd.fichero)
		if o == nil || o.Borrado {
			http.Error(w, "no encontrado", http.StatusNotFound)
			return
		}
		ok, nf := s.propsObjeto(ps, o, "ca")
		res.bloque(hrefObjeto(base, "ca", u.Usuario, cal.Slug, o.NombreFichero), ok, nf)
	default:
		http.Error(w, "no encontrado", http.StatusNotFound)
		return
	}
	escribir207(w, res.cerrar())
}

// --- REPORT -----------------------------------------------------------------------------------

func (s *Servidor) davReport(w http.ResponseWriter, r *http.Request, u *usuarios.Usuario, rd rutaDAV, base string) {
	cuerpo, _ := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	pr := parsearReport(cuerpo)
	ps := parsearProps(cuerpo) // reutilizamos el lector de <prop> (getetag, address-data…)
	ctx := r.Context()

	switch rd.tipo {
	case "libreta":
		lib, _ := agenda.LibretaPorSlug(ctx, s.bd, u.ID, rd.slug)
		if lib == nil {
			http.Error(w, "no encontrado", http.StatusNotFound)
			return
		}
		s.reportContactos(w, ctx, base, u, lib, pr, ps)
	case "calendario":
		cal, _ := agenda.CalendarioPorSlug(ctx, s.bd, u.ID, rd.slug)
		if cal == nil {
			http.Error(w, "no encontrado", http.StatusNotFound)
			return
		}
		s.reportEventos(w, ctx, base, u, cal, pr, ps)
	default:
		http.Error(w, "REPORT no aplicable aquí", http.StatusBadRequest)
	}
}

func (s *Servidor) reportContactos(w http.ResponseWriter, ctx context.Context, base string, u *usuarios.Usuario, lib *agenda.Libreta, pr peticionReport, ps propsPedidas) {
	res := nuevo207()
	emitirObj := func(o *agenda.Objeto, conDatos bool) {
		ps2 := ps
		if conDatos {
			ps2 = propsPedidas{nombres: copiarConDatos(ps.nombres, "address-data")}
		}
		ok, nf := s.propsObjeto(ps2, o, "co")
		res.bloque(hrefObjeto(base, "co", u.Usuario, lib.Slug, o.NombreFichero), ok, nf)
	}
	switch pr.tipo {
	case "sync-collection":
		desde := seqDeSyncToken(pr.syncToken)
		cambios, _ := agenda.CambiosContactos(ctx, s.bd, lib.ID, desde)
		for i := range cambios {
			if cambios[i].Borrado {
				res.bloqueEstado(hrefObjeto(base, "co", u.Usuario, lib.Slug, cambios[i].NombreFichero), "404 Not Found")
				continue
			}
			o, _ := agenda.ContactoPorFichero(ctx, s.bd, lib.ID, cambios[i].NombreFichero)
			if o != nil {
				emitirObj(o, pr.quiereDatos)
			}
		}
		res.syncTokenFinal(syncToken(lib.SyncSeq))
	case "addressbook-multiget":
		for _, h := range pr.hrefs {
			o, _ := agenda.ContactoPorFichero(ctx, s.bd, lib.ID, ficheroDeHref(h))
			if o == nil || o.Borrado {
				res.bloqueEstado(h, "404 Not Found")
				continue
			}
			emitirObj(o, true)
		}
	default: // addressbook-query (sin filtros): devolvemos todos los vivos con datos
		cs, _ := agenda.ListarContactos(ctx, s.bd, lib.ID)
		for i := range cs {
			emitirObj(&cs[i], true)
		}
	}
	escribir207(w, res.cerrar())
}

func (s *Servidor) reportEventos(w http.ResponseWriter, ctx context.Context, base string, u *usuarios.Usuario, cal *agenda.Calendario, pr peticionReport, ps propsPedidas) {
	res := nuevo207()
	emitirObj := func(o *agenda.Objeto, conDatos bool) {
		ps2 := ps
		if conDatos {
			ps2 = propsPedidas{nombres: copiarConDatos(ps.nombres, "calendar-data")}
		}
		ok, nf := s.propsObjeto(ps2, o, "ca")
		res.bloque(hrefObjeto(base, "ca", u.Usuario, cal.Slug, o.NombreFichero), ok, nf)
	}
	switch pr.tipo {
	case "sync-collection":
		desde := seqDeSyncToken(pr.syncToken)
		cambios, _ := agenda.CambiosEventos(ctx, s.bd, cal.ID, desde)
		for i := range cambios {
			if cambios[i].Borrado {
				res.bloqueEstado(hrefObjeto(base, "ca", u.Usuario, cal.Slug, cambios[i].NombreFichero), "404 Not Found")
				continue
			}
			o, _ := agenda.EventoPorFichero(ctx, s.bd, cal.ID, cambios[i].NombreFichero)
			if o != nil {
				emitirObj(o, pr.quiereDatos)
			}
		}
		res.syncTokenFinal(syncToken(cal.SyncSeq))
	case "calendar-multiget":
		for _, h := range pr.hrefs {
			o, _ := agenda.EventoPorFichero(ctx, s.bd, cal.ID, ficheroDeHref(h))
			if o == nil || o.Borrado {
				res.bloqueEstado(h, "404 Not Found")
				continue
			}
			emitirObj(o, true)
		}
	default: // calendar-query (sin filtro de tiempo): todos los vivos con datos
		es, _ := agenda.ListarEventos(ctx, s.bd, cal.ID)
		for i := range es {
			emitirObj(&es[i], true)
		}
	}
	escribir207(w, res.cerrar())
}

// copiarConDatos devuelve una copia del conjunto de props pedidas añadiendo getetag y el nombre de
// datos (para que multiget/query/sync devuelvan siempre el objeto completo cuando toca).
func copiarConDatos(orig map[string]bool, nombreDatos string) map[string]bool {
	m := map[string]bool{"getetag": true, nombreDatos: true}
	for k, v := range orig {
		m[k] = v
	}
	return m
}

// --- GET / HEAD -------------------------------------------------------------------------------

func (s *Servidor) davGet(w http.ResponseWriter, r *http.Request, u *usuarios.Usuario, rd rutaDAV) {
	ctx := r.Context()
	var datos, etag, tipo string
	switch rd.tipo {
	case "contacto":
		lib, _ := agenda.LibretaPorSlug(ctx, s.bd, u.ID, rd.slug)
		if lib == nil {
			http.Error(w, "no encontrado", http.StatusNotFound)
			return
		}
		o, _ := agenda.ContactoPorFichero(ctx, s.bd, lib.ID, rd.fichero)
		if o == nil || o.Borrado {
			http.Error(w, "no encontrado", http.StatusNotFound)
			return
		}
		datos, etag, tipo = o.Datos, o.ETag, "text/vcard; charset=utf-8"
	case "evento":
		cal, _ := agenda.CalendarioPorSlug(ctx, s.bd, u.ID, rd.slug)
		if cal == nil {
			http.Error(w, "no encontrado", http.StatusNotFound)
			return
		}
		o, _ := agenda.EventoPorFichero(ctx, s.bd, cal.ID, rd.fichero)
		if o == nil || o.Borrado {
			http.Error(w, "no encontrado", http.StatusNotFound)
			return
		}
		datos, etag, tipo = o.Datos, o.ETag, "text/calendar; charset=utf-8"
	default:
		http.Error(w, "no se puede descargar una colección", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", tipo)
	w.Header().Set("ETag", `"`+etag+`"`)
	if r.Method == "HEAD" {
		w.WriteHeader(http.StatusOK)
		return
	}
	_, _ = io.WriteString(w, datos)
}

// --- PUT --------------------------------------------------------------------------------------

func (s *Servidor) davPut(w http.ResponseWriter, r *http.Request, u *usuarios.Usuario, rd rutaDAV) {
	ctx := r.Context()
	// Tope de tamaño por objeto (N-22): leemos uno más del tope y, si se pasa, lo rechazamos (no
	// lo truncamos y guardamos a medias).
	cuerpo, err := io.ReadAll(io.LimitReader(r.Body, topeObjetoAgenda+1))
	if err != nil {
		http.Error(w, "no se pudo leer el cuerpo", http.StatusBadRequest)
		return
	}
	if len(cuerpo) > topeObjetoAgenda {
		http.Error(w, "el contacto o evento es demasiado grande", http.StatusRequestEntityTooLarge)
		return
	}
	datos := string(cuerpo)

	switch rd.tipo {
	case "contacto":
		lib, _ := agenda.LibretaPorSlug(ctx, s.bd, u.ID, rd.slug)
		if lib == nil {
			http.Error(w, "no encontrado", http.StatusNotFound)
			return
		}
		existente, _ := agenda.ContactoPorFichero(ctx, s.bd, lib.ID, rd.fichero)
		if !s.condicionesPut(w, r, existente) {
			return
		}
		// Si es un objeto NUEVO (no una actualización), comprobar el tope de número y la cuota (N-22).
		if existente == nil || existente.Borrado {
			if !s.agendaHaySitio(w, ctx, u, len(datos)) {
				return
			}
		}
		etag, err := agenda.GuardarContacto(ctx, s.bd, lib, rd.fichero, datos)
		if err != nil {
			s.registro.Error("DAV PUT contacto", "error", err)
			http.Error(w, "error interno", http.StatusInternalServerError)
			return
		}
		s.responderPut(w, etag, existente == nil || existente.Borrado)
	case "evento":
		cal, _ := agenda.CalendarioPorSlug(ctx, s.bd, u.ID, rd.slug)
		if cal == nil {
			http.Error(w, "no encontrado", http.StatusNotFound)
			return
		}
		existente, _ := agenda.EventoPorFichero(ctx, s.bd, cal.ID, rd.fichero)
		if !s.condicionesPut(w, r, existente) {
			return
		}
		if existente == nil || existente.Borrado {
			if !s.agendaHaySitio(w, ctx, u, len(datos)) {
				return
			}
		}
		etag, err := agenda.GuardarEvento(ctx, s.bd, cal, rd.fichero, datos)
		if err != nil {
			s.registro.Error("DAV PUT evento", "error", err)
			http.Error(w, "error interno", http.StatusInternalServerError)
			return
		}
		s.responderPut(w, etag, existente == nil || existente.Borrado)
	default:
		http.Error(w, "no se puede escribir aquí", http.StatusMethodNotAllowed)
	}
}

// condicionesPut aplica If-None-Match (* = crear solo) e If-Match (actualizar solo si no cambió).
// Devuelve false (y ya ha respondido 412) si no se cumplen.
func (s *Servidor) condicionesPut(w http.ResponseWriter, r *http.Request, existente *agenda.Objeto) bool {
	vive := existente != nil && !existente.Borrado
	if inm := r.Header.Get("If-None-Match"); inm != "" {
		if strings.Contains(inm, "*") && vive {
			http.Error(w, "ya existe", http.StatusPreconditionFailed)
			return false
		}
	}
	if im := r.Header.Get("If-Match"); im != "" {
		if !vive || !strings.Contains(im, existente.ETag) {
			http.Error(w, "ha cambiado por otro lado", http.StatusPreconditionFailed)
			return false
		}
	}
	return true
}

func (s *Servidor) responderPut(w http.ResponseWriter, etag string, creado bool) {
	w.Header().Set("ETag", `"`+etag+`"`)
	if creado {
		w.WriteHeader(http.StatusCreated)
	} else {
		w.WriteHeader(http.StatusNoContent)
	}
}

// --- DELETE -----------------------------------------------------------------------------------

func (s *Servidor) davDelete(w http.ResponseWriter, r *http.Request, u *usuarios.Usuario, rd rutaDAV) {
	ctx := r.Context()
	switch rd.tipo {
	case "contacto":
		lib, _ := agenda.LibretaPorSlug(ctx, s.bd, u.ID, rd.slug)
		if lib == nil {
			http.Error(w, "no encontrado", http.StatusNotFound)
			return
		}
		o, _ := agenda.ContactoPorFichero(ctx, s.bd, lib.ID, rd.fichero)
		if o == nil || o.Borrado {
			http.Error(w, "no encontrado", http.StatusNotFound)
			return
		}
		if im := r.Header.Get("If-Match"); im != "" && !strings.Contains(im, o.ETag) {
			http.Error(w, "ha cambiado por otro lado", http.StatusPreconditionFailed)
			return
		}
		if err := agenda.BorrarContacto(ctx, s.bd, lib, rd.fichero); err != nil {
			http.Error(w, "error interno", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	case "evento":
		cal, _ := agenda.CalendarioPorSlug(ctx, s.bd, u.ID, rd.slug)
		if cal == nil {
			http.Error(w, "no encontrado", http.StatusNotFound)
			return
		}
		o, _ := agenda.EventoPorFichero(ctx, s.bd, cal.ID, rd.fichero)
		if o == nil || o.Borrado {
			http.Error(w, "no encontrado", http.StatusNotFound)
			return
		}
		if im := r.Header.Get("If-Match"); im != "" && !strings.Contains(im, o.ETag) {
			http.Error(w, "ha cambiado por otro lado", http.StatusPreconditionFailed)
			return
		}
		if err := agenda.BorrarEvento(ctx, s.bd, cal, rd.fichero); err != nil {
			http.Error(w, "error interno", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		http.Error(w, "no se puede borrar aquí", http.StatusMethodNotAllowed)
	}
}

// --- PROPPATCH --------------------------------------------------------------------------------

// davProppatch acepta los cambios de propiedades (displayname, color…) sin guardarlos: respondemos
// 207 con 200 para que el iPhone/DAVx5 no se quejen. (Las colecciones por defecto no se renombran.)
func (s *Servidor) davProppatch(w http.ResponseWriter, r *http.Request, rd rutaDAV, base string) {
	cuerpo, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	ps := parsearProps(cuerpo)
	res := nuevo207()
	var ok strings.Builder
	for n := range ps.nombres {
		ok.WriteString("<d:" + n + "/>")
	}
	href := base + "/"
	switch rd.tipo {
	case "libreta":
		href = hrefColeccion(base, "co", rd.usuario, rd.slug)
	case "calendario":
		href = hrefColeccion(base, "ca", rd.usuario, rd.slug)
	}
	res.bloque(href, ok.String(), nil)
	escribir207(w, res.cerrar())
}

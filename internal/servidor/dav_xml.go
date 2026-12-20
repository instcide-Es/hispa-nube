// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// XML de WebDAV/CardDAV/CalDAV: parseo mínimo de las peticiones PROPFIND/REPORT y construcción de
// las respuestas 207 Multi-Status. No usamos un marshalado automático porque el control fino de
// espacios de nombres y de los «propstat» 200/404 es más claro escribiéndolo a mano.
package servidor

import (
	"encoding/xml"
	"strings"
)

// Espacios de nombres estándar.
const (
	nsDAV  = "DAV:"
	nsCARD = "urn:ietf:params:xml:ns:carddav"
	nsCAL  = "urn:ietf:params:xml:ns:caldav"
	nsCS   = "http://calendarserver.org/ns/"
	nsICAL = "http://apple.com/ns/ical/"
)

// cabeceraMulti abre un documento multistatus con todos los prefijos declarados.
const cabeceraMulti = `<?xml version="1.0" encoding="utf-8"?>` +
	`<d:multistatus xmlns:d="DAV:" xmlns:cs="http://calendarserver.org/ns/" ` +
	`xmlns:card="urn:ietf:params:xml:ns:carddav" xmlns:cal="urn:ietf:params:xml:ns:caldav" ` +
	`xmlns:ical="http://apple.com/ns/ical/">`

// propsPedidas recoge qué propiedades pide un PROPFIND.
type propsPedidas struct {
	nombres map[string]bool // local name en minúsculas
	allprop bool
}

func (p propsPedidas) quiere(nombre string) bool {
	return p.allprop || p.nombres[nombre]
}

// parsearProps lee el cuerpo de un PROPFIND y devuelve qué propiedades se piden. Un cuerpo vacío o
// un <allprop/> se tratan como «todas las habituales».
func parsearProps(cuerpo []byte) propsPedidas {
	res := propsPedidas{nombres: map[string]bool{}}
	if len(strings.TrimSpace(string(cuerpo))) == 0 {
		res.allprop = true
		return res
	}
	dec := xml.NewDecoder(strings.NewReader(string(cuerpo)))
	dentroProp := false
	for {
		t, err := dec.Token()
		if err != nil {
			break
		}
		se, ok := t.(xml.StartElement)
		if !ok {
			continue
		}
		local := strings.ToLower(se.Name.Local)
		switch local {
		case "allprop":
			res.allprop = true
		case "prop":
			dentroProp = true
		default:
			if dentroProp {
				res.nombres[local] = true
			}
		}
	}
	if len(res.nombres) == 0 && !res.allprop {
		res.allprop = true
	}
	return res
}

// peticionReport describe lo que necesitamos de un REPORT.
type peticionReport struct {
	tipo        string   // "sync-collection", "addressbook-multiget", "calendar-multiget", "addressbook-query", "calendar-query"
	syncToken   string   // solo en sync-collection
	hrefs       []string // solo en multiget
	quiereDatos bool     // ¿se pide address-data / calendar-data?
}

// parsearReport analiza el cuerpo de un REPORT (tolerante con los espacios de nombres).
func parsearReport(cuerpo []byte) peticionReport {
	var pr peticionReport
	texto := string(cuerpo)
	pr.quiereDatos = strings.Contains(texto, "address-data") || strings.Contains(texto, "calendar-data")
	dec := xml.NewDecoder(strings.NewReader(texto))
	var capturarTexto string // "href" o "sync-token" mientras leemos su contenido
	for {
		t, err := dec.Token()
		if err != nil {
			break
		}
		switch e := t.(type) {
		case xml.StartElement:
			local := strings.ToLower(e.Name.Local)
			if pr.tipo == "" {
				switch local {
				case "sync-collection", "addressbook-multiget", "calendar-multiget",
					"addressbook-query", "calendar-query":
					pr.tipo = local
				}
			}
			switch local {
			case "href", "sync-token":
				capturarTexto = local
			}
		case xml.CharData:
			if capturarTexto == "href" {
				pr.hrefs = append(pr.hrefs, strings.TrimSpace(string(e)))
			} else if capturarTexto == "sync-token" {
				pr.syncToken += strings.TrimSpace(string(e))
			}
		case xml.EndElement:
			capturarTexto = ""
		}
	}
	return pr
}

// escXML escapa texto para el cuerpo de un elemento XML.
var escapadorXML = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

func escXML(s string) string { return escapadorXML.Replace(s) }

// --- Construcción de respuestas --------------------------------------------------------------

// respuesta207 acumula un documento multistatus.
type respuesta207 struct {
	b strings.Builder
}

func nuevo207() *respuesta207 {
	r := &respuesta207{}
	r.b.WriteString(cabeceraMulti)
	return r
}

func (r *respuesta207) cerrar() string {
	r.b.WriteString(`</d:multistatus>`)
	return r.b.String()
}

// bloque añade un <d:response> con las propiedades encontradas (ok) y, si hay, las no encontradas.
func (r *respuesta207) bloque(href, ok string, noEncontradas []string) {
	r.b.WriteString(`<d:response><d:href>`)
	r.b.WriteString(escXML(href))
	r.b.WriteString(`</d:href>`)
	if ok != "" {
		r.b.WriteString(`<d:propstat><d:prop>`)
		r.b.WriteString(ok)
		r.b.WriteString(`</d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat>`)
	}
	if len(noEncontradas) > 0 {
		r.b.WriteString(`<d:propstat><d:prop>`)
		for _, n := range noEncontradas {
			r.b.WriteString(n)
		}
		r.b.WriteString(`</d:prop><d:status>HTTP/1.1 404 Not Found</d:status></d:propstat>`)
	}
	r.b.WriteString(`</d:response>`)
}

// bloqueEstado añade un <d:response> con solo un estado (p. ej. 404 de una lápida en sync).
func (r *respuesta207) bloqueEstado(href, estado string) {
	r.b.WriteString(`<d:response><d:href>`)
	r.b.WriteString(escXML(href))
	r.b.WriteString(`</d:href><d:status>HTTP/1.1 `)
	r.b.WriteString(estado)
	r.b.WriteString(`</d:status></d:response>`)
}

// syncToken crea el token opaco de sincronización a partir del contador de una colección.
func syncToken(seq int64) string {
	return "http://hispanube/ns/sync/" + itoa(int(seq))
}

// seqDeSyncToken saca el contador de un token de sincronización; 0 si no se entiende (resync).
func seqDeSyncToken(token string) int64 {
	token = strings.TrimSpace(token)
	if token == "" {
		return 0
	}
	i := strings.LastIndexByte(token, '/')
	if i < 0 {
		return 0
	}
	n := 0
	for _, c := range token[i+1:] {
		if c < '0' || c > '9' {
			return 0
		}
		n = n*10 + int(c-'0')
	}
	return int64(n)
}

// syncTokenFinal añade el <d:sync-token> de cierre que una respuesta sync-collection debe llevar
// (fuera de los <d:response>, dentro del multistatus).
func (r *respuesta207) syncTokenFinal(token string) {
	r.b.WriteString(`<d:sync-token>`)
	r.b.WriteString(escXML(token))
	r.b.WriteString(`</d:sync-token>`)
}

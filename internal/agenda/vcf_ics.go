// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Parseo y construcción MÍNIMOS de vCard (.vcf) y iCalendar (.ics). No es un analizador completo:
// solo extrae lo justo para la vista web (nombre, teléfono, correo, resumen, fechas) y construye
// objetos sencillos cuando el usuario crea/edita desde la web. Los clientes DAV (iPhone, DAVx5)
// mandan su propio contenido completo, que se guarda TAL CUAL sin que lo toquemos.
package agenda

import (
	"fmt"
	"strings"
	"time"
)

// desdoblar deshace el «plegado» de líneas (una línea que empieza por espacio o tabulador es
// continuación de la anterior) y parte en líneas lógicas.
func desdoblar(datos string) []string {
	datos = strings.ReplaceAll(datos, "\r\n", "\n")
	datos = strings.ReplaceAll(datos, "\r", "\n")
	brutas := strings.Split(datos, "\n")
	var out []string
	for _, l := range brutas {
		if l == "" {
			continue
		}
		if (l[0] == ' ' || l[0] == '\t') && len(out) > 0 {
			out[len(out)-1] += l[1:]
			continue
		}
		out = append(out, l)
	}
	return out
}

// nombrePropiedad y valor parten "PROP;PARAM=x:valor" en (PROP, params, valor).
func partirLinea(l string) (prop, params, valor string) {
	dosp := strings.IndexByte(l, ':')
	if dosp < 0 {
		return "", "", ""
	}
	izq := l[:dosp]
	valor = l[dosp+1:]
	if pc := strings.IndexByte(izq, ';'); pc >= 0 {
		prop = strings.ToUpper(izq[:pc])
		params = strings.ToUpper(izq[pc+1:])
	} else {
		prop = strings.ToUpper(izq)
	}
	return prop, params, valor
}

// extraerUID saca el UID de un vCard o de un VEVENT/VTODO dentro de un VCALENDAR.
func extraerUID(datos, tipo string) string {
	dentro := tipo == "vcard" // vcard: estamos "dentro" desde el principio
	for _, l := range desdoblar(datos) {
		prop, _, valor := partirLinea(l)
		if tipo != "vcard" {
			if prop == "BEGIN" && strings.EqualFold(valor, "VEVENT") {
				dentro = true
			}
			if prop == "BEGIN" && strings.EqualFold(valor, "VTODO") {
				dentro = true
			}
		}
		if dentro && prop == "UID" {
			return strings.TrimSpace(valor)
		}
	}
	return ""
}

// resumenVCard devuelve (FN, primer teléfono, primer correo) para la vista web.
func resumenVCard(datos string) (nombre, tel, correo string) {
	for _, l := range desdoblar(datos) {
		prop, _, valor := partirLinea(l)
		switch prop {
		case "FN":
			if nombre == "" {
				nombre = desescaparTexto(valor)
			}
		case "TEL":
			if tel == "" {
				tel = desescaparTexto(valor)
			}
		case "EMAIL":
			if correo == "" {
				correo = desescaparTexto(valor)
			}
		case "N":
			if nombre == "" {
				// "Apellidos;Nombre;...": lo damos la vuelta a "Nombre Apellidos".
				ps := strings.Split(valor, ";")
				if len(ps) >= 2 {
					nombre = strings.TrimSpace(desescaparTexto(ps[1]) + " " + desescaparTexto(ps[0]))
				}
			}
		}
	}
	return nombre, tel, correo
}

// resumenICal devuelve (SUMMARY, inicio, fin, todoElDia) del primer VEVENT, normalizando fechas a
// texto cómodo para la vista web ("2026-12-25" o "2026-12-25 18:30").
func resumenICal(datos string) (resumen, inicio, fin string, todoDia bool) {
	enEvento := false
	for _, l := range desdoblar(datos) {
		prop, params, valor := partirLinea(l)
		if prop == "BEGIN" && strings.EqualFold(valor, "VEVENT") {
			enEvento = true
			continue
		}
		if prop == "END" && strings.EqualFold(valor, "VEVENT") {
			break
		}
		if !enEvento {
			continue
		}
		switch prop {
		case "SUMMARY":
			resumen = desescaparTexto(valor)
		case "DTSTART":
			inicio, todoDia = normalizarFecha(valor, params)
		case "DTEND":
			fin, _ = normalizarFecha(valor, params)
		}
	}
	return resumen, inicio, fin, todoDia
}

// normalizarFecha convierte "20261225" o "20261225T183000Z" en texto legible y dice si es de día
// entero (VALUE=DATE o 8 dígitos).
func normalizarFecha(valor, params string) (string, bool) {
	valor = strings.TrimSpace(valor)
	esFecha := strings.Contains(params, "VALUE=DATE") || (len(valor) == 8 && !strings.Contains(valor, "T"))
	formatos := []string{"20060102T150405Z", "20060102T150405", "20060102"}
	for _, f := range formatos {
		if t, err := time.Parse(f, valor); err == nil {
			if esFecha || f == "20060102" {
				return t.Format("2006-01-02"), true
			}
			return t.Format("2006-01-02 15:04"), false
		}
	}
	return valor, esFecha
}

// extraerBloques devuelve los bloques "BEGIN:<tipo> ... END:<tipo>" (con sus líneas, ya normalizadas
// a CRLF) de un VCALENDAR, para reempaquetarlos en el export.
func extraerBloques(datos, tipo string) []string {
	var out []string
	var actual strings.Builder
	dentro := false
	for _, l := range desdoblar(datos) {
		prop, _, valor := partirLinea(l)
		if prop == "BEGIN" && strings.EqualFold(valor, tipo) {
			dentro = true
			actual.Reset()
		}
		if dentro {
			actual.WriteString(l)
			actual.WriteString("\r\n")
		}
		if prop == "END" && strings.EqualFold(valor, tipo) {
			dentro = false
			out = append(out, actual.String())
		}
	}
	return out
}

// escaparTexto escapa un valor de texto para vCard/iCal (coma, punto y coma, barra y salto).
func escaparTexto(s string) string {
	s = strings.ReplaceAll(s, "\\", "\\\\")
	s = strings.ReplaceAll(s, "\n", "\\n")
	s = strings.ReplaceAll(s, ",", "\\,")
	s = strings.ReplaceAll(s, ";", "\\;")
	return s
}

// desescaparTexto deshace el escapado para enseñarlo en la web.
func desescaparTexto(s string) string {
	s = strings.ReplaceAll(s, "\\n", "\n")
	s = strings.ReplaceAll(s, "\\N", "\n")
	s = strings.ReplaceAll(s, "\\,", ",")
	s = strings.ReplaceAll(s, "\\;", ";")
	s = strings.ReplaceAll(s, "\\\\", "\\")
	return strings.TrimSpace(s)
}

// ConstruirVCard arma un vCard 3.0 sencillo a partir de los campos de un formulario web.
func ConstruirVCard(uid, nombre, apellidos, telefono, correo, notas string) string {
	fn := strings.TrimSpace(nombre + " " + apellidos)
	var b strings.Builder
	b.WriteString("BEGIN:VCARD\r\nVERSION:3.0\r\n")
	fmt.Fprintf(&b, "UID:%s\r\n", escaparTexto(uid))
	fmt.Fprintf(&b, "FN:%s\r\n", escaparTexto(fn))
	fmt.Fprintf(&b, "N:%s;%s;;;\r\n", escaparTexto(apellidos), escaparTexto(nombre))
	if telefono != "" {
		fmt.Fprintf(&b, "TEL;TYPE=CELL:%s\r\n", escaparTexto(telefono))
	}
	if correo != "" {
		fmt.Fprintf(&b, "EMAIL;TYPE=HOME:%s\r\n", escaparTexto(correo))
	}
	if notas != "" {
		fmt.Fprintf(&b, "NOTE:%s\r\n", escaparTexto(notas))
	}
	fmt.Fprintf(&b, "REV:%s\r\n", time.Now().UTC().Format("20060102T150405Z"))
	b.WriteString("END:VCARD\r\n")
	return b.String()
}

// ConstruirVEvento arma un VCALENDAR con un VEVENT sencillo desde el formulario web. inicio y fin
// vienen como "2006-01-02" (todo el día) o "2006-01-02T15:04" (con hora).
func ConstruirVEvento(uid, resumen, inicio, fin, descripcion string) string {
	ini, iniDia := fechaICal(inicio)
	finv, _ := fechaICal(fin)
	var b strings.Builder
	b.WriteString("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//Hispa Nube//Agenda//ES\r\n")
	b.WriteString("BEGIN:VEVENT\r\n")
	fmt.Fprintf(&b, "UID:%s\r\n", escaparTexto(uid))
	fmt.Fprintf(&b, "DTSTAMP:%s\r\n", time.Now().UTC().Format("20060102T150405Z"))
	fmt.Fprintf(&b, "SUMMARY:%s\r\n", escaparTexto(resumen))
	if iniDia {
		fmt.Fprintf(&b, "DTSTART;VALUE=DATE:%s\r\n", ini)
		if finv != "" {
			fmt.Fprintf(&b, "DTEND;VALUE=DATE:%s\r\n", finv)
		}
	} else {
		fmt.Fprintf(&b, "DTSTART:%s\r\n", ini)
		if finv != "" {
			fmt.Fprintf(&b, "DTEND:%s\r\n", finv)
		}
	}
	if descripcion != "" {
		fmt.Fprintf(&b, "DESCRIPTION:%s\r\n", escaparTexto(descripcion))
	}
	b.WriteString("END:VEVENT\r\nEND:VCALENDAR\r\n")
	return b.String()
}

// fechaICal convierte "2006-01-02" o "2006-01-02T15:04" al formato iCal; devuelve (valor, esDia).
func fechaICal(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", true
	}
	if t, err := time.ParseInLocation("2006-01-02T15:04", s, time.Local); err == nil {
		return t.UTC().Format("20060102T150405Z"), false
	}
	if t, err := time.Parse("2006-01-02", s); err == nil {
		return t.Format("20060102"), true
	}
	return s, true
}

// SepararVCards parte un fichero .vcf que puede traer VARIOS vCard en una lista de vCards sueltos
// (para importar). Cada elemento va de BEGIN:VCARD a END:VCARD (incluidos).
func SepararVCards(datos string) []string {
	return separarObjetos(datos, "VCARD")
}

// SepararVEventos saca los VEVENT de un .ics importado, cada uno ya envuelto en su propio
// VCALENDAR para guardarlo como objeto independiente.
func SepararVEventos(datos string) []string {
	var out []string
	for _, v := range extraerBloques(datos, "VEVENT") {
		out = append(out, "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//Hispa Nube//Agenda//ES\r\n"+v+"END:VCALENDAR\r\n")
	}
	return out
}

func separarObjetos(datos, tipo string) []string {
	var out []string
	var actual strings.Builder
	dentro := false
	for _, l := range desdoblar(datos) {
		prop, _, valor := partirLinea(l)
		if prop == "BEGIN" && strings.EqualFold(valor, tipo) {
			dentro = true
			actual.Reset()
		}
		if dentro {
			actual.WriteString(l)
			actual.WriteString("\r\n")
		}
		if prop == "END" && strings.EqualFold(valor, tipo) {
			dentro = false
			out = append(out, actual.String())
		}
	}
	return out
}

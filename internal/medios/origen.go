// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package medios

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// NormalizarOrigen convierte la carpeta de donde vino un medio (el BUCKET_DISPLAY_NAME o la ruta
// relativa que manda la app Android) en un nombre de ORIGEN bonito y estable en español. Es lo que
// usa la web para organizar la biblioteca en colecciones vivas por procedencia.
//
// Reglas (todo sin distinguir mayúsculas):
//   - Camera / DCIM / Cámara ............................ «Cámara»
//   - WhatsApp Images|Video|… / .../WhatsApp/.../Sent ... «WhatsApp» (en cualquier tramo de la ruta)
//   - Screenshots / Capturas ............................ «Capturas»
//   - Download(s) / Descargas ........................... «Descargas»
//   - Telegram (en cualquier tramo de la ruta) .......... «Telegram»
//   - Instagram / Signal / Messenger / Facebook ......... su nombre (análogos)
//   - Pictures / Movies (sueltas en la carpeta general) . «Imágenes» / «Vídeos»
//   - vacío ............................................. «Importadas» (sin procedencia conocida)
//   - cualquier otra carpeta ............................ su propio nombre, capitalizado
//
// Si llega una ruta (p. ej. «Android/media/com.whatsapp/WhatsApp/Media/WhatsApp Images»), se usa el
// último tramo con contenido para el nombre, pero la ruta COMPLETA para detectar paquetes como
// com.whatsapp o org.telegram, que a veces no salen en el nombre visible de la carpeta.
func NormalizarOrigen(bruto string) string {
	completa := strings.ToLower(strings.TrimSpace(bruto))
	nombre := ultimoTramo(bruto)
	if nombre == "" {
		return "Importadas"
	}
	l := strings.ToLower(nombre)

	switch {
	case l == "camera" || l == "camara" || l == "cámara" || l == "dcim":
		return "Cámara"
	case strings.Contains(completa, "whatsapp"):
		// En cualquier tramo de la ruta: «…/WhatsApp/Media/WhatsApp Images/Sent» se llama «Sent».
		return "WhatsApp"
	case strings.HasPrefix(l, "screenshot") || l == "screen shots" || strings.Contains(l, "captura"):
		return "Capturas"
	case l == "download" || l == "downloads" || l == "descargas":
		return "Descargas"
	case strings.Contains(completa, "telegram"):
		return "Telegram"
	case strings.Contains(l, "instagram"):
		return "Instagram"
	case strings.Contains(l, "signal"):
		return "Signal"
	case strings.Contains(l, "messenger"):
		return "Messenger"
	case strings.Contains(l, "facebook"):
		return "Facebook"
	case l == "pictures" || l == "imágenes" || l == "imagenes":
		return "Imágenes"
	case l == "movies" || l == "vídeos" || l == "videos":
		return "Vídeos"
	}
	return capitalizar(nombre)
}

// ultimoTramo devuelve el último segmento no vacío de una ruta (admite «/» y «\»), ya recortado.
// Si no es una ruta, devuelve la cadena entera recortada. Limita el largo para no guardar nombres
// disparatados como origen.
func ultimoTramo(s string) string {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "\\", "/")
	partes := strings.Split(s, "/")
	res := s
	for i := len(partes) - 1; i >= 0; i-- {
		if t := strings.TrimSpace(partes[i]); t != "" {
			res = t
			break
		}
	}
	// Normaliza espacios internos y recorta a un largo razonable (en runas).
	res = strings.Join(strings.Fields(res), " ")
	const max = 60
	if utf8.RuneCountInString(res) > max {
		r := []rune(res)
		res = strings.TrimSpace(string(r[:max]))
	}
	return res
}

// capitalizar pone en mayúscula la primera letra y deja el resto tal cual (no fuerza minúsculas:
// «miCarpeta» → «MiCarpeta», «DCIM-raras» → «DCIM-raras»).
func capitalizar(s string) string {
	if s == "" {
		return s
	}
	r, tam := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[tam:]
}

// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package medios

import (
	"bytes"
	"io"
	"os"
	"strings"
)

// ReconocerContenido mira los primeros bytes del fichero (su «número mágico») para decidir si es
// una foto o un vídeo admitido, SIN fiarse de la extensión. Así reconoce fotos sin extensión o
// con una extensión equivocada (típico al migrar de otras nubes). Devuelve el tipo
// ("foto"/"video"), el mime, una extensión canónica y ok=false si no es un medio admitido.
//
// Solo lee la cabecera: nunca modifica ni carga entero el fichero (coste y memoria mínimos).
func ReconocerContenido(ruta string) (tipo, mime, ext string, ok bool) {
	f, err := os.Open(ruta)
	if err != nil {
		return "", "", "", false
	}
	defer f.Close()
	var b [32]byte
	n, _ := io.ReadFull(f, b[:]) // en ficheros muy pequeños lee menos; no es error
	return sniff(b[:n])
}

// sniff identifica el formato a partir de la cabecera.
func sniff(b []byte) (tipo, mime, ext string, ok bool) {
	if len(b) < 12 {
		return "", "", "", false
	}
	switch {
	case b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF:
		return "foto", "image/jpeg", ".jpg", true
	case bytes.HasPrefix(b, []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A}):
		return "foto", "image/png", ".png", true
	case bytes.HasPrefix(b, []byte("GIF87a")), bytes.HasPrefix(b, []byte("GIF89a")):
		return "foto", "image/gif", ".gif", true
	case bytes.Equal(b[0:4], []byte("RIFF")) && bytes.Equal(b[8:12], []byte("WEBP")):
		return "foto", "image/webp", ".webp", true
	}
	// Contenedor ISO-BMFF: tamaño(4) + "ftyp"(4) + marca(4). Cubre HEIC/HEIF, AVIF, MP4 y MOV.
	if bytes.Equal(b[4:8], []byte("ftyp")) {
		marca := strings.ToLower(strings.TrimSpace(string(b[8:12])))
		switch {
		case strings.Contains(marca, "avif"), strings.Contains(marca, "avis"):
			return "foto", "image/avif", ".avif", true
		case strings.HasPrefix(marca, "hei"), strings.HasPrefix(marca, "mif"),
			strings.HasPrefix(marca, "msf"), strings.HasPrefix(marca, "hev"):
			return "foto", "image/heic", ".heic", true
		case marca == "qt":
			return "video", "video/quicktime", ".mov", true
		default:
			// isom, iso2, mp41, mp42, mp4v, m4v, dash, avc1… → vídeo MP4.
			return "video", "video/mp4", ".mp4", true
		}
	}
	return "", "", "", false
}

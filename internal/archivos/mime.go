// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Tipo de contenido (MIME) de un fichero. Se guarda al subir y manda a la hora de decidir si se
// puede PREVISUALIZAR en el navegador (PDF e imágenes) o solo descargar. El servidor NUNCA
// ejecuta nada de lo subido: solo entrega bytes, siempre con «nosniff».
package archivos

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// porExtension: tipos conocidos (documentos de oficina, texto, comprimidos, medios…). Para lo que
// no esté aquí se olfatea la cabecera y, si no, application/octet-stream.
var porExtension = map[string]string{
	".pdf":  "application/pdf",
	".txt":  "text/plain; charset=utf-8",
	".md":   "text/plain; charset=utf-8",
	".csv":  "text/csv; charset=utf-8",
	".rtf":  "application/rtf",
	".doc":  "application/msword",
	".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	".xls":  "application/vnd.ms-excel",
	".xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	".ppt":  "application/vnd.ms-powerpoint",
	".pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation",
	".odt":  "application/vnd.oasis.opendocument.text",
	".ods":  "application/vnd.oasis.opendocument.spreadsheet",
	".odp":  "application/vnd.oasis.opendocument.presentation",
	".zip":  "application/zip",
	".7z":   "application/x-7z-compressed",
	".rar":  "application/vnd.rar",
	".gz":   "application/gzip",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".png":  "image/png",
	".gif":  "image/gif",
	".webp": "image/webp",
	".heic": "image/heic",
	".heif": "image/heif",
	".avif": "image/avif",
	".bmp":  "image/bmp",
	".tif":  "image/tiff",
	".tiff": "image/tiff",
	".svg":  "image/svg+xml",
	".mp4":  "video/mp4",
	".mov":  "video/quicktime",
	".m4v":  "video/x-m4v",
	".webm": "video/webm",
	".mp3":  "audio/mpeg",
	".m4a":  "audio/mp4",
	".ogg":  "audio/ogg",
	".wav":  "audio/wav",
	".flac": "audio/flac",
}

// DetectarMime decide el tipo de un fichero por su extensión y, si no la reconoce, olfateando la
// cabecera (sin fiarse del cliente). Siempre devuelve algo (octet-stream como último recurso).
func DetectarMime(nombre, ruta string) string {
	ext := strings.ToLower(filepath.Ext(nombre))
	if m, ok := porExtension[ext]; ok {
		return m
	}
	f, err := os.Open(ruta)
	if err == nil {
		defer f.Close()
		buf := make([]byte, 512)
		n, _ := f.Read(buf)
		if n > 0 {
			if m := http.DetectContentType(buf[:n]); m != "" {
				return m
			}
		}
	}
	return "application/octet-stream"
}

// esImagenMime dice si un mime es de imagen (para limpiar EXIF en lo público).
func esImagenMime(mime string) bool {
	return strings.HasPrefix(mime, "image/")
}

// EsImagenPrevisualizable: imágenes que el navegador pinta sin problemas (NO el SVG, que puede
// llevar scripts: ese se descarga).
func EsImagenPrevisualizable(mime string) bool {
	switch {
	case mime == "image/svg+xml":
		return false
	case strings.HasPrefix(mime, "image/"):
		return mime == "image/jpeg" || mime == "image/png" || mime == "image/gif" ||
			mime == "image/webp" || mime == "image/bmp"
	}
	return false
}

// EsPDF dice si el mime es PDF.
func EsPDF(mime string) bool { return mime == "application/pdf" }

// SePuedeVerEnLinea: lo que se puede PREVISUALIZAR en el navegador con seguridad (PDF e imágenes
// no-SVG). Todo lo demás se descarga. NUNCA se sirve en línea HTML/SVG subido (evita XSS).
func SePuedeVerEnLinea(mime string) bool {
	return EsPDF(mime) || EsImagenPrevisualizable(mime)
}

// IconoDe devuelve un emoji según el tipo, para la lista de archivos (cara amable para la gente
// mayor).
func IconoDe(mime, nombre string) string {
	switch {
	case EsPDF(mime):
		return "📕"
	case strings.HasPrefix(mime, "image/"):
		return "🖼️"
	case strings.HasPrefix(mime, "video/"):
		return "🎬"
	case strings.HasPrefix(mime, "audio/"):
		return "🎵"
	case strings.Contains(mime, "word") || strings.HasSuffix(strings.ToLower(nombre), ".doc") || strings.HasSuffix(strings.ToLower(nombre), ".docx") || strings.Contains(mime, "opendocument.text"):
		return "📄"
	case strings.Contains(mime, "sheet") || strings.Contains(mime, "excel") || strings.Contains(mime, "csv"):
		return "📊"
	case strings.Contains(mime, "presentation") || strings.Contains(mime, "powerpoint"):
		return "📽️"
	case strings.Contains(mime, "zip") || strings.Contains(mime, "compressed") || strings.Contains(mime, "rar") || strings.Contains(mime, "gzip") || strings.Contains(mime, "7z"):
		return "🗜️"
	case strings.HasPrefix(mime, "text/"):
		return "📃"
	}
	return "📎"
}

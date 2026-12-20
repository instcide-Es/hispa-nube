// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Paquete medios: reconoce el tipo de fichero y lee sus metadatos (dimensiones, orientación
// y fecha de toma) apoyándose en herramientas del sistema ya instaladas:
//   - fotos: libvips (vipsheader) — lee cabecera y EXIF de JPEG, PNG, WebP, HEIC/HEIF, AVIF…
//   - vídeos: ffprobe — dimensiones, duración y fecha de creación.
//
// Nunca modifica el fichero original.
package medios

import (
	"context"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Metadatos reúne lo que sabemos de un medio tras leerlo.
type Metadatos struct {
	Tipo         string // "foto" | "video"
	Mime         string
	Ancho        int
	Alto         int
	Orientacion  int       // EXIF 1..8 (1 = normal)
	Tomada       time.Time // fecha de toma (de EXIF/ffprobe si hay; si no, la pone quien ingiere)
	TomadaOrigen string    // "exif" | "archivo"
	DuracionS    int       // solo vídeo
}

var (
	extsFoto  = map[string]string{".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".png": "image/png", ".webp": "image/webp", ".gif": "image/gif", ".heic": "image/heic", ".heif": "image/heif", ".avif": "image/avif"}
	extsVideo = map[string]string{".mp4": "video/mp4", ".mov": "video/quicktime", ".m4v": "video/x-m4v"}
	reFecha   = regexp.MustCompile(`(\d{4})[:-](\d{2})[:-](\d{2})[ T](\d{2}):(\d{2}):(\d{2})`)
)

// Reconocer dice si la extensión es admitida y devuelve tipo ("foto"/"video") y mime.
// Devuelve ("","",false) si no se admite.
func Reconocer(nombre string) (tipo, mime string, ok bool) {
	ext := strings.ToLower(filepath.Ext(nombre))
	if m, hay := extsFoto[ext]; hay {
		return "foto", m, true
	}
	if m, hay := extsVideo[ext]; hay {
		return "video", m, true
	}
	return "", "", false
}

// ExtensionesAdmitidas devuelve la lista (para mensajes y el atributo accept del formulario).
func ExtensionesAdmitidas() []string {
	var l []string
	for e := range extsFoto {
		l = append(l, e)
	}
	for e := range extsVideo {
		l = append(l, e)
	}
	return l
}

// Leer obtiene los metadatos del fichero según su tipo.
func Leer(ctx context.Context, ruta, tipo string) Metadatos {
	if tipo == "video" {
		return leerVideo(ctx, ruta)
	}
	return leerFoto(ctx, ruta)
}

func leerFoto(ctx context.Context, ruta string) Metadatos {
	m := Metadatos{Tipo: "foto", Orientacion: 1}
	m.Ancho = atoi(campoVips(ctx, ruta, "width"))
	m.Alto = atoi(campoVips(ctx, ruta, "height"))
	if o := atoi(campoVips(ctx, ruta, "orientation")); o >= 1 && o <= 8 {
		m.Orientacion = o
	}
	// Fecha de toma: EXIF DateTimeOriginal y, si no, DateTime.
	for _, campo := range []string{"exif-ifd2-DateTimeOriginal", "exif-ifd0-DateTime", "exif-ifd2-DateTimeDigitized"} {
		if t, ok := parseFecha(campoVips(ctx, ruta, campo)); ok {
			m.Tomada = t
			m.TomadaOrigen = "exif"
			break
		}
	}
	return m
}

func leerVideo(ctx context.Context, ruta string) Metadatos {
	m := Metadatos{Tipo: "video", Orientacion: 1}
	out, err := ejecutar(ctx, "ffprobe", "-v", "quiet", "-print_format", "json",
		"-show_format", "-show_streams", ruta)
	if err != nil {
		return m
	}
	var datos struct {
		Streams []struct {
			CodecType string `json:"codec_type"`
			Width     int    `json:"width"`
			Height    int    `json:"height"`
		} `json:"streams"`
		Format struct {
			Duration string `json:"duration"`
			Tags     struct {
				CreationTime string `json:"creation_time"`
			} `json:"tags"`
		} `json:"format"`
	}
	if json.Unmarshal([]byte(out), &datos) != nil {
		return m
	}
	for _, s := range datos.Streams {
		if s.CodecType == "video" && s.Width > 0 {
			m.Ancho, m.Alto = s.Width, s.Height
			break
		}
	}
	if seg, err := strconv.ParseFloat(datos.Format.Duration, 64); err == nil {
		m.DuracionS = int(seg + 0.5)
	}
	if t, ok := parseFecha(datos.Format.Tags.CreationTime); ok {
		m.Tomada = t
		m.TomadaOrigen = "exif"
	}
	return m
}

// campoVips devuelve el valor de un campo de la cabecera leído por vipsheader (o "" si no está).
func campoVips(ctx context.Context, ruta, campo string) string {
	out, err := ejecutar(ctx, "vipsheader", "-f", campo, ruta)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

// parseFecha intenta sacar una fecha de un texto como «2021:07:15 12:30:00 (…)».
func parseFecha(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	g := reFecha.FindStringSubmatch(s)
	if g == nil {
		return time.Time{}, false
	}
	// Se guarda la hora de pared tal cual (sin conversión de zona), que es lo que importa para
	// agrupar por día en la línea de tiempo.
	t := time.Date(atoi(g[1]), time.Month(atoi(g[2])), atoi(g[3]),
		atoi(g[4]), atoi(g[5]), atoi(g[6]), 0, time.UTC)
	if t.Year() < 1900 || t.Year() > 2200 {
		return time.Time{}, false
	}
	return t, true
}

// HoraDePared convierte un INSTANTE (la fecha de modificación de un fichero, la hora que manda el
// móvil en milisegundos…) a la «hora de pared» de casa, guardada como si fuera UTC. Es el mismo
// convenio que usa la fecha EXIF (que ya viene como hora de pared, sin zona): así una foto sin
// EXIF hecha a las 12:43 se enseña a las 12:43 y cae en su día, y no una o dos horas antes.
func HoraDePared(t time.Time) time.Time {
	l := t.In(time.Local)
	return time.Date(l.Year(), l.Month(), l.Day(), l.Hour(), l.Minute(), l.Second(), 0, time.UTC)
}

func ejecutar(ctx context.Context, nombre string, args ...string) (string, error) {
	ctx, cancelar := context.WithTimeout(ctx, 30*time.Second)
	defer cancelar()
	cmd := exec.CommandContext(ctx, nombre, args...)
	out, err := cmd.Output()
	return string(out), err
}

func atoi(s string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(s))
	return n
}

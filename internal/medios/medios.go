// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Paquete medios: reconoce el tipo de fichero y lee sus metadatos (dimensiones, orientación
// y fecha de toma) apoyándose en herramientas del sistema ya instaladas:
//   - fotos: libvips (vipsheader) — lee cabecera y EXIF de JPEG, PNG, WebP, HEIC/HEIF, AVIF…
//   - vídeos: ffprobe — dimensiones, duración y fecha de creación (ver fechaVideo: el
//     «creation_time» de un MP4/MOV es un instante en UTC y se pasa a hora de casa).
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
	// Fecha y hora dentro del nombre del fichero: «VID_20260714_223001.mp4», «20260714-223001.mov»…
	reFechaNombre = regexp.MustCompile(`(?:^|\D)((?:19|20)\d{2})(\d{2})(\d{2})[_-](\d{2})(\d{2})(\d{2})(?:\D|$)`)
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
	return LeerNombrado(ctx, ruta, tipo, filepath.Base(ruta))
}

// LeerNombrado es Leer cuando el fichero está en una ruta temporal y se conoce su nombre ORIGINAL
// (el del teléfono o la cámara), que ayuda a acertar con la hora de los vídeos (ver fechaVideo).
func LeerNombrado(ctx context.Context, ruta, tipo, nombreOriginal string) Metadatos {
	if tipo == "video" {
		return leerVideo(ctx, ruta, nombreOriginal)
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

// sondaVideo es lo que nos interesa de la salida JSON de ffprobe.
type sondaVideo struct {
	Streams []struct {
		CodecType string `json:"codec_type"`
		Width     int    `json:"width"`
		Height    int    `json:"height"`
	} `json:"streams"`
	Format struct {
		Duration string            `json:"duration"`
		Tags     map[string]string `json:"tags"`
	} `json:"format"`
}

func sondearVideo(ctx context.Context, ruta string) (sondaVideo, bool) {
	var datos sondaVideo
	out, err := ejecutar(ctx, "ffprobe", "-v", "quiet", "-print_format", "json",
		"-show_format", "-show_streams", ruta)
	if err != nil || json.Unmarshal([]byte(out), &datos) != nil {
		return datos, false
	}
	return datos, true
}

func leerVideo(ctx context.Context, ruta, nombreOriginal string) Metadatos {
	m := Metadatos{Tipo: "video", Orientacion: 1}
	datos, ok := sondearVideo(ctx, ruta)
	if !ok {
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
	if t, ok := fechaVideo(datos.Format.Tags, nombreOriginal); ok {
		m.Tomada = t
		m.TomadaOrigen = "exif"
	}
	return m
}

// FechasVideo vuelve a leer un vídeo ya guardado y devuelve su fecha con el criterio ANTIGUO
// (hasta la 0.8.4: el «creation_time» tal cual, es decir, en UTC) y con el ACTUAL (fechaVideo).
// Sirve al arreglo de una sola vez de los vídeos ya guardados. ok = false si no se pudo leer o
// el vídeo no trae fecha.
func FechasVideo(ctx context.Context, ruta, nombreOriginal string) (antigua, actual time.Time, ok bool) {
	datos, leido := sondearVideo(ctx, ruta)
	if !leido {
		return time.Time{}, time.Time{}, false
	}
	antigua, hayAntigua := parseFecha(etiqueta(datos.Format.Tags, "creation_time"))
	actual, hayActual := fechaVideo(datos.Format.Tags, nombreOriginal)
	if !hayAntigua || !hayActual {
		return time.Time{}, time.Time{}, false
	}
	return antigua, actual, true
}

// fechaVideo decide la fecha de toma de un vídeo, como HORA DE PARED (el convenio de toda la
// línea de tiempo), a partir de las etiquetas que da ffprobe y del nombre original del fichero:
//
//  1. Los de Apple traen «com.apple.quicktime.creationdate» con la hora local de la grabación y
//     su desfase («2026-07-14T22:30:00+0200»): es ya la hora de pared; se usa tal cual.
//  2. «creation_time» es, por norma (ISO 14496-12), un INSTANTE en UTC; ffprobe lo enseña acabado
//     en «Z». Los teléfonos Android lo escriben siempre así (se reconocen por la etiqueta
//     «com.android.version»), de modo que se pasa a la hora de casa, igual que las fotos sin EXIF.
//     Guardado tal cual, el vídeo salía una hora antes en invierno y dos en verano.
//  3. Algunas cámaras, saltándose la norma, escriben ahí la hora LOCAL. Si el fichero no es de
//     Android y su nombre lleva fecha y hora («…_20260714_223000…»), se comprueba: si el nombre
//     coincide mejor con la hora tal cual que con la convertida, la cámara escribió hora local y
//     no se toca.
//  4. En cualquier otro caso se sigue la norma: UTC → hora de casa.
func fechaVideo(etiquetas map[string]string, nombreOriginal string) (time.Time, bool) {
	if t, ok := parseFecha(etiqueta(etiquetas, "com.apple.quicktime.creationdate")); ok {
		return t, true
	}
	cruda, ok := parseFecha(etiqueta(etiquetas, "creation_time"))
	if !ok || cruda.Year() < 1971 { // 1904/1970 = «sin fecha» en muchos grabadores
		return time.Time{}, false
	}
	casa := HoraDePared(cruda) // «cruda» es ese instante en UTC
	if etiqueta(etiquetas, "com.android.version") != "" {
		return casa, true
	}
	if n, ok := fechaDeNombre(nombreOriginal); ok && distancia(n, cruda) < distancia(n, casa) {
		return cruda, true // la cámara escribió hora local
	}
	return casa, true
}

// etiqueta busca una etiqueta de ffprobe sin distinguir mayúsculas (según el contenedor cambian).
func etiqueta(etiquetas map[string]string, clave string) string {
	if v, ok := etiquetas[clave]; ok {
		return v
	}
	for k, v := range etiquetas {
		if strings.EqualFold(k, clave) {
			return v
		}
	}
	return ""
}

// fechaDeNombre saca la fecha y hora (de pared) que muchos teléfonos y cámaras ponen en el nombre.
func fechaDeNombre(nombre string) (time.Time, bool) {
	g := reFechaNombre.FindStringSubmatch(filepath.Base(nombre))
	if g == nil {
		return time.Time{}, false
	}
	mes, dia, hora, min, seg := atoi(g[2]), atoi(g[3]), atoi(g[4]), atoi(g[5]), atoi(g[6])
	if mes < 1 || mes > 12 || dia < 1 || dia > 31 || hora > 23 || min > 59 || seg > 59 {
		return time.Time{}, false
	}
	return time.Date(atoi(g[1]), time.Month(mes), dia, hora, min, seg, 0, time.UTC), true
}

func distancia(a, b time.Time) time.Duration {
	d := a.Sub(b)
	if d < 0 {
		d = -d
	}
	return d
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

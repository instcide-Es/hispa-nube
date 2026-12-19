// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Paquete limpia: quita los metadatos (EXIF, GPS, XMP, IPTC, comentarios) de lo que se sirve en
// los ENLACES PÚBLICOS, para que una foto compartida con gente de fuera NO revele dónde ni con
// qué se hizo (crítico por posibles fotos de menores). El ORIGINAL en disco NUNCA se toca: se lee
// y se reescribe una copia limpia al vuelo.
//
// Estrategia (al estilo de «ImagenLimpia» de ClicGest, pero en Go):
//   - JPEG: en Go puro, se eliminan los segmentos de metadatos (APP1..APP15 y comentarios),
//     conservando la imagen tal cual (sin recomprimir, sin perder calidad). Esto cubre el caso
//     mayoritario (las fotos del móvil) y TAMBIÉN las miniaturas (que siempre son JPEG).
//   - PNG: en Go puro, se quitan los trozos de metadatos (tEXt, zTXt, iTXt, eXIf, tIME, …).
//   - GIF: sin EXIF/GPS; se sirve tal cual (no hay metadatos de localización que filtrar).
//   - HEIC/HEIF/WebP/AVIF: se convierte a un JPEG limpio con libvips (keep=none).
//   - Vídeo: se copia sin recomprimir quitando los metadatos del contenedor con ffmpeg.
package limpia

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// LimpiarBytesImagen devuelve los bytes de una imagen JPEG o PNG sin ningún metadato. Si el
// formato no es JPEG ni PNG, devuelve (nil, false): hay que usar la vía de fichero (libvips).
func LimpiarBytesImagen(datos []byte) ([]byte, bool) {
	switch {
	case esJPEG(datos):
		out, err := limpiarJPEG(datos)
		if err != nil {
			return nil, false
		}
		return out, true
	case esPNG(datos):
		out, err := limpiarPNG(datos)
		if err != nil {
			return nil, false
		}
		return out, true
	}
	return nil, false
}

// LimpiarFicheroImagen lee una imagen de disco y escribe en w una copia SIN metadatos.
// Para JPEG/PNG lo hace en Go puro (sin recomprimir); para el resto convierte a JPEG limpio con
// libvips. Devuelve el mime del resultado (p. ej. "image/jpeg").
func LimpiarFicheroImagen(ctx context.Context, ruta, mime string, w io.Writer) (string, error) {
	datos, err := os.ReadFile(ruta)
	if err != nil {
		return "", err
	}
	if out, ok := LimpiarBytesImagen(datos); ok {
		if _, err := w.Write(out); err != nil {
			return "", err
		}
		if esPNG(datos) {
			return "image/png", nil
		}
		return "image/jpeg", nil
	}
	if strings.EqualFold(filepath.Ext(ruta), ".gif") || mime == "image/gif" {
		// GIF no lleva EXIF/GPS: se sirve tal cual.
		if _, err := w.Write(datos); err != nil {
			return "", err
		}
		return "image/gif", nil
	}
	// Formatos sin limpieza nativa (HEIC/HEIF/WebP/AVIF): a JPEG limpio con libvips.
	return "image/jpeg", vipsAJpegLimpio(ctx, ruta, w)
}

// LimpiarVideo copia un vídeo quitando los metadatos del contenedor (creación, GPS…) SIN
// recomprimir (rápido, barato para la Pi). Escribe el resultado en un fichero temporal y lo
// devuelve; el que llama debe borrarlo al terminar.
func LimpiarVideo(ctx context.Context, ruta, dirTmp string) (string, error) {
	if err := os.MkdirAll(dirTmp, 0o750); err != nil {
		return "", err
	}
	ext := strings.ToLower(filepath.Ext(ruta))
	if ext == "" {
		ext = ".mp4"
	}
	salida := filepath.Join(dirTmp, fmt.Sprintf("pub-%d%s", time.Now().UnixNano(), ext))
	ctx, cancelar := context.WithTimeout(ctx, 120*time.Second)
	defer cancelar()
	// -map_metadata -1 y -map_chapters -1 quitan metadatos y capítulos; -c copy = sin recomprimir.
	cmd := exec.CommandContext(ctx, "nice", "-n", "19", "ionice", "-c", "3", "ffmpeg",
		"-y", "-i", ruta, "-map_metadata", "-1", "-map_chapters", "-1",
		"-c", "copy", "-movflags", "+faststart", salida)
	if salidaCmd, err := cmd.CombinedOutput(); err != nil {
		os.Remove(salida)
		return "", fmt.Errorf("ffmpeg limpiando vídeo: %v (%s)", err, recortar(string(salidaCmd), 200))
	}
	return salida, nil
}

// --- JPEG (Go puro) --------------------------------------------------------------------------

func esJPEG(b []byte) bool { return len(b) >= 2 && b[0] == 0xFF && b[1] == 0xD8 }

// limpiarJPEG recorre los segmentos del JPEG y copia todos MENOS los de metadatos:
//   - APP1..APP15 (0xE1..0xEF): EXIF, XMP, IPTC, perfiles, etc.
//   - COM (0xFE): comentarios.
//
// Conserva APP0 (JFIF) y toda la imagen (tablas, cabeceras de trama y los datos tras SOS) tal
// cual: NO se recomprime, no se pierde calidad.
func limpiarJPEG(b []byte) ([]byte, error) {
	if !esJPEG(b) {
		return nil, errors.New("no es JPEG")
	}
	var out bytes.Buffer
	out.Write(b[0:2]) // SOI (FFD8)
	i := 2
	for i+1 < len(b) {
		if b[i] != 0xFF {
			return nil, errors.New("JPEG mal formado (se esperaba un marcador)")
		}
		marcador := b[i+1]
		// Rellenos de 0xFF entre marcadores.
		if marcador == 0xFF {
			i++
			continue
		}
		// SOS (0xDA): empiezan los datos comprimidos; se copia todo el resto sin tocar.
		if marcador == 0xDA {
			out.Write(b[i:])
			return out.Bytes(), nil
		}
		// Marcadores sin carga (RSTn, EOI, TEM): se copian tal cual (2 bytes).
		if marcador == 0xD9 || (marcador >= 0xD0 && marcador <= 0xD7) || marcador == 0x01 {
			out.Write(b[i : i+2])
			i += 2
			continue
		}
		if i+4 > len(b) {
			return nil, errors.New("JPEG truncado")
		}
		longitud := int(binary.BigEndian.Uint16(b[i+2 : i+4])) // incluye los 2 bytes de longitud
		if longitud < 2 || i+2+longitud > len(b) {
			return nil, errors.New("JPEG con longitud de segmento inválida")
		}
		fin := i + 2 + longitud
		esMetadato := (marcador >= 0xE1 && marcador <= 0xEF) || marcador == 0xFE
		if !esMetadato {
			out.Write(b[i:fin]) // conservar (incluido APP0/JFIF y las tablas/cabeceras)
		}
		i = fin
	}
	return out.Bytes(), nil
}

// --- PNG (Go puro) ---------------------------------------------------------------------------

var firmaPNG = []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A}

func esPNG(b []byte) bool { return len(b) >= 8 && bytes.Equal(b[:8], firmaPNG) }

// trozosMetadatoPNG son los trozos que se eliminan (texto y metadatos). El resto (IHDR, PLTE,
// IDAT, IEND, transparencia, gamma, color, físico, animación…) se conserva para que la imagen
// siga viéndose bien.
var trozosMetadatoPNG = map[string]bool{
	"tEXt": true, "zTXt": true, "iTXt": true, // texto (puede llevar EXIF/XMP/comentarios)
	"eXIf": true, // EXIF (puede llevar GPS)
	"tIME": true, // fecha de modificación
}

func limpiarPNG(b []byte) ([]byte, error) {
	if !esPNG(b) {
		return nil, errors.New("no es PNG")
	}
	var out bytes.Buffer
	out.Write(b[:8])
	i := 8
	for i+8 <= len(b) {
		longitud := int(binary.BigEndian.Uint32(b[i : i+4]))
		tipo := string(b[i+4 : i+8])
		fin := i + 12 + longitud // 4 (long) + 4 (tipo) + datos + 4 (CRC)
		if longitud < 0 || fin > len(b) {
			return nil, errors.New("PNG con trozo de longitud inválida")
		}
		if !trozosMetadatoPNG[tipo] {
			out.Write(b[i:fin])
		}
		i = fin
		if tipo == "IEND" {
			break
		}
	}
	return out.Bytes(), nil
}

// --- Formatos exóticos (libvips) -------------------------------------------------------------

// vipsAJpegLimpio convierte una imagen (HEIC/HEIF/WebP/AVIF…) a un JPEG SIN metadatos usando
// libvips (keep=none), aplicando la orientación. Con poca prioridad para no ahogar la Pi.
func vipsAJpegLimpio(ctx context.Context, ruta string, w io.Writer) error {
	ctx, cancelar := context.WithTimeout(ctx, 120*time.Second)
	defer cancelar()
	// vipsthumbnail aplica la rotación por orientación y, con keep=none, no copia ningún
	// metadato. Un tamaño máximo generoso conserva la calidad pero evita imágenes gigantes.
	cmd := exec.CommandContext(ctx, "nice", "-n", "19", "ionice", "-c", "3", "vipsthumbnail",
		ruta, "--size", "4000x4000", "--vips-concurrency=1", "-o", ".jpg[Q=90,keep=none]")
	// vipsthumbnail no escribe a stdout; se usa un temporal y luego se vuelca a w.
	tmp, err := os.CreateTemp("", "pub-limpio-*.jpg")
	if err != nil {
		return err
	}
	rutaTmp := tmp.Name()
	tmp.Close()
	os.Remove(rutaTmp)
	// -o acepta un patrón; pasamos la ruta de salida explícita.
	cmd = exec.CommandContext(ctx, "nice", "-n", "19", "ionice", "-c", "3", "vipsthumbnail",
		ruta, "--size", "4000x4000", "--vips-concurrency=1", "-o", rutaTmp+"[Q=90,keep=none]")
	if out, err := cmd.CombinedOutput(); err != nil {
		os.Remove(rutaTmp)
		return fmt.Errorf("vipsthumbnail: %v (%s)", err, recortar(string(out), 200))
	}
	defer os.Remove(rutaTmp)
	f, err := os.Open(rutaTmp)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(w, f)
	return err
}

func recortar(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}

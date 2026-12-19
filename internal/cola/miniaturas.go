// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Paquete cola, parte de miniaturas: genera las miniaturas de cada foto/vídeo con libvips
// (y ffmpeg para el fotograma de los vídeos). Siempre con nice/ionice para no ahogar la Pi.
package cola

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"hispanube/internal/fotos"
	"hispanube/internal/huella"
)

// Tamaños de miniatura:
//   - "rejilla": cuadrada recortada, para la cuadrícula de la línea de tiempo.
//   - "grande":  encajada (sin recortar), para la vista ampliada (así no servimos el original
//     entero al mirar; el original solo se baja con el botón de descargar).
const (
	TamRejilla = "rejilla"
	TamGrande  = "grande"

	ladoRejilla    = 400  // px (cuadrada)
	ladoGrande     = 1600 // px (lado mayor)
	calidadRejilla = 80
	calidadGrande  = 82
)

// RutaMini devuelve la ruta en disco de una miniatura (sharded por los 2 primeros hex del hash).
func RutaMini(base, hash, tam string) string {
	sub := "00"
	if len(hash) >= 2 {
		sub = hash[:2]
	}
	return filepath.Join(base, sub, hash+"_"+tam+".jpg")
}

// generarMiniaturas crea las dos miniaturas de una foto/vídeo. Es idempotente (si ya existen,
// las rehace: así «regenerable» de verdad).
func (c *Cola) generarMiniaturas(ctx context.Context, tipo, hash, rutaOriginal string) error {
	if _, err := os.Stat(rutaOriginal); err != nil {
		return fmt.Errorf("no se encuentra el original: %w", err)
	}
	fuente := rutaOriginal

	// Para vídeo, primero sacamos un fotograma de portada con ffmpeg.
	if tipo == "video" {
		poster, err := c.fotogramaVideo(ctx, hash, rutaOriginal)
		if err != nil {
			return fmt.Errorf("fotograma del vídeo: %w", err)
		}
		defer os.Remove(poster)
		fuente = poster
	}

	rej := RutaMini(c.rutaMiniaturas, hash, TamRejilla)
	gra := RutaMini(c.rutaMiniaturas, hash, TamGrande)
	for _, d := range []string{rej, gra} {
		if err := os.MkdirAll(filepath.Dir(d), 0o750); err != nil {
			return err
		}
	}

	// Rejilla: cuadrada recortada al centro (uniforme, limpia, fácil de mirar).
	if err := c.vipsthumbnail(ctx, fuente,
		fmt.Sprintf("%dx%d", ladoRejilla, ladoRejilla),
		fmt.Sprintf("%s[Q=%d]", rej, calidadRejilla), "centre"); err != nil {
		return fmt.Errorf("miniatura rejilla: %w", err)
	}
	// Grande: encajada sin recortar.
	if err := c.vipsthumbnail(ctx, fuente,
		fmt.Sprintf("%dx%d", ladoGrande, ladoGrande),
		fmt.Sprintf("%s[Q=%d]", gra, calidadGrande), ""); err != nil {
		return fmt.Errorf("miniatura grande: %w", err)
	}
	return nil
}

// vipsthumbnail ejecuta vipsthumbnail con poca prioridad y un solo hilo (la Pi comparte con Plex).
// Si recorte != "", recorta para rellenar el tamaño (cuadradas); si "", encaja sin recortar.
func (c *Cola) vipsthumbnail(ctx context.Context, fuente, tamano, salida, recorte string) error {
	args := []string{fuente, "--size", tamano, "--vips-concurrency=1", "-o", salida}
	if recorte != "" {
		args = append(args, "--smartcrop", recorte)
	}
	return c.ejecutarAmable(ctx, 120*time.Second, "vipsthumbnail", args...)
}

// fotogramaVideo saca un fotograma de portada del vídeo a un JPG temporal.
func (c *Cola) fotogramaVideo(ctx context.Context, hash, rutaVideo string) (string, error) {
	salida := filepath.Join(c.rutaMiniaturas, "tmp-"+hash+".jpg")
	if err := os.MkdirAll(filepath.Dir(salida), 0o750); err != nil {
		return "", err
	}
	// -ss 1 s: saltar al segundo 1 (evita el negro inicial); un solo fotograma, escalado.
	err := c.ejecutarAmable(ctx, 120*time.Second, "ffmpeg",
		"-y", "-ss", "1", "-i", rutaVideo, "-frames:v", "1",
		"-vf", "scale='min(1600,iw)':-2", "-q:v", "3", salida)
	if err != nil {
		// Reintento sin salto, por si el vídeo dura menos de 1 s.
		err = c.ejecutarAmable(ctx, 120*time.Second, "ffmpeg",
			"-y", "-i", rutaVideo, "-frames:v", "1",
			"-vf", "scale='min(1600,iw)':-2", "-q:v", "3", salida)
	}
	if err != nil {
		return "", err
	}
	return salida, nil
}

// ejecutarAmable lanza un comando externo envuelto en nice + ionice (clase idle) para que no
// compita con Plex, Nextcloud ni las copias. Devuelve error con la salida si falla.
func (c *Cola) ejecutarAmable(ctx context.Context, limite time.Duration, prog string, args ...string) error {
	ctx, cancelar := context.WithTimeout(ctx, limite)
	defer cancelar()
	// nice -n 19 (lo más amable) ionice -c 3 (solo disco cuando nadie más lo use) <prog> <args>
	completos := append([]string{"-n", "19", "ionice", "-c", "3", prog}, args...)
	cmd := exec.CommandContext(ctx, "nice", completos...)
	salida, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %v (%s)", prog, err, recortar(string(salida), 300))
	}
	return nil
}

func recortar(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}

// --- Huella perceptual (fase 5a) -------------------------------------------------------------

// calcularHuella calcula y guarda la huella perceptual (dHash) de una foto a partir de su
// miniatura GRANDE ya generada (barato, sin IA). Los vídeos no llevan huella ('nd').
func (c *Cola) calcularHuella(ctx context.Context, fotoID int64, tipo, hash string) {
	if tipo == "video" {
		_ = fotos.FijarHuella(ctx, c.bd, fotoID, "", "nd")
		return
	}
	ruta := RutaMini(c.rutaMiniaturas, hash, TamGrande)
	dh, err := huella.DeFicheroJPEG(ruta)
	if err != nil {
		_ = fotos.FijarHuella(ctx, c.bd, fotoID, "", "error")
		return
	}
	_ = fotos.FijarHuella(ctx, c.bd, fotoID, dh, "hecha")
}

// unaHuellaPendiente procesa UNA foto cuya huella aún está pendiente (relleno de las fotos que ya
// existían antes de esta versión). Devuelve true si hizo algo. Usa la capacidad ociosa de la cola.
func (c *Cola) unaHuellaPendiente(ctx context.Context) bool {
	pendientes, err := fotos.PendientesHuella(ctx, c.bd, 1)
	if err != nil || len(pendientes) == 0 {
		return false
	}
	f := pendientes[0]
	c.calcularHuella(ctx, f.ID, f.Tipo, f.Hash)
	return true
}

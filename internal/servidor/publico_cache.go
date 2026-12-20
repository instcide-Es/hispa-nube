// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Caché y control de carga de las LIMPIEZAS de metadatos de lo público (N-15).
//
// Servir una foto/vídeo por un enlace público implica limpiar EXIF/GPS al vuelo (una imagen con
// libvips para HEIC/WebP/AVIF, un vídeo con ffmpeg). Eso es CARO y lo puede disparar cualquiera
// SIN cuenta. Para que un puñado de descargas simultáneas no tumben la Pi:
//   - semáforo GLOBAL (unas pocas limpiezas caras a la vez; el resto espera un poco o recibe 429),
//   - CACHÉ del resultado ya limpio por hash de contenido: la misma foto/vídeo se limpia UNA vez y
//     las siguientes descargas sirven el fichero guardado (con tope de tamaño y purga por antigüedad).
//
// La limpieza SIEMPRE se aplica: nunca se sirve el original con metadatos.
package servidor

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"hispanube/internal/limpia"
)

// maxCachePublico es el tope de tamaño de la caché de medios públicos limpios (se purga lo más
// viejo al pasarse). 1 GiB va de sobra y es regenerable (se puede borrar sin perder nada).
const maxCachePublico = 1 << 30

// dirCachePublico es la carpeta de la caché (bajo «datos», que es escribible por el servicio).
func (s *Servidor) dirCachePublico() string {
	return filepath.Join(s.cfg.RutaDatos, "cache", "publico")
}

// rutaCachePublico es la ruta del fichero limpio para un medio. La clave es el hash de contenido
// (sha256 hex, seguro para un nombre de fichero): misma foto/vídeo ⇒ mismo limpio (deduplica).
func (s *Servidor) rutaCachePublico(tipo, hash string) string {
	return filepath.Join(s.dirCachePublico(), tipo+"-"+hash)
}

// mimeImagenLimpia devuelve el Content-Type del resultado limpio de una imagen: JPEG/PNG/GIF se
// conservan; el resto (HEIC/WebP/AVIF) sale como JPEG (igual que hace el paquete limpia).
func mimeImagenLimpia(mime string) string {
	switch strings.ToLower(mime) {
	case "image/png":
		return "image/png"
	case "image/gif":
		return "image/gif"
	default:
		return "image/jpeg"
	}
}

// tomarSemLimpieza intenta coger un hueco del semáforo de limpiezas caras. Espera un poco; si en
// ese tiempo no hay hueco (o el cliente se va), devuelve false (el handler responde 429).
func (s *Servidor) tomarSemLimpieza(ctx context.Context) bool {
	select {
	case s.semLimpieza <- struct{}{}:
		return true
	case <-time.After(6 * time.Second):
		return false
	case <-ctx.Done():
		return false
	}
}

func (s *Servidor) soltarSemLimpieza() { <-s.semLimpieza }

// servirLimpioCacheado sirve un medio público YA LIMPIO de metadatos, usando la caché por hash y
// el semáforo global. tipo es "img" o "vid". comoAdjunto decide attachment (descargar) o inline.
func (s *Servidor) servirLimpioCacheado(w http.ResponseWriter, r *http.Request,
	tipo, hash, rutaOrig, mimeOrig, nombre string, comoAdjunto bool) {

	cachePath := s.rutaCachePublico(tipo, hash)

	// 1) ¿Ya está limpio en caché? Servirlo (y refrescar su fecha para la purga por antigüedad).
	if f, err := os.Open(cachePath); err == nil {
		_ = os.Chtimes(cachePath, time.Now(), time.Now())
		defer f.Close()
		s.servirFicheroCache(w, r, f, tipo, mimeOrig, nombre, comoAdjunto)
		return
	}

	// 2) No está: hay que limpiarlo. Coger hueco del semáforo (o 429 si está la nube ocupada).
	if !s.tomarSemLimpieza(r.Context()) {
		http.Error(w, "La nube está ocupada preparando descargas. Prueba dentro de unos segundos.", http.StatusTooManyRequests)
		return
	}
	defer s.soltarSemLimpieza()

	// Otro pudo generarlo mientras esperábamos el hueco: volver a mirar.
	if f, err := os.Open(cachePath); err == nil {
		_ = os.Chtimes(cachePath, time.Now(), time.Now())
		defer f.Close()
		s.servirFicheroCache(w, r, f, tipo, mimeOrig, nombre, comoAdjunto)
		return
	}

	if err := s.producirLimpio(r.Context(), tipo, cachePath, rutaOrig, mimeOrig); err != nil {
		s.registro.Error("preparar medio público limpio", "tipo", tipo, "hash", hash, "error", err)
		http.Error(w, "no se pudo preparar la descarga", http.StatusInternalServerError)
		return
	}
	f, err := os.Open(cachePath)
	if err != nil {
		http.Error(w, "no se pudo preparar la descarga", http.StatusInternalServerError)
		return
	}
	defer f.Close()
	s.servirFicheroCache(w, r, f, tipo, mimeOrig, nombre, comoAdjunto)
}

// servirFicheroCache manda al cliente el fichero ya limpio con las cabeceras adecuadas.
func (s *Servidor) servirFicheroCache(w http.ResponseWriter, r *http.Request, f *os.File,
	tipo, mimeOrig, nombre string, comoAdjunto bool) {

	info, err := f.Stat()
	if err != nil {
		http.Error(w, "no se pudo preparar la descarga", http.StatusInternalServerError)
		return
	}
	ct := mimeOrig
	if tipo == "img" {
		ct = mimeImagenLimpia(mimeOrig)
	}
	disp := "inline"
	if comoAdjunto {
		disp = "attachment"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", disp+`; filename="`+nombre+`"`)
	w.Header().Set("Cache-Control", "private, no-store")
	http.ServeContent(w, r, nombre, info.ModTime(), f) // soporta rangos (seek de vídeo)
}

// producirLimpio genera el fichero limpio en la caché (de forma atómica: a un temporal y rename).
func (s *Servidor) producirLimpio(ctx context.Context, tipo, cachePath, rutaOrig, mimeOrig string) error {
	dir := filepath.Dir(cachePath)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	if tipo == "vid" {
		salida, err := limpia.LimpiarVideo(ctx, rutaOrig, filepath.Join(s.cfg.RutaDatos, "tmp", "publico"))
		if err != nil {
			return err
		}
		if err := os.Rename(salida, cachePath); err != nil {
			os.Remove(salida)
			return err
		}
		return nil
	}
	// Imagen: limpiar a un temporal en la MISMA carpeta (para que el rename sea atómico).
	tmp, err := os.CreateTemp(dir, "tmp-*")
	if err != nil {
		return err
	}
	tmpNombre := tmp.Name()
	if _, err := limpia.LimpiarFicheroImagen(ctx, rutaOrig, mimeOrig, tmp); err != nil {
		tmp.Close()
		os.Remove(tmpNombre)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpNombre)
		return err
	}
	if err := os.Rename(tmpNombre, cachePath); err != nil {
		os.Remove(tmpNombre)
		return err
	}
	return nil
}

// purgarCachePublico mantiene la caché por debajo del tope borrando lo más viejo (LRU por fecha).
func (s *Servidor) purgarCachePublico() {
	dir := s.dirCachePublico()
	entradas, err := os.ReadDir(dir)
	if err != nil {
		return // aún no existe: nada que purgar
	}
	type item struct {
		ruta string
		tam  int64
		mod  time.Time
	}
	var items []item
	var total int64
	for _, e := range entradas {
		if e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		items = append(items, item{filepath.Join(dir, e.Name()), info.Size(), info.ModTime()})
		total += info.Size()
	}
	if total <= maxCachePublico {
		return
	}
	sort.Slice(items, func(i, j int) bool { return items[i].mod.Before(items[j].mod) }) // viejo primero
	for _, x := range items {
		if total <= maxCachePublico {
			break
		}
		if os.Remove(x.ruta) == nil {
			total -= x.tam
		}
	}
}

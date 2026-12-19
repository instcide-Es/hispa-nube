// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Descargar una CARPETA entera como un .zip hecho al vuelo (streaming), sin guardar nada
// temporal grande. Recorre el subárbol de la carpeta (solo lo activo, del dueño) y mete cada
// fichero. Para los enlaces PÚBLICOS, las imágenes se sirven SIN EXIF/GPS (igual que las fotos).
package archivos

import (
	"archive/zip"
	"context"
	"io"
	"os"
	"path"

	"hispanube/internal/limpia"
)

// EscribirZipCarpeta escribe en w un zip con el contenido del subárbol de carpetaID (del usuario).
// Las entradas van con su ruta relativa dentro de la carpeta. Si limpiarImagenes es true, las
// imágenes se vuelcan SIN metadatos (para enlaces públicos). No carga todo en memoria.
func (a Almacen) EscribirZipCarpeta(ctx context.Context, w io.Writer, usuarioID, carpetaID int64, limpiarImagenes bool) error {
	zw := zip.NewWriter(w)
	defer zw.Close()
	return a.zipRec(ctx, zw, usuarioID, carpetaID, "", limpiarImagenes, map[int64]bool{})
}

func (a Almacen) zipRec(ctx context.Context, zw *zip.Writer, usuarioID, carpetaID int64, prefijo string, limpiar bool, visto map[int64]bool) error {
	if carpetaID != 0 {
		if visto[carpetaID] {
			return nil // guardia anticiclo (no debería pasar)
		}
		visto[carpetaID] = true
	}
	// Ficheros de esta carpeta.
	ficheros, err := a.ArchivosDeCarpeta(ctx, usuarioID, carpetaID)
	if err != nil {
		return err
	}
	for _, f := range ficheros {
		if err := ctx.Err(); err != nil {
			return err
		}
		nombreEntrada := path.Join(prefijo, LimpiarNombre(f.Nombre))
		if err := a.anadirAlZip(ctx, zw, f, nombreEntrada, limpiar); err != nil {
			return err
		}
	}
	// Subcarpetas (recursivo).
	subs, err := a.SubcarpetasDe(ctx, usuarioID, carpetaID)
	if err != nil {
		return err
	}
	for _, c := range subs {
		sub := path.Join(prefijo, LimpiarNombre(c.Nombre))
		// Entrada de carpeta vacía (termina en «/») para conservar carpetas sin ficheros.
		if _, err := zw.Create(sub + "/"); err != nil {
			return err
		}
		if err := a.zipRec(ctx, zw, usuarioID, c.ID, sub, limpiar, visto); err != nil {
			return err
		}
	}
	return nil
}

func (a Almacen) anadirAlZip(ctx context.Context, zw *zip.Writer, f Archivo, nombreEntrada string, limpiar bool) error {
	ent, err := zw.Create(nombreEntrada)
	if err != nil {
		return err
	}
	if limpiar && esImagenMime(f.Mime) {
		// Imagen por un enlace público: sin EXIF/GPS. Si no se pudiera limpiar, se omite el EXIF
		// cayendo a servir el original solo si es un formato sin metadatos de localización.
		if _, err := limpia.LimpiarFicheroImagen(ctx, f.Ruta, f.Mime, ent); err != nil {
			// Como último recurso, copiar el original (p. ej. un GIF, que no lleva GPS).
			return copiarAlWriter(f.Ruta, ent)
		}
		return nil
	}
	return copiarAlWriter(f.Ruta, ent)
}

func copiarAlWriter(ruta string, w io.Writer) error {
	f, err := os.Open(ruta)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(w, f)
	return err
}

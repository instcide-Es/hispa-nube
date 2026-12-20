// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package nucleo

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// TamanoMaximo: el servidor no admite ficheros de más de 2 GiB (tamanoMaxFichero).
const TamanoMaximo = 2 << 30

// extensiones que admite el servidor en esta API (internal/medios: extsFoto y extsVideo). Lo que
// no esté aquí el servidor lo rechaza con «formato no admitido», así que ni se calcula su hash.
var extensiones = map[string]bool{
	".jpg": true, ".jpeg": true, ".png": true, ".webp": true, ".gif": true,
	".heic": true, ".heif": true, ".avif": true,
	".mp4": true, ".mov": true, ".m4v": true,
}

// Admitido dice si el servidor admite un fichero con ese nombre (fotos y vídeos).
func Admitido(nombre string) bool {
	return extensiones[strings.ToLower(filepath.Ext(nombre))]
}

// EsBasura: carpetas que no son de nadie (como Carpetas.esBasura de la app): las ocultas
// (empiezan por punto), las de miniaturas o caché y las del sistema de Windows.
func EsBasura(nombre string) bool {
	n := strings.TrimSpace(nombre)
	if strings.HasPrefix(n, ".") || strings.HasPrefix(n, "$") {
		return true
	}
	switch strings.ToLower(n) {
	case "thumbnails", "cache", "system volume information", "appdata", "node_modules":
		return true
	}
	return false
}

// Origen es la procedencia que se manda a la nube con cada fichero: la RUTA de su carpeta, como
// hace la app Android (Carpetas.origen), con «/». Si la carpeta cuelga de la carpeta personal se
// manda relativa a ella («Imágenes/Vacaciones»), para no mandar a la nube el nombre de la cuenta
// de Windows; si no, la ruta sin la letra de la unidad («Fotos/2020»).
//
// Las carpetas personales de Windows se llaman en inglés en el disco aunque Windows las enseñe en
// español («Pictures», «Documents»…): se mandan con el nombre que ve la persona, para que en la
// web la colección salga como «Documentos» y no como «Documents».
func Origen(carpeta, personal string) string {
	limpia := func(s string) string {
		s = strings.ReplaceAll(strings.TrimSpace(s), "\\", "/")
		for strings.Contains(s, "//") {
			s = strings.ReplaceAll(s, "//", "/")
		}
		return strings.TrimRight(s, "/")
	}
	c, p := limpia(carpeta), limpia(personal)
	if p != "" && len(c) > len(p) && strings.EqualFold(c[:len(p)], p) && c[len(p)] == '/' {
		tramos := strings.Split(strings.Trim(c[len(p):], "/"), "/")
		i := 0
		if len(tramos) > 1 && strings.HasPrefix(strings.ToLower(tramos[0]), "onedrive") {
			i = 1 // carpetas personales movidas a OneDrive
		}
		if es, ok := carpetasDeWindows[strings.ToLower(tramos[i])]; ok {
			tramos[i] = es
		}
		return strings.Join(tramos, "/")
	}
	if p != "" && strings.EqualFold(c, p) {
		return ""
	}
	if len(c) >= 2 && c[1] == ':' { // letra de unidad
		c = c[2:]
	}
	return strings.Trim(c, "/")
}

var carpetasDeWindows = map[string]string{
	"pictures": "Imágenes", "documents": "Documentos", "videos": "Vídeos", "music": "Música",
	"desktop": "Escritorio", "downloads": "Descargas",
}

// Recorrido es lo que sale de mirar las carpetas elegidas.
type Recorrido struct {
	Elementos   []Elemento
	NoAdmitidos int      // ficheros que no son fotos ni vídeos (esta API no los admite)
	Grandes     int      // fotos/vídeos de más de 2 GiB (el servidor no los admite)
	EnLaNube    int      // marcadores de OneDrive y similares que no están en el disco
	Ilegibles   []string // carpetas elegidas que no se han podido leer (no existen, sin permiso…)
}

// Listar recorre las carpetas elegidas (y sus subcarpetas) y devuelve las fotos y vídeos que hay.
// No sigue enlaces. Los ficheros tocados hace menos de «reposo» se dejan para la próxima pasada
// (pueden estar a medio escribir).
func Listar(carpetas []string, personal string, reposo time.Duration) Recorrido {
	var rec Recorrido
	vistos := map[string]bool{}
	ahora := time.Now()
	for _, raiz := range carpetas {
		raiz = strings.TrimSpace(raiz)
		if raiz == "" {
			continue
		}
		raiz = filepath.Clean(raiz)
		if info, err := os.Stat(raiz); err != nil || !info.IsDir() {
			rec.Ilegibles = append(rec.Ilegibles, raiz)
			continue
		}
		_ = filepath.WalkDir(raiz, func(ruta string, d fs.DirEntry, err error) error {
			if err != nil {
				if d != nil && d.IsDir() {
					return fs.SkipDir // carpeta sin permiso: se salta y se sigue
				}
				return nil
			}
			if d.IsDir() {
				if ruta != raiz && (EsBasura(d.Name()) || ocultoDelSistema(d)) {
					return fs.SkipDir
				}
				return nil
			}
			if !d.Type().IsRegular() {
				return nil
			}
			if !Admitido(d.Name()) {
				rec.NoAdmitidos++
				return nil
			}
			if strings.HasPrefix(d.Name(), ".") || strings.HasPrefix(d.Name(), "~$") {
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return nil
			}
			if soloEnLaNube(info) {
				rec.EnLaNube++
				return nil
			}
			tam := info.Size()
			if tam <= 0 {
				return nil
			}
			if tam > TamanoMaximo {
				rec.Grandes++
				return nil
			}
			if reposo > 0 && ahora.Sub(info.ModTime()) < reposo {
				return nil // recién tocado: puede estar a medio escribir
			}
			clave := ruta
			if insensible {
				clave = strings.ToLower(ruta)
			}
			if vistos[clave] {
				return nil // dos carpetas elegidas, una dentro de la otra
			}
			vistos[clave] = true
			rec.Elementos = append(rec.Elementos, Elemento{
				Ruta:   ruta,
				ModMS:  info.ModTime().UnixMilli(),
				Nombre: d.Name(),
				Tamano: tam,
				Origen: Origen(filepath.Dir(ruta), personal),
			})
			return nil
		})
	}
	// Lo más nuevo primero: lo de hoy llega a la nube antes que el archivo de hace diez años.
	sort.SliceStable(rec.Elementos, func(i, j int) bool { return rec.Elementos[i].ModMS > rec.Elementos[j].ModMS })
	return rec
}

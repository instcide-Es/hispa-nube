// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Paquete config: lee la configuración de Hispa Nube de un fichero sencillo
// de líneas «clave = valor» (con comentarios con #). Sin secretos en el código.
package config

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Config reúne todos los ajustes del servidor.
type Config struct {
	Direccion string // dirección de escucha (por diseño, 127.0.0.1: detrás de nginx)
	Puerto    string // puerto local (por defecto 8095)
	RutaBD    string // fichero SQLite de la base de datos
	RutaDatos string // carpeta de datos (base de datos y temporales)

	// Fase 1: dónde viven las fotos.
	RutaOriginales string // originales intactos (disco grande)
	RutaMiniaturas string // caché de miniaturas (regenerable)

	// Fase 4: dónde viven los archivos/documentos (zona propia, separada de las fotos).
	RutaArchivos string

	// Cola de miniaturas «domada».
	TrabajadoresMiniaturas int // cuántas miniaturas a la vez (pocas, la Pi comparte con Plex)

	// Cuota de espacio por usuario por defecto, en MB. 0 = sin límite. Se puede afinar por
	// usuario desde el panel de administración (la cuota del usuario, si es > 0, manda).
	CuotaMBDefecto int

	// Dirección PÚBLICA que se mete en el QR de «Conectar un móvil» (la que usará la app, p. ej.
	// la del dominio público). Si queda vacía, se deduce de la petición. NO va en el repositorio:
	// se pone en el config real (no versionado).
	UrlPublica string
}

// valoresPorDefecto devuelve una configuración razonable antes de leer el fichero.
func valoresPorDefecto() Config {
	return Config{
		Direccion:              "127.0.0.1",
		Puerto:                 "8095",
		RutaDatos:              "/srv/hispa-nube/datos",
		RutaBD:                 "", // si queda vacío, se deriva de RutaDatos
		RutaOriginales:         "/srv/hispa-nube/originales",
		RutaMiniaturas:         "/srv/hispa-nube/miniaturas",
		RutaArchivos:           "", // si queda vacío, se deriva de RutaOriginales (ver completar)
		TrabajadoresMiniaturas: 1,
		CuotaMBDefecto:         0, // 0 = sin límite (se puede poner un tope en el config)
	}
}

// Cargar lee el fichero de configuración y lo mezcla con los valores por defecto.
// Si el fichero no existe, se usan los valores por defecto (arranque sin configurar).
func Cargar(ruta string) (Config, error) {
	cfg := valoresPorDefecto()

	f, err := os.Open(ruta)
	if err != nil {
		if os.IsNotExist(err) {
			return completar(cfg), nil
		}
		return Config{}, fmt.Errorf("abrir configuración: %w", err)
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	nLinea := 0
	for sc.Scan() {
		nLinea++
		linea := strings.TrimSpace(sc.Text())
		if linea == "" || strings.HasPrefix(linea, "#") {
			continue
		}
		clave, valor, ok := strings.Cut(linea, "=")
		if !ok {
			return Config{}, fmt.Errorf("línea %d: se esperaba «clave = valor»: %q", nLinea, linea)
		}
		clave = strings.TrimSpace(clave)
		valor = strings.TrimSpace(valor)
		switch clave {
		case "direccion":
			cfg.Direccion = valor
		case "puerto":
			if _, err := strconv.Atoi(valor); err != nil {
				return Config{}, fmt.Errorf("línea %d: puerto no numérico: %q", nLinea, valor)
			}
			cfg.Puerto = valor
		case "ruta_datos":
			cfg.RutaDatos = valor
		case "base_datos":
			cfg.RutaBD = valor
		case "ruta_originales":
			cfg.RutaOriginales = valor
		case "ruta_miniaturas":
			cfg.RutaMiniaturas = valor
		case "ruta_archivos":
			cfg.RutaArchivos = valor
		case "trabajadores_miniaturas":
			n, err := strconv.Atoi(valor)
			if err != nil || n < 1 {
				return Config{}, fmt.Errorf("línea %d: trabajadores_miniaturas debe ser un entero ≥ 1: %q", nLinea, valor)
			}
			cfg.TrabajadoresMiniaturas = n
		case "cuota_mb_defecto":
			n, err := strconv.Atoi(valor)
			if err != nil || n < 0 {
				return Config{}, fmt.Errorf("línea %d: cuota_mb_defecto debe ser un entero ≥ 0 (0 = sin límite): %q", nLinea, valor)
			}
			cfg.CuotaMBDefecto = n
		case "url_publica":
			cfg.UrlPublica = strings.TrimRight(valor, "/")
		default:
			return Config{}, fmt.Errorf("línea %d: clave desconocida: %q", nLinea, clave)
		}
	}
	if err := sc.Err(); err != nil {
		return Config{}, fmt.Errorf("leer configuración: %w", err)
	}
	return completar(cfg), nil
}

// completar rellena los campos derivados que hayan quedado vacíos.
func completar(cfg Config) Config {
	if cfg.RutaBD == "" {
		cfg.RutaBD = filepath.Join(cfg.RutaDatos, "hispa-nube.db")
	}
	if cfg.RutaArchivos == "" {
		// Por defecto, junto a los originales (misma zona de disco grande), pero en su propia
		// carpeta «archivos» para no mezclarse con las fotos.
		cfg.RutaArchivos = filepath.Join(filepath.Dir(cfg.RutaOriginales), "archivos")
	}
	if cfg.TrabajadoresMiniaturas < 1 {
		cfg.TrabajadoresMiniaturas = 1
	}
	return cfg
}

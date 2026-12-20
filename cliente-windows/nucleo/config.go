// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package nucleo

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Version del cliente de escritorio.
const Version = "0.1"

// Config es lo que el cliente recuerda entre arranques (config.json). Aquí NO hay contraseña ni
// token: la contraseña no se guarda nunca y el token va aparte, cifrado (ver AlmacenToken).
type Config struct {
	Usuario       string   `json:"usuario"`
	Nombre        string   `json:"nombre"`
	Carpetas      []string `json:"carpetas"`
	Pausado       bool     `json:"pausado"`
	UltimaCopiaMS int64    `json:"ultima_copia_ms"`
	// Servidor permite, en ESTE equipo, usar otra dirección que la grabada en el programa.
	// Normalmente va vacío.
	Servidor string `json:"servidor,omitempty"`
}

// AlmacenToken guarda el token de acceso de forma segura (en Windows, cifrado con DPAPI).
type AlmacenToken interface {
	Leer() (string, error) // "" si no hay
	Guardar(token string) error
	Borrar() error
}

func leerConfig(ruta string) Config {
	var c Config
	if b, err := os.ReadFile(ruta); err == nil {
		_ = json.Unmarshal(b, &c)
	}
	return c
}

func guardarConfig(ruta string, c Config) error {
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return EscribirAtomico(ruta, b, 0o600)
}

// LimpiarCarpetas quita vacías y repetidas, y las deja como rutas limpias.
func LimpiarCarpetas(l []string) []string {
	var out []string
	visto := map[string]bool{}
	for _, c := range l {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		c = filepath.Clean(c)
		k := c
		if insensible {
			k = strings.ToLower(c)
		}
		if !visto[k] {
			visto[k] = true
			out = append(out, c)
		}
	}
	return out
}

// HaceCuanto dice en español cuánto hace de «t» («hace 5 minutos»). Con t cero, «todavía no».
func HaceCuanto(t, ahora time.Time) string {
	if t.IsZero() {
		return "todavía no"
	}
	d := ahora.Sub(t)
	switch {
	case d < 90*time.Second:
		return "hace un momento"
	case d < time.Hour:
		return "hace " + strconv.Itoa(int(d.Minutes())) + " minutos"
	case d < 2*time.Hour:
		return "hace una hora"
	case d < 24*time.Hour:
		return "hace " + strconv.Itoa(int(d.Hours())) + " horas"
	case d < 48*time.Hour:
		return "ayer"
	}
	return "hace " + strconv.Itoa(int(d.Hours()/24)) + " días"
}

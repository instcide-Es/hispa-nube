// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package nucleo

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	// MaxFallos: fallos seguidos (no definitivos) de un fichero antes de dejarlo como «no se pudo».
	MaxFallos = 3
	// ReintentoFallida: cada cuánto se vuelve a probar solo uno que no se pudo (una semana).
	ReintentoFallida = 7 * 24 * time.Hour
)

type entrada struct {
	ModMS   int64  `json:"m"`
	Tamano  int64  `json:"t"`
	Hash    string `json:"h,omitempty"`
	Estado  string `json:"e"` // pendiente | copiada | fallida
	Fallos  int    `json:"f,omitempty"`
	FalloMS int64  `json:"fm,omitempty"`
}

// Registro recuerda qué ficheros ya se han copiado (por su ruta, fecha de modificación y tamaño)
// y guarda el hash calculado para no recalcularlo cada vez. Es el BaseLocal de la app Android,
// en un fichero JSON. Si se pierde, no pasa nada: el servidor rechaza los duplicados por su hash.
//
// También recuerda los que NO se pudieron copiar («fallida»): no se reintentan en cada pasada.
// Se vuelven a probar si el fichero cambia, al cabo de una semana o con «Copiar ahora».
type Registro struct {
	mu      sync.Mutex
	ruta    string
	datos   map[string]*entrada
	sucio   bool
	guardad time.Time
	ahora   func() time.Time
}

type registroDisco struct {
	Version  int                 `json:"version"`
	Ficheros map[string]*entrada `json:"ficheros"`
}

// AbrirRegistro lee el registro de «ruta» (si no existe o está roto, empieza vacío).
func AbrirRegistro(ruta string) *Registro {
	r := &Registro{ruta: ruta, datos: map[string]*entrada{}, ahora: time.Now, guardad: time.Now()}
	if b, err := os.ReadFile(ruta); err == nil {
		var d registroDisco
		if json.Unmarshal(b, &d) == nil && d.Ficheros != nil {
			for k, v := range d.Ficheros {
				if v != nil {
					r.datos[k] = v
				}
			}
		}
	}
	return r
}

func (r *Registro) vigente(e Elemento) *entrada {
	x := r.datos[e.Ruta]
	if x == nil || x.ModMS != e.ModMS || x.Tamano != e.Tamano {
		return nil // no se conoce, o el fichero cambió
	}
	return x
}

func (r *Registro) Situacion(e Elemento) Situacion {
	r.mu.Lock()
	defer r.mu.Unlock()
	x := r.vigente(e)
	if x == nil {
		return Pendiente
	}
	switch x.Estado {
	case "copiada":
		return Copiada
	case "fallida":
		if r.ahora().Sub(time.UnixMilli(x.FalloMS)) < ReintentoFallida {
			return Fallida
		}
	}
	return Pendiente
}

func (r *Registro) HashGuardado(e Elemento) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if x := r.vigente(e); x != nil {
		return x.Hash
	}
	return ""
}

func (r *Registro) poner(e Elemento, x *entrada) {
	x.ModMS, x.Tamano = e.ModMS, e.Tamano
	r.datos[e.Ruta] = x
	r.sucio = true
}

func (r *Registro) GuardarHash(e Elemento, hash string) {
	r.mu.Lock()
	r.poner(e, &entrada{Hash: hash, Estado: "pendiente"})
	r.mu.Unlock()
	r.guardarSiToca()
}

func (r *Registro) MarcarCopiada(e Elemento, hash string) {
	r.mu.Lock()
	r.poner(e, &entrada{Hash: hash, Estado: "copiada"})
	r.mu.Unlock()
	r.guardarSiToca()
}

func (r *Registro) AnotarFallo(e Elemento, hash string, definitivo bool) bool {
	r.mu.Lock()
	fallos := 0
	if x := r.vigente(e); x != nil {
		fallos = x.Fallos
		if hash == "" {
			hash = x.Hash
		}
	}
	fallos++
	fallida := definitivo || fallos >= MaxFallos
	est := "pendiente"
	if fallida {
		est = "fallida"
	}
	r.poner(e, &entrada{Hash: hash, Estado: est, Fallos: fallos, FalloMS: r.ahora().UnixMilli()})
	r.mu.Unlock()
	r.guardarSiToca()
	return fallida
}

// OlvidarFallos: «Copiar ahora» lo pide la persona, así que se vuelven a probar los que no se pudieron.
func (r *Registro) OlvidarFallos() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, x := range r.datos {
		if x.Estado == "fallida" || x.Fallos > 0 {
			x.Estado, x.Fallos, x.FalloMS = "pendiente", 0, 0
			r.sucio = true
		}
	}
}

// OlvidarCopiadas: se ha entrado con OTRA cuenta; lo «ya copiado» era de la anterior, así que
// todo vuelve a estar por comprobar. Los hash se conservan (son del fichero, no de la cuenta):
// la nube nueva contesta enseguida cuáles tiene ya y solo se sube lo que le falte.
func (r *Registro) OlvidarCopiadas() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, x := range r.datos {
		x.Estado, x.Fallos, x.FalloMS = "pendiente", 0, 0
	}
	r.sucio = true
}

// Podar olvida los ficheros que ya no están (borrados o de carpetas que ya no se copian), para
// que el registro no crezca sin fin. «presentes» son las rutas que se han visto en esta pasada.
func (r *Registro) Podar(presentes map[string]bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for k := range r.datos {
		if !presentes[k] {
			delete(r.datos, k)
			r.sucio = true
		}
	}
}

func (r *Registro) guardarSiToca() {
	r.mu.Lock()
	toca := r.sucio && time.Since(r.guardad) > 20*time.Second
	r.mu.Unlock()
	if toca {
		_ = r.Guardar()
	}
}

// Guardar escribe el registro en disco (a un temporal y renombrando, para no dejarlo a medias).
func (r *Registro) Guardar() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.guardad = time.Now()
	if !r.sucio {
		return nil
	}
	b, err := json.Marshal(registroDisco{Version: 1, Ficheros: r.datos})
	if err != nil {
		return err
	}
	if err := EscribirAtomico(r.ruta, b, 0o600); err != nil {
		return err
	}
	r.sucio = false
	return nil
}

// EscribirAtomico escribe «datos» en «ruta» pasando por un temporal en la misma carpeta.
func EscribirAtomico(ruta string, datos []byte, permisos os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(ruta), 0o700); err != nil {
		return err
	}
	tmp := ruta + ".tmp"
	if err := os.WriteFile(tmp, datos, permisos); err != nil {
		return err
	}
	if err := os.Rename(tmp, ruta); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

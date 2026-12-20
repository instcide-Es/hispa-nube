// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Paquete ratelimit: freno de fuerza bruta en memoria, por clave (IP y/o cuenta).
// Diseño «fail-open» como en ClicGest: ante cualquier duda, deja pasar (nunca deja al usuario
// fuera de su propia nube por un fallo del freno). Guarda solo contadores, nunca contraseñas.
package ratelimit

import (
	"sync"
	"time"
)

type estado struct {
	fallos    int
	primero   time.Time // cuándo empezó la racha de fallos
	bloqueado time.Time // hasta cuándo está bloqueado (cero = no)
}

// Freno limita intentos por clave.
type Freno struct {
	mu        sync.Mutex
	entradas  map[string]*estado
	maxFallos int
	ventana   time.Duration // dentro de esta ventana se cuentan los fallos
	bloqueo   time.Duration // cuánto dura el bloqueo al pasarse
	ahora     func() time.Time
}

// Nuevo crea un freno: maxFallos dentro de ventana ⇒ bloqueo durante «bloqueo».
func Nuevo(maxFallos int, ventana, bloqueo time.Duration) *Freno {
	return &Freno{
		entradas:  make(map[string]*estado),
		maxFallos: maxFallos,
		ventana:   ventana,
		bloqueo:   bloqueo,
		ahora:     time.Now,
	}
}

// Permitido indica si la clave puede intentar ahora mismo. Si está bloqueada, devuelve
// (false, cuánto falta). Fail-open: con clave vacía deja pasar.
func (f *Freno) Permitido(clave string) (bool, time.Duration) {
	if clave == "" {
		return true, 0
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	e := f.entradas[clave]
	if e == nil {
		return true, 0
	}
	ahora := f.ahora()
	if !e.bloqueado.IsZero() && ahora.Before(e.bloqueado) {
		return false, e.bloqueado.Sub(ahora)
	}
	return true, 0
}

// Fallo anota un intento fallido para la clave y, si se pasa del límite, la bloquea.
func (f *Freno) Fallo(clave string) {
	if clave == "" {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	ahora := f.ahora()
	e := f.entradas[clave]
	if e == nil || ahora.Sub(e.primero) > f.ventana {
		e = &estado{primero: ahora}
		f.entradas[clave] = e
	}
	e.fallos++
	if e.fallos >= f.maxFallos {
		e.bloqueado = ahora.Add(f.bloqueo)
	}
}

// Exito borra el historial de la clave (p. ej. tras un login correcto de ESA cuenta+IP).
func (f *Freno) Exito(clave string) {
	if clave == "" {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.entradas, clave)
}

// Acierto NO borra el contador, solo lo rebaja en uno (nunca por debajo de cero) y, si ya no se
// pasa del límite, levanta el bloqueo. Sirve para el contador por IP tras un login correcto: que
// quien entra bien no deje la IP «limpia del todo» (si no, alguien con cuenta propia probaría sin
// límite por IP contra otras cuentas, ver N-6). El bloqueo caduca solo igualmente.
func (f *Freno) Acierto(clave string) {
	if clave == "" {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	e := f.entradas[clave]
	if e == nil {
		return
	}
	if e.fallos > 0 {
		e.fallos--
	}
	if e.fallos < f.maxFallos {
		e.bloqueado = time.Time{}
	}
}

// Fallos devuelve cuántos fallos lleva la clave DENTRO de la ventana (0 si no hay o ya caducó).
// Sirve para un tope «blando» que solo retrasa (no bloquea) sin usar el estado de bloqueo.
func (f *Freno) Fallos(clave string) int {
	if clave == "" {
		return 0
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	e := f.entradas[clave]
	if e == nil || f.ahora().Sub(e.primero) > f.ventana {
		return 0
	}
	return e.fallos
}

// Limpiar quita entradas viejas (llamar de vez en cuando para no acumular memoria).
func (f *Freno) Limpiar() {
	f.mu.Lock()
	defer f.mu.Unlock()
	ahora := f.ahora()
	for k, e := range f.entradas {
		caducado := ahora.Sub(e.primero) > f.ventana
		desbloqueado := e.bloqueado.IsZero() || ahora.After(e.bloqueado)
		if caducado && desbloqueado {
			delete(f.entradas, k)
		}
	}
}

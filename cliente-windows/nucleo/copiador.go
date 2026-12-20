// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package nucleo

import (
	"context"
	"errors"
	"strconv"
	"strings"
)

// Elemento es lo mínimo que la copia necesita saber de un fichero del equipo. «Origen» es la
// RUTA de la carpeta de donde sale (como en la app Android): el servidor la normaliza a un
// nombre bonito para organizar la biblioteca por procedencia.
type Elemento struct {
	Ruta   string // ruta completa en este equipo (es su identidad en el registro local)
	ModMS  int64  // fecha de modificación, en milisegundos
	Nombre string
	Tamano int64
	Origen string
}

// Situacion: cómo está un elemento en el registro local.
type Situacion int

const (
	Pendiente Situacion = iota
	Copiada
	Fallida
)

// EstadoCopia es el resultado (o el progreso) de una pasada de copia.
type EstadoCopia struct {
	Copiadas int
	Total    int
	Mensaje  string
	Fallidas int  // las que no se pudieron copiar y ya no se reintentan en cada pasada
	Detenida bool // la pasada se paró por algo que tiene que arreglar la persona
	Sesion   bool // …y ese algo es que hay que volver a entrar (401/403)
	Codigo   int  // código HTTP que la paró (401, 403, 413)
}

// Pendientes: cuántas faltan por copiar.
func (e EstadoCopia) Pendientes() int {
	n := e.Total - e.Copiadas - e.Fallidas
	if n < 0 {
		return 0
	}
	return n
}

// ErrIlegible: el fichero del equipo no se puede leer (borrado, a medio escribir, sin permiso…).
// No es la red.
type ErrIlegible struct {
	Motivo string
	Causa  error
}

func (e *ErrIlegible) Error() string {
	if e.Causa != nil {
		return e.Motivo + ": " + e.Causa.Error()
	}
	return e.Motivo
}

// Nube es la parte de la API que usa la copia (la implementa *Cliente; en las pruebas, un doble).
type Nube interface {
	Tiene(ctx context.Context, hashes []string) (map[string]bool, error)
	SubidaIniciar(ctx context.Context, hash, nombre string, tamano, tomadaMS int64, origen string) (IniSubida, error)
	SubidaRecibido(ctx context.Context, id string) (int64, error)
	SubidaCompletar(ctx context.Context, id string) (string, error)
}

// RegistroCopia es el registro local de qué está copiado y qué no se pudo (lo implementa *Registro).
type RegistroCopia interface {
	Situacion(e Elemento) Situacion
	HashGuardado(e Elemento) string
	GuardarHash(e Elemento, hash string)
	MarcarCopiada(e Elemento, hash string)
	// AnotarFallo apunta un fallo. Devuelve true si con este queda como «no se pudo».
	AnotarFallo(e Elemento, hash string, definitivo bool) bool
}

// LectorMedios da acceso al contenido de los ficheros. Devuelve *ErrIlegible si no se pueden leer.
type LectorMedios interface {
	SHA256(ctx context.Context, e Elemento) (string, error)
	// Enviar manda el fichero desde el byte «desde». true si llegó al final; false si hubo un
	// descuadre de offset y hay que reabrir desde lo que diga el servidor.
	Enviar(ctx context.Context, e Elemento, subidaID string, desde int64) (bool, error)
}

const (
	// Tanda: cuántos hashes se preguntan de una vez a /tiene (como la app).
	Tanda = 100
	// MensajeSinEspacio y MensajeSesion: los textos que ve la persona cuando la copia se para.
	MensajeSinEspacio = "Tu nube está sin espacio. Libera sitio o pide más espacio y la copia seguirá sola."
	MensajeSesion     = "Vuelve a identificarte en tu nube."
)

func mensajeSesion(x *ErrorAPI) string {
	// Con 403 el servidor explica el motivo (cuenta deshabilitada, falta el segundo factor…).
	m := strings.TrimSpace(x.Mensaje)
	if x.Codigo == 403 && m != "" {
		return MensajeSesion + " " + m
	}
	return MensajeSesion
}

// rechazo: el servidor rechazó la subida; alEmpezar = ni siquiera la admitió (rechazo seguro).
type rechazo struct {
	err       *ErrorAPI
	alEmpezar bool
}

func (r *rechazo) Error() string { return r.err.Mensaje }

// Copiador es la lógica de UNA pasada de copia, calcada de Copiador.kt de la app Android.
//
// Regla de oro: UN fichero que el servidor rechaza no puede parar a los demás:
//   - rechazo permanente de un fichero (4xx que no sea 401/403/413/429) → se apunta como «no se
//     pudo», no se reintenta en cada pasada y se SIGUE con los demás;
//   - 401/403 → se para y se pide volver a identificarse;
//   - 413 → se para y se avisa de que la nube está sin espacio;
//   - red caída, 429, 5xx → *ErrorRed, y el bucle reintenta más tarde.
type Copiador struct {
	API      Nube
	Registro RegistroCopia
	Lector   LectorMedios
	// AlReanudar, si no es nil, se llama cuando una subida sigue desde donde se quedó.
	AlReanudar func(e Elemento, desde int64)
}

// Pasada ejecuta una pasada. Devuelve *ErrorRed si falla la red (para reintentar luego) o
// context.Canceled si se paró (pausa o salida). «progreso» puede ser nil.
func (c *Copiador) Pasada(ctx context.Context, elementos []Elemento, progreso func(EstadoCopia)) (EstadoCopia, error) {
	if progreso == nil {
		progreso = func(EstadoCopia) {}
	}
	total := len(elementos)
	copiadas, fallidas := 0, 0
	var pendientes []Elemento
	for _, e := range elementos {
		switch c.Registro.Situacion(e) {
		case Copiada:
			copiadas++
		case Fallida:
			fallidas++
		default:
			pendientes = append(pendientes, e)
		}
	}

	estado := func(mensaje string) EstadoCopia {
		return EstadoCopia{Copiadas: copiadas, Total: total, Mensaje: mensaje, Fallidas: fallidas}
	}
	parada := func(x *ErrorAPI) EstadoCopia {
		e := estado("")
		e.Detenida, e.Codigo = true, x.Codigo
		if ClasificarFallo(x.Codigo) == SinEspacio {
			e.Mensaje = MensajeSinEspacio
		} else {
			e.Mensaje, e.Sesion = mensajeSesion(x), true
		}
		return e
	}
	final := func() EstadoCopia {
		quedan := total - copiadas - fallidas
		switch {
		case quedan <= 0 && fallidas == 0:
			return estado("Todo guardado")
		case quedan <= 0:
			v := "pudieron"
			if fallidas == 1 {
				v = "pudo"
			}
			return estado("Todo guardado menos " + strconv.Itoa(fallidas) + " que no se " + v + " copiar")
		}
		return estado("Copiadas " + strconv.Itoa(copiadas) + " de " + strconv.Itoa(total))
	}
	fallo := func(e Elemento, hash string, definitivo bool) {
		if c.Registro.AnotarFallo(e, hash, definitivo) {
			fallidas++
		}
	}

	if len(pendientes) == 0 {
		// Latido: aunque no haya nada que copiar, se saluda a la nube. Así la nube sabe que la
		// copia de este equipo sigue viva y, si el token ya no vale, se avisa ahora y no el día
		// que haya un fichero nuevo.
		if _, err := c.API.Tiene(ctx, nil); err != nil {
			var x *ErrorAPI
			switch {
			case errors.As(err, &x):
				if ClasificarFallo(x.Codigo) == Sesion {
					e := parada(x)
					progreso(e)
					return e, nil
				}
			case EsCancelado(err):
				return estado(""), err
			default:
				// Sin red y sin nada que subir: no hay nada que copiar, pero el que llama debe
				// saber que no se ha podido saludar a la nube.
				return final(), err
			}
		}
		fin := final()
		progreso(fin)
		return fin, nil
	}
	progreso(estado("Copiando…"))

	// Devuelve un estado si hay que PARAR la pasada; nil si se puede seguir.
	vaciar := func(tanda []par) (*EstadoCopia, error) {
		if len(tanda) == 0 {
			return nil, nil
		}
		hashes := make([]string, len(tanda))
		for i, p := range tanda {
			hashes[i] = p.h
		}
		presentes, err := c.API.Tiene(ctx, hashes)
		if err != nil {
			var x *ErrorAPI
			if !errors.As(err, &x) {
				return nil, err // red o cancelación
			}
			if ClasificarFallo(x.Codigo) == Sesion {
				e := parada(x)
				return &e, nil
			}
			presentes = map[string]bool{} // sin la consulta en bloque se pregunta uno a uno al iniciar
		}
		for _, p := range tanda {
			if presentes[p.h] {
				c.Registro.MarcarCopiada(p.e, p.h)
				copiadas++
				progreso(estado("Copiando…"))
			}
		}
		for _, p := range tanda {
			if presentes[p.h] {
				continue
			}
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			progreso(estado("Copiando «" + p.e.Nombre + "»…"))
			err := c.subirUno(ctx, p.e, p.h)
			var r *rechazo
			var il *ErrIlegible
			switch {
			case err == nil:
				copiadas++
				progreso(estado("Copiando…"))
			case errors.As(err, &r):
				switch ClasificarFallo(r.err.Codigo) {
				case Sesion, SinEspacio:
					e := parada(r.err)
					return &e, nil
				case Permanente:
					fallo(p.e, p.h, r.alEmpezar)
				default:
					return nil, &ErrorRed{Motivo: "respuesta " + strconv.Itoa(r.err.Codigo)}
				}
			case errors.As(err, &il):
				fallo(p.e, p.h, false)
			default:
				return nil, err // red o cancelación
			}
		}
		return nil, nil
	}

	var tanda []par
	for _, e := range pendientes {
		if err := ctx.Err(); err != nil {
			return estado(""), err
		}
		h := c.Registro.HashGuardado(e)
		if h == "" {
			var err error
			h, err = c.Lector.SHA256(ctx, e)
			if err != nil {
				var il *ErrIlegible
				if errors.As(err, &il) {
					fallo(e, "", false)
					continue
				}
				return estado(""), err
			}
			c.Registro.GuardarHash(e, h)
		}
		tanda = append(tanda, par{e, h})
		if len(tanda) >= Tanda {
			if p, err := vaciar(tanda); err != nil {
				return estado(""), err
			} else if p != nil {
				progreso(*p)
				return *p, nil
			}
			tanda = tanda[:0]
		}
	}
	if p, err := vaciar(tanda); err != nil {
		return estado(""), err
	} else if p != nil {
		progreso(*p)
		return *p, nil
	}

	fin := final()
	progreso(fin)
	return fin, nil
}

type par struct {
	e Elemento
	h string
}

func (c *Copiador) subirUno(ctx context.Context, e Elemento, hash string) error {
	ini, err := c.API.SubidaIniciar(ctx, hash, e.Nombre, e.Tamano, e.ModMS, e.Origen)
	if err != nil {
		var x *ErrorAPI
		if errors.As(err, &x) {
			return &rechazo{err: x, alEmpezar: true}
		}
		return err
	}
	if ini.Estado == "duplicada" {
		c.Registro.MarcarCopiada(e, hash)
		return nil
	}
	id := ini.SubidaID
	if ini.Recibido > 0 && c.AlReanudar != nil {
		c.AlReanudar(e, ini.Recibido)
	}
	aRechazo := func(err error) error {
		var x *ErrorAPI
		if errors.As(err, &x) {
			return &rechazo{err: x, alEmpezar: false}
		}
		return err
	}
	for intentos := 0; intentos < 6; intentos++ {
		desde := ini.Recibido
		if intentos > 0 {
			if desde, err = c.API.SubidaRecibido(ctx, id); err != nil {
				return aRechazo(err)
			}
		}
		fin, err := c.Lector.Enviar(ctx, e, id, desde)
		if err != nil {
			return aRechazo(err)
		}
		if fin {
			break
		}
	}
	// El servidor verifica hash y tamaño.
	if _, err := c.API.SubidaCompletar(ctx, id); err != nil {
		return aRechazo(err)
	}
	c.Registro.MarcarCopiada(e, hash)
	return nil
}

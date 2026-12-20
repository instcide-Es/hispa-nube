// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package nucleo

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

// Fase: en qué está la copia.
type Fase int

const (
	SinSesion  Fase = iota // hay que identificarse
	SinCarpeta             // no hay carpetas elegidas
	AlDia                  // nada pendiente
	Copiando
	EnPausa
	SinRed   // no se llega a la nube; se reintenta solo
	Detenida // parada por algo que tiene que arreglar la persona (sin espacio, cuenta deshabilitada…)
)

// Estado es la foto de la copia que se enseña en la bandeja.
type Estado struct {
	Fase        Fase
	Mensaje     string
	Copiadas    int
	Total       int
	Fallidas    int
	NoAdmitidos int
	EnNube      int64 // fotos y vídeos que hay en la nube (-1 si no se sabe)
	UltimaCopia time.Time
	Usuario     string
	Nombre      string
}

// Linea es el texto de estado del menú de la bandeja: «Última copia: hace X».
func (e Estado) Linea(ahora time.Time) string {
	switch e.Fase {
	case SinSesion:
		return "Sin identificar: entra en tu nube"
	case SinCarpeta:
		return "No hay carpetas elegidas"
	case Copiando:
		if e.Total > 0 {
			return "Copiando… " + strconv.Itoa(e.Copiadas) + " de " + strconv.Itoa(e.Total)
		}
		return "Copiando…"
	case EnPausa:
		return "En pausa · última copia: " + HaceCuanto(e.UltimaCopia, ahora)
	case SinRed:
		return "Sin conexión · última copia: " + HaceCuanto(e.UltimaCopia, ahora)
	case Detenida:
		return "Copia parada · última copia: " + HaceCuanto(e.UltimaCopia, ahora)
	}
	return "Última copia: " + HaceCuanto(e.UltimaCopia, ahora)
}

const (
	latido       = 15 * time.Minute // cada cuánto se saluda a la nube aunque no haya nada (como la app)
	tic          = time.Minute      // cada cuánto se miran las carpetas si el vigía no avisa antes
	reposo       = 5 * time.Second  // un fichero recién tocado se deja para la siguiente mirada
	esperaMinRed = time.Minute
	esperaMaxRed = 15 * time.Minute
)

// Opciones para crear el Motor.
type Opciones struct {
	Dir         string       // carpeta de datos (%APPDATA%\HispaNube)
	URL         string       // dirección de la nube grabada en el programa
	Dispositivo string       // nombre de este equipo (sale en «Seguridad» de la web)
	Personal    string       // carpeta personal del usuario (para la procedencia)
	Almacen     AlmacenToken // dónde se guarda el token
	Log         func(formato string, args ...any)
	AlCambiar   func(Estado) // se llama (desde otra gorrutina) cada vez que cambia el estado
	// AlPedirSesion se llama UNA vez cuando el token deja de valer y hay que volver a entrar.
	AlPedirSesion func(motivo string)
}

// Motor es el subidor callado: el bucle que mira las carpetas y sube lo nuevo. Es el
// Sincronizador + Programador de la app Android. No tiene nada de Windows dentro.
type Motor struct {
	op Opciones

	mu       sync.Mutex
	cfg      Config
	reg      *Registro
	estado   Estado
	forzar   bool // «Copiar ahora», recién identificado o carpetas cambiadas
	sinToken bool // el token dejó de valer: no se intenta nada hasta que se vuelva a entrar
	cancelar context.CancelFunc
	aviso    chan struct{}
	fin      chan struct{} // se cierra cuando Bucle acaba
}

// NuevoMotor carga la configuración y el registro de la carpeta de datos.
func NuevoMotor(op Opciones) *Motor {
	if op.Log == nil {
		op.Log = func(string, ...any) {}
	}
	m := &Motor{op: op, aviso: make(chan struct{}, 1), fin: make(chan struct{})}
	m.cfg = leerConfig(filepath.Join(op.Dir, "config.json"))
	m.cfg.Carpetas = LimpiarCarpetas(m.cfg.Carpetas)
	m.reg = AbrirRegistro(filepath.Join(op.Dir, "registro.json"))
	m.estado = Estado{EnNube: -1, Usuario: m.cfg.Usuario, Nombre: m.cfg.Nombre}
	if m.cfg.UltimaCopiaMS > 0 {
		m.estado.UltimaCopia = time.UnixMilli(m.cfg.UltimaCopiaMS)
	}
	m.forzar = true
	return m
}

// URL devuelve la dirección de la nube que se usa (la del programa, salvo que config.json diga otra).
func (m *Motor) URL() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cfg.Servidor != "" {
		return m.cfg.Servidor
	}
	return m.op.URL
}

// Config devuelve una copia de la configuración.
func (m *Motor) Config() Config {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.cfg
	c.Carpetas = append([]string(nil), m.cfg.Carpetas...)
	return c
}

// Estado devuelve la foto actual.
func (m *Motor) Estado() Estado {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.estado
}

// HaySesion dice si hay un token guardado.
func (m *Motor) HaySesion() bool {
	t, _ := m.op.Almacen.Leer()
	return t != ""
}

func (m *Motor) guardarCfg() {
	if err := guardarConfig(filepath.Join(m.op.Dir, "config.json"), m.cfg); err != nil {
		m.op.Log("no se pudo guardar la configuración: %v", err)
	}
}

func (m *Motor) poner(cambio func(e *Estado)) {
	m.mu.Lock()
	cambio(&m.estado)
	e := m.estado
	m.mu.Unlock()
	if m.op.AlCambiar != nil {
		m.op.AlCambiar(e)
	}
}

// Despertar pide una mirada a las carpetas cuanto antes (lo llama el vigía de carpetas).
func (m *Motor) Despertar() {
	select {
	case m.aviso <- struct{}{}:
	default:
	}
}

// Entrar se identifica con usuario y contraseña (y el código del segundo factor si la cuenta lo
// tiene). Guarda SOLO el token; la contraseña no se guarda en ningún sitio.
func (m *Motor) Entrar(ctx context.Context, usuario, contrasena, codigo string) error {
	api := NuevoCliente(m.URL(), "", "HispaNube-Windows/"+Version)
	acc, err := api.Acceder(ctx, usuario, contrasena, m.op.Dispositivo, codigo)
	if err != nil {
		return err
	}
	if err := m.op.Almacen.Guardar(acc.Token); err != nil {
		// Sin poder guardarlo no hay copia en segundo plano: mejor revocarlo que dejarlo suelto.
		NuevoCliente(m.URL(), acc.Token, "").Salir(ctx)
		return errors.New("no se pudo guardar el acceso en este equipo: " + err.Error())
	}
	m.parar() // si había una pasada en marcha con el acceso anterior, se corta
	m.mu.Lock()
	if m.cfg.Usuario != "" && m.cfg.Usuario != acc.Usuario {
		m.reg.OlvidarCopiadas() // otra cuenta: lo «ya copiado» era de la anterior
	}
	m.cfg.Usuario, m.cfg.Nombre = acc.Usuario, acc.Nombre
	m.sinToken, m.forzar = false, true
	m.guardarCfg()
	m.mu.Unlock()
	m.op.Log("identificado como %s", acc.Usuario)
	m.poner(func(e *Estado) { e.Usuario, e.Nombre, e.Mensaje = acc.Usuario, acc.Nombre, "" })
	m.Despertar()
	return nil
}

// CerrarSesion revoca el token en el servidor y lo borra de este equipo.
func (m *Motor) CerrarSesion(ctx context.Context) {
	m.parar()
	if t, _ := m.op.Almacen.Leer(); t != "" {
		NuevoCliente(m.URL(), t, "").Salir(ctx)
	}
	_ = m.op.Almacen.Borrar()
	m.op.Log("sesión cerrada")
	m.poner(func(e *Estado) { e.Fase, e.Mensaje = SinSesion, "" })
	m.Despertar()
}

// Olvidar borra del equipo la configuración y el registro de lo copiado (para desinstalar). En la
// nube no borra nada.
func (m *Motor) Olvidar() {
	for _, f := range []string{"config.json", "registro.json", "registro.json.tmp", "config.json.tmp"} {
		_ = os.Remove(filepath.Join(m.op.Dir, f))
	}
}

// PonerCarpetas cambia las carpetas que se copian.
func (m *Motor) PonerCarpetas(l []string) {
	m.mu.Lock()
	m.cfg.Carpetas = LimpiarCarpetas(l)
	m.forzar = true
	m.guardarCfg()
	m.mu.Unlock()
	m.Despertar()
}

// Pausar pone o quita la pausa. Al pausar se corta la subida en curso (lo subido no se pierde).
func (m *Motor) Pausar(si bool) {
	m.mu.Lock()
	m.cfg.Pausado = si
	m.guardarCfg()
	m.mu.Unlock()
	if si {
		m.parar()
		m.poner(func(e *Estado) { e.Fase, e.Mensaje = EnPausa, "" })
	} else {
		m.mu.Lock()
		m.forzar = true
		m.mu.Unlock()
	}
	m.Despertar()
}

// CopiarAhora lanza una pasada ya y vuelve a probar los ficheros que no se pudieron.
func (m *Motor) CopiarAhora() {
	m.reg.OlvidarFallos()
	m.mu.Lock()
	m.forzar = true
	m.mu.Unlock()
	m.Despertar()
}

func (m *Motor) parar() {
	m.mu.Lock()
	c := m.cancelar
	m.mu.Unlock()
	if c != nil {
		c()
	}
}

// DireccionWeb devuelve la dirección para abrir la web: con un pase de un solo uso si se puede
// (entra ya identificado) y, si no, la portada.
func (m *Motor) DireccionWeb(ctx context.Context) string {
	base := m.URL()
	if t, _ := m.op.Almacen.Leer(); t != "" {
		if u, err := NuevoCliente(base, t, "HispaNube-Windows/"+Version).WebEntrada(ctx); err == nil {
			return u
		}
	}
	return base
}

// Esperar aguarda (como mucho «tope») a que Bucle acabe y deje el registro guardado. Se usa al salir.
func (m *Motor) Esperar(tope time.Duration) {
	select {
	case <-m.fin:
	case <-time.After(tope):
	}
}

// Bucle es el trabajo de fondo: no vuelve hasta que se cancela «ctx» (al salir del programa).
func (m *Motor) Bucle(ctx context.Context) {
	defer close(m.fin)
	defer func() { _ = m.reg.Guardar() }()
	var proximoLatido, noAntesDe time.Time
	esperaRed := esperaMinRed
	primera := true
	for {
		if !primera {
			select {
			case <-ctx.Done():
				_ = m.reg.Guardar()
				return
			case <-m.aviso:
			case <-time.After(tic):
			}
		}
		primera = false
		if ctx.Err() != nil {
			_ = m.reg.Guardar()
			return
		}

		m.mu.Lock()
		cfg := m.cfg
		forzar := m.forzar
		sinToken := m.sinToken
		m.mu.Unlock()

		token, errT := m.op.Almacen.Leer()
		if errT != nil {
			m.op.Log("no se pudo leer el acceso guardado: %v", errT)
		}
		switch {
		case token == "" || sinToken:
			m.poner(func(e *Estado) { e.Fase = SinSesion })
			continue
		case cfg.Pausado:
			m.poner(func(e *Estado) { e.Fase = EnPausa })
			continue
		case len(cfg.Carpetas) == 0:
			m.poner(func(e *Estado) { e.Fase = SinCarpeta })
			continue
		}
		ahora := time.Now()
		if !forzar && ahora.Before(noAntesDe) {
			continue
		}

		rec := Listar(cfg.Carpetas, m.op.Personal, reposo)
		for _, c := range rec.Ilegibles {
			m.op.Log("no se puede leer la carpeta %q", c)
		}
		presentes := make(map[string]bool, len(rec.Elementos))
		pendientes := 0
		for _, e := range rec.Elementos {
			presentes[e.Ruta] = true
			if m.reg.Situacion(e) == Pendiente {
				pendientes++
			}
		}
		if len(rec.Ilegibles) == 0 {
			// Solo se olvida lo que falta si se han podido leer TODAS las carpetas: un disco
			// externo desenchufado no debe hacer que luego haya que volver a calcularlo todo.
			m.reg.Podar(presentes)
		}
		if pendientes == 0 && !forzar && ahora.Before(proximoLatido) {
			continue // nada nuevo y la nube ya sabe de nosotros
		}

		m.mu.Lock()
		m.forzar = false
		ctxP, cancelar := context.WithCancel(ctx)
		m.cancelar = cancelar
		m.mu.Unlock()

		api := NuevoCliente(m.URL(), token, "HispaNube-Windows/"+Version)
		lector := &LectorFicheros{API: api}
		lector.AlEnviar = func(e Elemento, enviados int64) {
			if e.Tamano > 8*TamTrozo {
				pc := int(enviados * 100 / e.Tamano)
				m.poner(func(s *Estado) { s.Mensaje = "Copiando «" + e.Nombre + "» (" + strconv.Itoa(pc) + " %)" })
			}
		}
		cop := &Copiador{API: api, Registro: m.reg, Lector: lector}
		cop.AlReanudar = func(e Elemento, desde int64) {
			m.op.Log("«%s» sigue desde donde se quedó: %d de %d bytes ya estaban en la nube", e.Nombre, desde, e.Tamano)
		}
		if pendientes > 0 {
			m.op.Log("pasada: %d ficheros, %d por copiar", len(rec.Elementos), pendientes)
		}
		est, err := cop.Pasada(ctxP, rec.Elementos, func(e EstadoCopia) {
			if pendientes > 0 && !e.Detenida {
				m.poner(func(s *Estado) {
					s.Fase, s.Mensaje = Copiando, e.Mensaje
					s.Copiadas, s.Total, s.Fallidas = e.Copiadas, e.Total, e.Fallidas
				})
			}
		})
		cancelar()
		m.mu.Lock()
		m.cancelar = nil
		m.mu.Unlock()
		_ = m.reg.Guardar()

		var red *ErrorRed
		switch {
		case err != nil && EsCancelado(err):
			m.op.Log("pasada interrumpida (pausa o salida)")
			if ctx.Err() != nil {
				return
			}
			continue
		case errors.As(err, &red):
			m.op.Log("sin conexión con la nube: %v (se reintenta en %s)", err, esperaRed)
			noAntesDe = time.Now().Add(esperaRed)
			if esperaRed *= 2; esperaRed > esperaMaxRed {
				esperaRed = esperaMaxRed
			}
			m.poner(func(s *Estado) { s.Fase, s.Mensaje = SinRed, "No se llega a la nube; se reintentará solo." })
			continue
		case err != nil:
			m.op.Log("pasada con error: %v", err)
			noAntesDe = time.Now().Add(esperaMinRed)
			continue
		}
		esperaRed = esperaMinRed

		if est.Detenida {
			m.op.Log("copia parada (respuesta %d): %s", est.Codigo, est.Mensaje)
			noAntesDe = time.Now().Add(latido)
			if est.Codigo == 401 {
				// El token ya no vale (caducado o revocado desde la web): se borra y se piden
				// otra vez las credenciales.
				_ = m.op.Almacen.Borrar()
				m.mu.Lock()
				m.sinToken = true
				m.mu.Unlock()
				m.poner(func(s *Estado) { s.Fase, s.Mensaje = SinSesion, est.Mensaje })
				if m.op.AlPedirSesion != nil {
					m.op.AlPedirSesion(est.Mensaje)
				}
				continue
			}
			m.poner(func(s *Estado) {
				s.Fase, s.Mensaje = Detenida, est.Mensaje
				s.Copiadas, s.Total, s.Fallidas = est.Copiadas, est.Total, est.Fallidas
			})
			continue
		}

		// Pasada buena: la nube ha contestado y lo que había se ha copiado.
		fin := time.Now()
		proximoLatido = fin.Add(latido)
		enNube := int64(-1)
		if r, err := api.Resumen(ctx); err == nil {
			enNube = r.EnNube
		}
		m.mu.Lock()
		m.cfg.UltimaCopiaMS = fin.UnixMilli()
		m.guardarCfg()
		m.mu.Unlock()
		if pendientes > 0 {
			m.op.Log("pasada acabada: %s (en la nube: %d)", est.Mensaje, enNube)
		}
		m.poner(func(s *Estado) {
			s.Fase, s.Mensaje = AlDia, est.Mensaje
			s.Copiadas, s.Total, s.Fallidas = est.Copiadas, est.Total, est.Fallidas
			s.NoAdmitidos, s.UltimaCopia = rec.NoAdmitidos, fin
			if enNube >= 0 {
				s.EnNube = enNube
			}
		})
	}
}

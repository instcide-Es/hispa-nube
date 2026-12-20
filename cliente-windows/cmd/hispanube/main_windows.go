// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Cliente de escritorio de Hispa Nube para Windows: un icono junto al reloj que, callado y en
// segundo plano, sube a la nube las fotos y los vídeos de las carpetas elegidas. Solo copia, en
// un sentido (ordenador → nube). Ver, borrar, compartir… se hace en la web.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lxn/walk"

	"hispanube/cliente-windows/nucleo"
	"hispanube/cliente-windows/plataforma"
)

// urlServidor es la dirección de la nube. NO está en el código: se graba en el programa al
// compilar (-ldflags "-X main.urlServidor=https://…", ver compilar.sh), como en la app Android.
var urlServidor = ""

const titulo = "Hispa Nube"

type programa struct {
	motor  *nucleo.Motor
	vigia  *plataforma.Vigia
	mw     *walk.MainWindow
	ni     *walk.NotifyIcon
	icono  *walk.Icon
	salir  context.CancelFunc
	ctx    context.Context
	diario *log.Logger

	aEstado, aDetalle, aCopiar, aPausa, aArranque *walk.Action

	mu            sync.Mutex
	ventanaAbiert bool
	avisoParada   string // último aviso de «copia parada» enseñado (para no repetirlo)
}

func abrirDiario(dir string) *log.Logger {
	_ = os.MkdirAll(dir, 0o700)
	ruta := filepath.Join(dir, "diario.log")
	if info, err := os.Stat(ruta); err == nil && info.Size() > 1<<20 {
		_ = os.Remove(ruta + ".viejo")
		_ = os.Rename(ruta, ruta+".viejo")
	}
	f, err := os.OpenFile(ruta, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return log.New(os.Stderr, "", log.LstdFlags)
	}
	return log.New(f, "", log.LstdFlags)
}

func main() {
	dir := plataforma.DirDatos()
	diario := abrirDiario(dir)
	defer func() {
		if r := recover(); r != nil {
			diario.Printf("ERROR GRAVE: %v\n%s", r, debug.Stack())
			walk.MsgBox(nil, titulo, "Hispa Nube ha tenido un error y se va a cerrar.\n\nEl detalle está en:\n"+
				filepath.Join(dir, "diario.log"), walk.MsgBoxIconError)
			os.Exit(2)
		}
	}()

	callado, desinstalar := false, false
	for _, a := range os.Args[1:] {
		switch a {
		case plataforma.ArgInicio:
			callado = true
		case "--desinstalar":
			desinstalar = true
		}
	}
	if desinstalar {
		quitar(dir, diario)
		return
	}
	if !plataforma.UnicaInstancia() {
		if !callado {
			walk.MsgBox(nil, titulo, "Hispa Nube ya está en marcha.\n\nBusca su icono (una nube) junto al reloj.", walk.MsgBoxIconInformation)
		}
		return
	}
	diario.Printf("arranca Hispa Nube para Windows %s", nucleo.Version)

	p := &programa{diario: diario}
	p.ctx, p.salir = context.WithCancel(context.Background())

	var err error
	if p.mw, err = walk.NewMainWindow(); err != nil { // nunca se enseña: solo da el bucle de mensajes
		panic(err)
	}
	if p.icono, err = walk.NewIconFromResource("APP"); err != nil {
		diario.Printf("no se pudo cargar el icono: %v", err)
		p.icono = walk.IconApplication()
	}
	if p.ni, err = walk.NewNotifyIcon(p.mw); err != nil {
		panic(err)
	}
	defer p.ni.Dispose()
	_ = p.ni.SetIcon(p.icono)
	_ = p.ni.SetToolTip(titulo)

	p.motor = nucleo.NuevoMotor(nucleo.Opciones{
		Dir:         dir,
		URL:         urlServidor,
		Dispositivo: plataforma.Dispositivo(),
		Personal:    plataforma.Personal(),
		Almacen:     plataforma.AlmacenDPAPI{Ruta: filepath.Join(dir, "acceso.dpapi")},
		Log:         diario.Printf,
		AlCambiar:   func(nucleo.Estado) { p.mw.Synchronize(p.refrescar) },
		AlPedirSesion: func(motivo string) {
			p.mw.Synchronize(func() {
				_ = p.ni.ShowWarning(titulo, "Hay que volver a identificarse en tu nube para seguir copiando.")
				p.configurar()
			})
		},
	})
	p.vigia = plataforma.NuevoVigia(p.motor.Despertar)

	p.menu()
	_ = p.ni.SetVisible(true)
	p.refrescar()

	cfg := p.motor.Config()
	if plataforma.ArrancaConWindows() {
		// Refresca la orden de arranque (y la copia instalada) por si el programa es más nuevo.
		if err := plataforma.PonerArranque(true); err != nil {
			diario.Printf("no se pudo refrescar el arranque con Windows: %v", err)
		}
	}
	p.vigia.Vigilar(cfg.Carpetas)
	go p.motor.Bucle(p.ctx)
	go func() { // el «hace X» del menú envejece solo
		for {
			select {
			case <-p.ctx.Done():
				return
			case <-time.After(30 * time.Second):
				p.mw.Synchronize(p.refrescar)
			}
		}
	}()

	if !p.motor.HaySesion() || len(cfg.Carpetas) == 0 {
		// Primera vez (o falta algo): la pantallita para identificarse y elegir carpetas.
		p.mw.Synchronize(p.configurar)
	} else if !callado {
		p.mw.Synchronize(func() {
			_ = p.ni.ShowInfo(titulo, "Hispa Nube está en marcha: copia tus fotos y vídeos en segundo plano. Está aquí, junto al reloj.")
		})
	}

	p.mw.Run()
	p.salir()
	diario.Printf("sale Hispa Nube")
}

func (p *programa) accion(texto string, hacer func()) *walk.Action {
	a := walk.NewAction()
	_ = a.SetText(texto)
	if hacer != nil {
		a.Triggered().Attach(hacer)
	}
	_ = p.ni.ContextMenu().Actions().Add(a)
	return a
}

func (p *programa) menu() {
	p.aEstado = p.accion("Última copia: todavía no", nil)
	_ = p.aEstado.SetEnabled(false)
	p.aDetalle = p.accion("", nil)
	_ = p.aDetalle.SetEnabled(false)
	_ = p.aDetalle.SetVisible(false)
	_ = p.ni.ContextMenu().Actions().Add(walk.NewSeparatorAction())
	p.aCopiar = p.accion("Copiar ahora", func() { p.motor.CopiarAhora() })
	p.aPausa = p.accion("Pausar la copia", func() {
		p.motor.Pausar(!p.motor.Config().Pausado)
		p.refrescar()
	})
	p.accion("Abrir la web de mi nube", p.abrirWeb)
	_ = p.ni.ContextMenu().Actions().Add(walk.NewSeparatorAction())
	p.accion("Cuenta y carpetas…", p.configurar)
	p.aArranque = p.accion("Arrancar al encender el ordenador", func() {
		if err := plataforma.PonerArranque(!plataforma.ArrancaConWindows()); err != nil {
			p.diario.Printf("no se pudo cambiar el arranque con Windows: %v", err)
			walk.MsgBox(nil, titulo, "No se pudo cambiar el arranque con Windows:\n"+err.Error(), walk.MsgBoxIconWarning)
		}
		p.refrescar()
	})
	_ = p.aArranque.SetCheckable(true)
	_ = p.ni.ContextMenu().Actions().Add(walk.NewSeparatorAction())
	p.accion("Salir (deja de copiar)", func() {
		// Se corta la subida en curso (lo subido no se pierde: se reanuda al volver a arrancar),
		// se guarda el registro y se sale del todo. os.Exit y no solo cerrar el bucle de
		// mensajes: si la pantallita está abierta hay dos bucles, uno dentro del otro.
		p.salir()
		p.motor.Esperar(5 * time.Second)
		_ = p.ni.Dispose()
		p.diario.Printf("sale Hispa Nube (menú Salir)")
		os.Exit(0)
	})

	// Con el botón izquierdo se abre la pantallita; el menú sale con el derecho.
	p.ni.MouseDown().Attach(func(x, y int, boton walk.MouseButton) {
		if boton == walk.LeftButton {
			p.configurar()
		}
	})
}

// refrescar pone el estado en el menú y en el texto del icono. Siempre en el hilo de la interfaz.
func (p *programa) refrescar() {
	e := p.motor.Estado()
	cfg := p.motor.Config()
	ahora := time.Now()
	linea := e.Linea(ahora)
	_ = p.aEstado.SetText(linea)

	detalle := ""
	switch e.Fase {
	case nucleo.Copiando, nucleo.SinRed, nucleo.Detenida:
		detalle = e.Mensaje
	case nucleo.AlDia:
		if e.EnNube >= 0 {
			detalle = "En tu nube: " + strconv.FormatInt(e.EnNube, 10) + " fotos y vídeos"
		}
		if e.Fallidas > 0 {
			detalle = e.Mensaje
		}
	}
	detalle = recortar(detalle, 90)
	_ = p.aDetalle.SetText(strings.ReplaceAll(detalle, "&", "&&"))
	_ = p.aDetalle.SetVisible(detalle != "")

	if cfg.Pausado {
		_ = p.aPausa.SetText("Reanudar la copia")
	} else {
		_ = p.aPausa.SetText("Pausar la copia")
	}
	_ = p.aCopiar.SetEnabled(!cfg.Pausado && e.Fase != nucleo.SinSesion && e.Fase != nucleo.SinCarpeta)
	_ = p.aArranque.SetChecked(plataforma.ArrancaConWindows())
	_ = p.ni.SetToolTip(recortar(titulo+" — "+linea, 120)) // Windows admite 127 caracteres

	// La copia se ha parado por algo que tiene que arreglar la persona: se avisa UNA vez.
	if e.Fase == nucleo.Detenida && e.Mensaje != "" {
		if p.avisoParada != e.Mensaje {
			p.avisoParada = e.Mensaje
			_ = p.ni.ShowWarning(titulo, recortar(e.Mensaje, 250))
		}
	} else if e.Fase == nucleo.AlDia || e.Fase == nucleo.Copiando {
		p.avisoParada = ""
	}
}

func recortar(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max-1]) + "…"
}

func (p *programa) abrirWeb() {
	go func() {
		ctx, cancelar := context.WithTimeout(p.ctx, 10*time.Second)
		defer cancelar()
		dir := p.motor.DireccionWeb(ctx)
		if dir == "" {
			return
		}
		if err := plataforma.Abrir(dir); err != nil {
			p.diario.Printf("no se pudo abrir el navegador: %v", err)
		}
	}()
}

// mensajeDe traduce un error de identificación a algo que se pueda leer.
func mensajeDe(err error) string {
	var api *nucleo.ErrorAPI
	var red *nucleo.ErrorRed
	switch {
	case errors.As(err, &api):
		return api.Mensaje
	case errors.As(err, &red):
		return "No se pudo conectar con tu nube. Comprueba que hay Internet y vuelve a probar."
	}
	return fmt.Sprint(err)
}

// quitar deshace lo que el programa puso en este ordenador (HispaNube.exe --desinstalar): quita
// el arranque con Windows, revoca el permiso de acceso en la nube y borra la configuración. En
// la nube NO borra nada: lo copiado sigue allí.
func quitar(dir string, diario *log.Logger) {
	if !plataforma.UnicaInstancia() {
		walk.MsgBox(nil, titulo, "Hispa Nube está en marcha.\n\nCiérralo primero: botón derecho en su icono (junto al reloj) y «Salir». Luego repite.", walk.MsgBoxIconWarning)
		return
	}
	if walk.MsgBox(nil, titulo, "¿Quitar Hispa Nube de este ordenador?\n\nDejará de copiar y de arrancar con Windows. Lo que ya está en tu nube NO se borra.",
		walk.MsgBoxYesNo|walk.MsgBoxIconQuestion) != walk.DlgCmdYes {
		return
	}
	_ = plataforma.PonerArranque(false)
	m := nucleo.NuevoMotor(nucleo.Opciones{
		Dir: dir, URL: urlServidor, Dispositivo: plataforma.Dispositivo(), Personal: plataforma.Personal(),
		Almacen: plataforma.AlmacenDPAPI{Ruta: filepath.Join(dir, "acceso.dpapi")}, Log: diario.Printf,
	})
	ctx, cancelar := context.WithTimeout(context.Background(), 15*time.Second)
	m.CerrarSesion(ctx)
	cancelar()
	m.Olvidar()
	diario.Printf("Hispa Nube quitado de este ordenador")
	walk.MsgBox(nil, titulo, "Hecho. Hispa Nube ya no arranca ni copia en este ordenador.\n\nSi quieres, borra también la carpeta del programa:\n"+
		plataforma.DirInstalado(), walk.MsgBoxIconInformation)
}

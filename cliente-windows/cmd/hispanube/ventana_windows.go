// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package main

import (
	"context"
	"strings"
	"time"

	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"

	"hispanube/cliente-windows/nucleo"
	"hispanube/cliente-windows/plataforma"
)

// configurar enseña la pantallita mínima: identificarse (usuario y contraseña) y elegir las
// carpetas que se copian. Es lo único con ventana de todo el programa.
func (p *programa) configurar() {
	p.mu.Lock()
	if p.ventanaAbiert {
		p.mu.Unlock()
		return
	}
	p.ventanaAbiert = true
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		p.ventanaAbiert = false
		p.mu.Unlock()
	}()

	cfg := p.motor.Config()
	haySesion := p.motor.HaySesion()
	carpetas := append([]string(nil), cfg.Carpetas...)
	if len(carpetas) == 0 {
		carpetas = plataforma.CarpetasPropuestas() // Imágenes y Documentos del usuario
	}

	var (
		dlg                       *walk.Dialog
		leUsuario, leClave, leCod *walk.LineEdit
		lista                     *walk.ListBox
		cbArranque                *walk.CheckBox
		lbAviso                   *walk.Label
		btGuardar, btCerrar       *walk.PushButton
		btAnadir, btQuitar        *walk.PushButton
	)

	cuenta := "Escribe el usuario y la contraseña de tu nube (los mismos de la web)."
	if haySesion && cfg.Usuario != "" {
		cuenta = "Ya estás identificado como «" + cfg.Usuario + "». Deja la contraseña vacía para seguir\ncon esa cuenta, o escribe usuario y contraseña para entrar con otra."
	}
	textoBoton := "Entrar y empezar a copiar"
	if haySesion {
		textoBoton = "Guardar"
	}

	aviso := func(texto string) {
		_ = lbAviso.SetText(texto)
	}
	ocupado := func(si bool) {
		for _, w := range []walk.Widget{btGuardar, btAnadir, btQuitar, leUsuario, leClave, leCod, lista, cbArranque} {
			w.SetEnabled(!si)
		}
	}

	guardar := func() {
		usuario := strings.TrimSpace(leUsuario.Text())
		clave := leClave.Text()
		codigo := strings.TrimSpace(leCod.Text())
		arranque := cbArranque.Checked()
		elegidas := nucleo.LimpiarCarpetas(carpetas)
		switch {
		case len(elegidas) == 0:
			aviso("Elige al menos una carpeta para copiar.")
			return
		case clave == "" && !haySesion:
			aviso("Escribe tu usuario y tu contraseña.")
			return
		case clave != "" && usuario == "":
			aviso("Escribe tu usuario.")
			return
		}
		ocupado(true)
		if clave != "" {
			aviso("Entrando en tu nube…")
		}
		go func() {
			var err error
			if clave != "" {
				ctx, cancelar := context.WithTimeout(p.ctx, 90*time.Second)
				err = p.motor.Entrar(ctx, usuario, clave, codigo)
				cancelar()
			}
			dlg.Synchronize(func() {
				if err != nil {
					ocupado(false)
					_ = leClave.SetText("")
					aviso(mensajeDe(err))
					return
				}
				p.motor.PonerCarpetas(elegidas)
				p.vigia.Vigilar(elegidas)
				if e := plataforma.PonerArranque(arranque); e != nil {
					p.diario.Printf("no se pudo poner el arranque con Windows: %v", e)
				}
				dlg.Accept()
			})
		}()
	}

	err := Dialog{
		AssignTo:      &dlg,
		Title:         "Hispa Nube — copia de este ordenador",
		Icon:          p.icono,
		DefaultButton: &btGuardar,
		CancelButton:  &btCerrar,
		MinSize:       Size{Width: 520, Height: 480},
		Layout:        VBox{},
		Children: []Widget{
			GroupBox{
				Title:  "Tu cuenta",
				Layout: Grid{Columns: 2},
				Children: []Widget{
					TextLabel{ColumnSpan: 2, Text: cuenta},
					Label{Text: "Usuario:"},
					LineEdit{AssignTo: &leUsuario, Text: cfg.Usuario, MaxLength: 100},
					Label{Text: "Contraseña:"},
					LineEdit{AssignTo: &leClave, PasswordMode: true, MaxLength: 200},
					Label{Text: "Código (solo si usas segundo factor):"},
					LineEdit{AssignTo: &leCod, MaxLength: 40},
					TextLabel{ColumnSpan: 2, Text: "La contraseña no se guarda en este ordenador: solo un permiso de acceso,\ncifrado por Windows para tu cuenta."},
				},
			},
			GroupBox{
				Title:  "Carpetas que se copian",
				Layout: VBox{},
				Children: []Widget{
					ListBox{AssignTo: &lista, Model: carpetas, MinSize: Size{Height: 90}},
					Composite{
						Layout: HBox{MarginsZero: true},
						Children: []Widget{
							PushButton{AssignTo: &btAnadir, Text: "Añadir carpeta…", OnClicked: func() {
								fd := new(walk.FileDialog)
								fd.Title = "Elige una carpeta para copiar a tu nube"
								if ok, _ := fd.ShowBrowseFolder(dlg); ok && strings.TrimSpace(fd.FilePath) != "" {
									carpetas = nucleo.LimpiarCarpetas(append(carpetas, fd.FilePath))
									_ = lista.SetModel(carpetas)
									aviso("")
								}
							}},
							PushButton{AssignTo: &btQuitar, Text: "Quitar de la lista", OnClicked: func() {
								i := lista.CurrentIndex()
								if i < 0 || i >= len(carpetas) {
									aviso("Marca primero en la lista la carpeta que quieres quitar.")
									return
								}
								carpetas = append(append([]string(nil), carpetas[:i]...), carpetas[i+1:]...)
								_ = lista.SetModel(carpetas)
							}},
							HSpacer{},
						},
					},
					TextLabel{Text: "Se copian las fotos y los vídeos de estas carpetas y de las que tienen dentro.\nSolo se copia: aquí no se borra nada, ni en el ordenador ni en la nube.\nPara verlas, ordenarlas, compartirlas o borrarlas, usa la web."},
				},
			},
			Composite{
				Layout: HBox{MarginsZero: true},
				Children: []Widget{
					CheckBox{AssignTo: &cbArranque, Text: "Arrancar solo al encender el ordenador (recomendado)", Checked: !haySesion || plataforma.ArrancaConWindows()},
					HSpacer{},
				},
			},
			Label{AssignTo: &lbAviso, TextColor: walk.RGB(176, 0, 32), MinSize: Size{Height: 20}},
			Composite{
				Layout: HBox{MarginsZero: true},
				Children: []Widget{
					HSpacer{},
					PushButton{AssignTo: &btGuardar, Text: textoBoton, OnClicked: guardar},
					PushButton{AssignTo: &btCerrar, Text: "Cerrar", OnClicked: func() { dlg.Cancel() }},
				},
			},
		},
	}.Create(nil)
	if err != nil {
		p.diario.Printf("no se pudo crear la ventana: %v", err)
		return
	}
	if cfg.Usuario != "" {
		_ = leClave.SetFocus()
	}
	if dlg.Run() == walk.DlgCmdOK {
		p.refrescar()
		_ = p.ni.ShowInfo(titulo, "Listo. Hispa Nube copia en segundo plano; puedes cerrar esta ventana y seguir a lo tuyo. Está junto al reloj.")
	}
}

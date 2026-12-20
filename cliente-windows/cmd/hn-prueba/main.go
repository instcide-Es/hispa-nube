// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// hn-prueba: herramienta de consola para probar el NÚCLEO del cliente de escritorio (el mismo
// código que lleva el programa de Windows) contra un servidor de verdad, desde Linux o Windows.
//
//	hn-prueba -url URL -dir DATOS entrar USUARIO         (la contraseña, por la variable HN_CLAVE)
//	hn-prueba -url URL -dir DATOS -carpeta C pasada      (una pasada de copia; -cortar N la corta)
//	hn-prueba -url URL -dir DATOS -carpeta C bucle 30    (el bucle de fondo durante 30 segundos)
//	hn-prueba -url URL -dir DATOS resumen | yo | web | salir
//	hn-prueba.exe -dir DATOS windows                     (solo Windows: DPAPI, arranque, vigía)
//
// Guarda el token en claro en DATOS/acceso.txt (solo pruebas; el de Windows va con DPAPI).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"time"

	"hispanube/cliente-windows/nucleo"
	"hispanube/cliente-windows/plataforma"
)

type lista []string

func (l *lista) String() string     { return fmt.Sprint(*l) }
func (l *lista) Set(v string) error { *l = append(*l, v); return nil }

// cortador deja pasar N trozos y luego corta la «red», para probar que la subida se reanuda.
type cortador struct {
	api      *nucleo.Cliente
	quedan   int64
	cancelar context.CancelFunc
	trozos   int64
}

func (c *cortador) SubidaTrozo(ctx context.Context, id string, offset int64, datos []byte) (int64, error) {
	if c.cancelar != nil && atomic.AddInt64(&c.quedan, -1) < 0 {
		c.cancelar()
		return 0, context.Canceled
	}
	atomic.AddInt64(&c.trozos, 1)
	if offset == 0 || offset%(8<<20) == 0 {
		fmt.Printf("    trozo en offset=%d (%d bytes)\n", offset, len(datos))
	}
	return c.api.SubidaTrozo(ctx, id, offset, datos)
}

func main() {
	var carpetas lista
	url := flag.String("url", os.Getenv("HN_URL"), "dirección del servidor")
	dir := flag.String("dir", "", "carpeta de datos del cliente (config, registro y token)")
	personal := flag.String("personal", "", "carpeta personal (para calcular la procedencia)")
	cortar := flag.Int("cortar", -1, "pasada: cortar la subida tras N trozos de 1 MiB (prueba de reanudación)")
	flag.Var(&carpetas, "carpeta", "carpeta a copiar (se puede repetir)")
	flag.Parse()
	if *dir == "" || flag.NArg() == 0 {
		fmt.Fprintln(os.Stderr, "uso: hn-prueba -url URL -dir DATOS [-carpeta C]… entrar USUARIO | pasada | bucle SEG | resumen | yo | salir")
		os.Exit(2)
	}
	if *personal == "" {
		*personal = plataforma.Personal()
	}
	almacen := plataforma.AlmacenFichero{Ruta: filepath.Join(*dir, "acceso.txt")}
	ctx := context.Background()
	token, _ := almacen.Leer()
	api := nucleo.NuevoCliente(*url, token, "HispaNube-prueba/"+nucleo.Version)

	morir := func(err error) {
		var a *nucleo.ErrorAPI
		if errors.As(err, &a) {
			fmt.Printf("RECHAZADO (%d): %s\n", a.Codigo, a.Mensaje)
		} else {
			fmt.Printf("ERROR: %v\n", err)
		}
		os.Exit(1)
	}

	switch flag.Arg(0) {
	case "entrar":
		m := nucleo.NuevoMotor(nucleo.Opciones{Dir: *dir, URL: *url, Dispositivo: plataforma.Dispositivo(), Personal: *personal, Almacen: almacen})
		if err := m.Entrar(ctx, flag.Arg(1), os.Getenv("HN_CLAVE"), os.Getenv("HN_CODIGO")); err != nil {
			morir(err)
		}
		t, _ := almacen.Leer()
		fmt.Printf("identificado como %q (%s); token de %d caracteres guardado\n", m.Config().Usuario, m.Config().Nombre, len(t))

	case "yo":
		u, n, err := api.Yo(ctx)
		if err != nil {
			morir(err)
		}
		fmt.Printf("usuario=%s nombre=%s\n", u, n)

	case "resumen":
		r, err := api.Resumen(ctx)
		if err != nil {
			morir(err)
		}
		fmt.Printf("en_nube=%d bytes=%d\n", r.EnNube, r.Bytes)

	case "web":
		u, err := api.WebEntrada(ctx)
		if err != nil {
			morir(err)
		}
		fmt.Printf("pase de un solo uso conseguido (dirección de %d caracteres)\n", len(u))

	case "salir":
		api.Salir(ctx)
		_ = almacen.Borrar()
		fmt.Println("sesión cerrada y token borrado")

	case "pasada":
		rec := nucleo.Listar(carpetas, *personal, 0)
		fmt.Printf("carpetas: %d ficheros admitidos, %d no admitidos, %d demasiado grandes, ilegibles=%v\n",
			len(rec.Elementos), rec.NoAdmitidos, rec.Grandes, rec.Ilegibles)
		reg := nucleo.AbrirRegistro(filepath.Join(*dir, "registro.json"))
		ctxP, cancelar := context.WithCancel(ctx)
		defer cancelar()
		c := &cortador{api: api}
		if *cortar >= 0 {
			c.quedan, c.cancelar = int64(*cortar), cancelar
		}
		cop := &nucleo.Copiador{API: api, Registro: reg, Lector: &nucleo.LectorFicheros{API: c}}
		cop.AlReanudar = func(e nucleo.Elemento, desde int64) {
			fmt.Printf("    REANUDA «%s» desde el byte %d de %d\n", e.Nombre, desde, e.Tamano)
		}
		ultimo := ""
		est, err := cop.Pasada(ctxP, rec.Elementos, func(e nucleo.EstadoCopia) {
			l := fmt.Sprintf("  [%d/%d, fallidas %d] %s", e.Copiadas, e.Total, e.Fallidas, e.Mensaje)
			if l != ultimo {
				fmt.Println(l)
				ultimo = l
			}
		})
		_ = reg.Guardar()
		fmt.Printf("trozos enviados en esta pasada: %d\n", c.trozos)
		if err != nil {
			if nucleo.EsCancelado(err) {
				fmt.Println("PASADA CORTADA (simulación de corte)")
				return
			}
			morir(err)
		}
		fmt.Printf("FIN: copiadas=%d total=%d fallidas=%d detenida=%v codigo=%d mensaje=%q\n",
			est.Copiadas, est.Total, est.Fallidas, est.Detenida, est.Codigo, est.Mensaje)

	case "bucle":
		seg, _ := strconv.Atoi(flag.Arg(1))
		if seg <= 0 {
			seg = 20
		}
		m := nucleo.NuevoMotor(nucleo.Opciones{
			Dir: *dir, URL: *url, Dispositivo: plataforma.Dispositivo(), Personal: *personal, Almacen: almacen,
			Log: func(f string, a ...any) { fmt.Printf("  diario: "+f+"\n", a...) },
			AlCambiar: func(e nucleo.Estado) {
				fmt.Printf("  estado: fase=%d %q | %s\n", e.Fase, e.Mensaje, e.Linea(time.Now()))
			},
			AlPedirSesion: func(motivo string) { fmt.Printf("  PIDE SESIÓN: %s\n", motivo) },
		})
		if len(carpetas) > 0 {
			m.PonerCarpetas(carpetas)
		}
		ctxB, cancelar := context.WithTimeout(ctx, time.Duration(seg)*time.Second)
		defer cancelar()
		m.Bucle(ctxB)
		e := m.Estado()
		fmt.Printf("FIN BUCLE: fase=%d copiadas=%d total=%d en_nube=%d | %s | sesión=%v\n",
			e.Fase, e.Copiadas, e.Total, e.EnNube, e.Linea(time.Now()), m.HaySesion())

	case "windows":
		os.Exit(autopruebaWindows(*dir))

	default:
		fmt.Fprintln(os.Stderr, "orden desconocida:", flag.Arg(0))
		os.Exit(2)
	}
}

// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"hispanube/cliente-windows/plataforma"
)

// autopruebaWindows comprueba, en un Windows de verdad, las piezas propias de Windows del
// cliente: guardar el token con DPAPI, la orden de arranque en HKCU\…\Run, las carpetas
// conocidas y el vigía de carpetas. No toca la red. Deja todo como estaba.
//
//	hn-prueba.exe -dir %TEMP%\hn-prueba windows
func autopruebaWindows(dir string) int {
	fallos := 0
	ver := func(nombre string, bien bool, detalle string) {
		marca := "BIEN "
		if !bien {
			marca = "FALLA"
			fallos++
		}
		fmt.Printf("%s  %s  %s\n", marca, nombre, detalle)
	}
	fmt.Println("carpeta de datos:", plataforma.DirDatos())
	fmt.Println("carpeta personal:", plataforma.Personal())
	fmt.Println("carpetas propuestas:", plataforma.CarpetasPropuestas())
	fmt.Println("dispositivo:", plataforma.Dispositivo())

	// 1. DPAPI: lo que queda en el disco no es el token, y se recupera igual.
	_ = os.MkdirAll(dir, 0o700)
	alm := plataforma.AlmacenDPAPI{Ruta: filepath.Join(dir, "acceso.dpapi")}
	const token = "token-de-prueba-0123456789-ABCDEFG"
	err := alm.Guardar(token)
	ver("DPAPI: guardar", err == nil, fmt.Sprint(err))
	crudo, _ := os.ReadFile(alm.Ruta)
	ver("DPAPI: en el disco va cifrado", len(crudo) > len(token) && !bytes.Contains(crudo, []byte(token)), fmt.Sprintf("%d bytes", len(crudo)))
	leido, err := alm.Leer()
	ver("DPAPI: leer", err == nil && leido == token, fmt.Sprint(err))
	if len(crudo) > 10 {
		crudo[len(crudo)/2] ^= 0xFF
		_ = os.WriteFile(alm.Ruta, crudo, 0o600)
		leido, err = alm.Leer()
		ver("DPAPI: un fichero tocado no se descifra", err == nil && leido == "", fmt.Sprint(err))
	}
	ver("DPAPI: borrar", alm.Borrar() == nil && alm.Borrar() == nil, "")
	leido, _ = alm.Leer()
	ver("DPAPI: tras borrar no hay token", leido == "", "")

	// 2. Arranque con la sesión (HKCU\…\Run). Se deja como estaba.
	antes := plataforma.ArrancaConWindows()
	if !antes {
		err = plataforma.PonerArranque(true)
		ver("Arranque: poner", err == nil && plataforma.ArrancaConWindows(), fmt.Sprint(err))
		err = plataforma.PonerArranque(false)
		ver("Arranque: quitar", err == nil && !plataforma.ArrancaConWindows(), fmt.Sprint(err))
	} else {
		fmt.Println("(el arranque con Windows ya estaba puesto: no se toca)")
	}

	// 3. Vigía de carpetas: avisa cuando aparece un fichero en la carpeta y en una subcarpeta.
	raiz := filepath.Join(dir, "vigia")
	_ = os.MkdirAll(filepath.Join(raiz, "sub"), 0o700)
	aviso := make(chan struct{}, 1)
	v := plataforma.NuevoVigia(func() {
		select {
		case aviso <- struct{}{}:
		default:
		}
	})
	v.Vigilar([]string{raiz})
	for _, caso := range []struct{ nombre, ruta string }{
		{"Vigía: avisa de un fichero nuevo en la carpeta", filepath.Join(raiz, "nueva.jpg")},
		{"Vigía: avisa de un fichero nuevo en una subcarpeta", filepath.Join(raiz, "sub", "otra.jpg")},
	} {
		time.Sleep(300 * time.Millisecond)
		_ = os.WriteFile(caso.ruta, []byte("x"), 0o600)
		select {
		case <-aviso:
			ver(caso.nombre, true, "")
		case <-time.After(12 * time.Second):
			ver(caso.nombre, false, "no avisó en 12 s (el cliente mira cada minuto igualmente)")
		}
	}
	v.Vigilar(nil)
	_ = os.RemoveAll(raiz)

	// 4. Una sola instancia.
	ver("Instancia única: la primera entra", plataforma.UnicaInstancia(), "")
	ver("Instancia única: la segunda no", !plataforma.UnicaInstancia(), "")

	if fallos == 0 {
		fmt.Println("TODO BIEN")
	} else {
		fmt.Printf("%d COMPROBACIONES FALLAN\n", fallos)
	}
	return fallos
}

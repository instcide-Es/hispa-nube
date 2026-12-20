// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Paquete plataforma: lo propio de Windows (guardar el token con DPAPI, arrancar con la sesión,
// vigilar carpetas, carpetas conocidas). Fuera de Windows solo hay lo justo para compilar y
// probar el núcleo.
package plataforma

import (
	"errors"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"

	"hispanube/cliente-windows/nucleo"
)

// AlmacenDPAPI guarda el token cifrado con DPAPI de Windows (CryptProtectData): solo la MISMA
// cuenta de Windows en ESTE equipo puede descifrarlo. Es el AlmacenSeguro de la app Android. En
// el disco solo queda el texto cifrado; el token en claro no se escribe nunca.
type AlmacenDPAPI struct {
	Ruta string // %APPDATA%\HispaNube\acceso.dpapi
}

// entropia liga el cifrado a este programa: otro programa de la misma cuenta que llame a
// CryptUnprotectData sin ella no lo descifra por casualidad. (No es un secreto.)
var entropia = []byte("HispaNube/cliente-windows/token/v1")

func bloque(b []byte) *windows.DataBlob {
	if len(b) == 0 {
		return &windows.DataBlob{}
	}
	return &windows.DataBlob{Size: uint32(len(b)), Data: &b[0]}
}

func copiarYLiberar(b *windows.DataBlob) []byte {
	if b.Data == nil {
		return nil
	}
	out := make([]byte, b.Size)
	copy(out, unsafe.Slice(b.Data, b.Size))
	_, _ = windows.LocalFree(windows.Handle(unsafe.Pointer(b.Data)))
	return out
}

// Cifrar protege «claro» con DPAPI (ámbito: el usuario de Windows actual).
func Cifrar(claro []byte) ([]byte, error) {
	var salida windows.DataBlob
	if err := windows.CryptProtectData(bloque(claro), nil, bloque(entropia), 0, nil,
		windows.CRYPTPROTECT_UI_FORBIDDEN, &salida); err != nil {
		return nil, err
	}
	return copiarYLiberar(&salida), nil
}

// Descifrar deshace Cifrar.
func Descifrar(cifrado []byte) ([]byte, error) {
	var salida windows.DataBlob
	if err := windows.CryptUnprotectData(bloque(cifrado), nil, bloque(entropia), 0, nil,
		windows.CRYPTPROTECT_UI_FORBIDDEN, &salida); err != nil {
		return nil, err
	}
	return copiarYLiberar(&salida), nil
}

func (a AlmacenDPAPI) Leer() (string, error) {
	b, err := os.ReadFile(a.Ruta)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	claro, err := Descifrar(b)
	if err != nil {
		// No se puede descifrar (se copió de otro equipo u otra cuenta): como si no hubiera.
		return "", nil
	}
	// El token es texto corto sin espacios (base64 de URL). Si lo descifrado no lo parece, el
	// fichero está estropeado: como si no hubiera.
	if len(claro) == 0 || len(claro) > 512 {
		return "", nil
	}
	for _, c := range claro {
		if c <= ' ' || c > '~' {
			return "", nil
		}
	}
	return string(claro), nil
}

func (a AlmacenDPAPI) Guardar(token string) error {
	cif, err := Cifrar([]byte(token))
	if err != nil {
		return err
	}
	return nucleo.EscribirAtomico(a.Ruta, cif, 0o600)
}

func (a AlmacenDPAPI) Borrar() error {
	err := os.Remove(a.Ruta)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

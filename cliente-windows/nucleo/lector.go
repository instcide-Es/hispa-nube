// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package nucleo

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
)

// TamTrozo: 1 MiB por trozo, como la app Android.
const TamTrozo = 1 << 20

// Trozos es lo que el lector necesita de la API para mandar bytes.
type Trozos interface {
	SubidaTrozo(ctx context.Context, id string, offset int64, datos []byte) (int64, error)
}

// LectorFicheros lee los ficheros del disco. Todo fallo de LECTURA es *ErrIlegible (no red).
type LectorFicheros struct {
	API Trozos
	// AlEnviar, si no es nil, se llama tras cada trozo aceptado (bytes enviados del fichero).
	AlEnviar func(e Elemento, enviados int64)
}

func (l *LectorFicheros) abrir(e Elemento) (*os.File, error) {
	f, err := os.Open(e.Ruta)
	if err != nil {
		return nil, &ErrIlegible{Motivo: "no se pudo abrir el fichero", Causa: err}
	}
	// Si el fichero ha cambiado desde que se miró la carpeta, lo que se sabe de él (tamaño y
	// fecha) ya no vale: se deja para la próxima pasada, que lo verá como nuevo.
	if info, err := f.Stat(); err != nil || info.Size() != e.Tamano || info.ModTime().UnixMilli() != e.ModMS {
		f.Close()
		return nil, &ErrIlegible{Motivo: "el fichero ha cambiado mientras se copiaba"}
	}
	return f, nil
}

// SHA256 calcula el sha256 del fichero (en hexadecimal, minúsculas).
func (l *LectorFicheros) SHA256(ctx context.Context, e Elemento) (string, error) {
	f, err := l.abrir(e)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	buf := make([]byte, TamTrozo)
	var leidos int64
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		n, err := f.Read(buf)
		if n > 0 {
			h.Write(buf[:n])
			leidos += int64(n)
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", &ErrIlegible{Motivo: "no se pudo leer el fichero", Causa: err}
		}
	}
	if leidos != e.Tamano {
		return "", &ErrIlegible{Motivo: "el fichero ha cambiado mientras se leía"}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Enviar manda el fichero desde el byte «desde», trozo a trozo. Devuelve true si llegó al final;
// false si hubo un descuadre de offset (hay que reabrir desde lo que diga el servidor).
func (l *LectorFicheros) Enviar(ctx context.Context, e Elemento, subidaID string, desde int64) (bool, error) {
	f, err := l.abrir(e)
	if err != nil {
		return false, err
	}
	defer f.Close()
	if desde < 0 || desde > e.Tamano {
		return false, &ErrIlegible{Motivo: "el servidor tiene más bytes que el fichero"}
	}
	if _, err := f.Seek(desde, io.SeekStart); err != nil {
		return false, &ErrIlegible{Motivo: "no se pudo avanzar en el fichero", Causa: err}
	}
	offset := desde
	buf := make([]byte, TamTrozo)
	for {
		n, err := io.ReadFull(f, buf)
		if n > 0 {
			// Entre trozo y trozo: si se ha pausado o se sale, no se sube ni uno más (lo subido
			// no se pierde: la próxima pasada sigue por donde iba).
			if e := ctx.Err(); e != nil {
				return false, e
			}
			recibido, errT := l.API.SubidaTrozo(ctx, subidaID, offset, buf[:n])
			if errT != nil {
				return false, errT
			}
			if recibido != offset+int64(n) {
				return false, nil // descuadre → reabrir
			}
			offset += int64(n)
			if l.AlEnviar != nil {
				l.AlEnviar(e, offset)
			}
		}
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			break
		}
		if err != nil {
			return false, &ErrIlegible{Motivo: "no se pudo leer el fichero", Causa: err}
		}
	}
	return true, nil
}

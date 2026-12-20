// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package main

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"hispanube/internal/fotos"
)

// jpegMinimo es una cabecera JPEG suficiente para que el importador lo reconozca como foto.
var jpegMinimo = append([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0, 16, 'J', 'F', 'I', 'F', 0, 1}, make([]byte, 64)...)

// El importador solo debe mirar ficheros NORMALES: un fichero que sea enlace simbólico (aunque
// apunte a una foto de verdad de fuera de la carpeta), una carpeta enlazada o una tubería no se
// abren ni se cuentan como medios.
func TestImportadorSaltaEnlacesYFicherosEspeciales(t *testing.T) {
	fuera := t.TempDir() // lo que NO debe importarse nunca
	secreto := filepath.Join(fuera, "secreto.jpg")
	if err := os.WriteFile(secreto, jpegMinimo, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fuera, "otra.jpg"), jpegMinimo, 0o600); err != nil {
		t.Fatal(err)
	}

	origen := t.TempDir()
	if err := os.WriteFile(filepath.Join(origen, "buena.jpg"), jpegMinimo, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(origen, "notas.txt"), []byte("esto no es una foto, es texto"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secreto, filepath.Join(origen, "enlace.jpg")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(fuera, filepath.Join(origen, "carpeta-enlazada")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(origen, "no-existe"), filepath.Join(origen, "roto.jpg")); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(origen, "tuberia.jpg"), 0o600); err != nil {
		t.Fatal(err)
	}

	registro := slog.New(slog.NewTextHandler(io.Discard, nil))
	hecho := make(chan resumen, 1)
	go func() {
		// dry-run: recorre y reconoce por contenido igual que el import real, sin base de datos.
		r, err := importarUsuario(context.Background(), fotos.Ingesta{}, nil,
			par{origen: origen, cuenta: "prueba"}, 0, true, 0, true, registro)
		if err != nil {
			t.Error(err)
		}
		hecho <- r
	}()

	select {
	case r := <-hecho:
		if r.vistasFoto != 1 || r.vistasVideo != 0 {
			t.Errorf("medios vistos = %d fotos y %d vídeos; se esperaba solo buena.jpg (1 foto)", r.vistasFoto, r.vistasVideo)
		}
		if r.noRegulares != 4 {
			t.Errorf("saltados = %d; se esperaban 4 (enlace a fichero, enlace a carpeta, enlace roto y tubería)", r.noRegulares)
		}
		if r.noMedios != 1 {
			t.Errorf("no-medios = %d; se esperaba 1 (notas.txt)", r.noMedios)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("el importador se quedó colgado (¿abrió la tubería?)")
	}
}

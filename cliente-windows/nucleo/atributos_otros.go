// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

//go:build !windows

package nucleo

import "io/fs"

// Fuera de Windows (solo para compilar y probar el núcleo) las rutas distinguen mayúsculas.
const insensible = false

func ocultoDelSistema(d fs.DirEntry) bool { return false }
func soloEnLaNube(info fs.FileInfo) bool  { return false }

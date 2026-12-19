// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Paquete migraciones: guarda los ficheros .sql de migración de la base de datos,
// empotrados en el binario para que el servidor sea un solo fichero portable.
//
// Cada migración es un fichero NNNN_descripcion.sql. Se aplican en orden por su número.
// Para añadir una migración nueva: crear el siguiente fichero (p. ej. 0002_...) y ya está.
package migraciones

import "embed"

//go:embed *.sql
var Archivos embed.FS

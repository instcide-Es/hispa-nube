// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package nucleo

import (
	"io/fs"
	"syscall"
)

// En Windows las rutas no distinguen mayúsculas.
const insensible = true

const (
	atrOculto       = 0x2
	atrSistema      = 0x4
	atrSinConexion  = 0x1000   // FILE_ATTRIBUTE_OFFLINE
	atrTraerAlAbrir = 0x40000  // FILE_ATTRIBUTE_RECALL_ON_OPEN
	atrTraerAlLeer  = 0x400000 // FILE_ATTRIBUTE_RECALL_ON_DATA_ACCESS
)

func atributos(info fs.FileInfo) uint32 {
	if d, ok := info.Sys().(*syscall.Win32FileAttributeData); ok && d != nil {
		return d.FileAttributes
	}
	return 0
}

// ocultoDelSistema: carpetas ocultas Y de sistema a la vez (papelera, enlaces de compatibilidad
// como «Mi música» dentro de Documentos…). Una carpeta solo oculta sí se copia si se eligió.
func ocultoDelSistema(d fs.DirEntry) bool {
	info, err := d.Info()
	if err != nil {
		return false
	}
	a := atributos(info)
	return a&atrOculto != 0 && a&atrSistema != 0
}

// soloEnLaNube: marcadores de OneDrive («archivos a petición») y similares que NO están en el
// disco. Leerlos obligaría a Windows a descargarlos enteros, así que no se tocan.
func soloEnLaNube(info fs.FileInfo) bool {
	return atributos(info)&(atrSinConexion|atrTraerAlAbrir|atrTraerAlLeer) != 0
}

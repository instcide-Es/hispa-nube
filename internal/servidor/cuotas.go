// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Cuotas de espacio por usuario: el servicio es privado y está abierto a internet, así que ni
// los usuarios dados de alta deben poder llenar el disco. La cuota del usuario (si es > 0) manda;
// si no, se usa la cuota por defecto del servidor (config). Si ambas son 0, no hay límite.
//
// El uso cuenta TANTO las fotos COMO los archivos (fase 4): es un único cupo por persona.
package servidor

import (
	"context"

	"hispanube/internal/agenda"
	"hispanube/internal/archivos"
	"hispanube/internal/fotos"
	"hispanube/internal/usuarios"
)

// cuotaBytes devuelve el límite de espacio del usuario en bytes (0 = sin límite).
func (s *Servidor) cuotaBytes(u *usuarios.Usuario) int64 {
	mb := s.cfg.CuotaMBDefecto
	if u.CuotaMB > 0 {
		mb = u.CuotaMB
	}
	if mb <= 0 {
		return 0
	}
	return int64(mb) * 1024 * 1024
}

// usoTotalBytes suma lo que ocupan las fotos, los archivos y la agenda (vCard/iCal) de un usuario.
// Es un único cupo por persona.
func (s *Servidor) usoTotalBytes(ctx context.Context, usuarioID int64) int64 {
	uf, _ := fotos.UsoBytes(ctx, s.bd, usuarioID)
	ua, _ := archivos.UsoBytes(ctx, s.bd, usuarioID)
	ug := agenda.BytesDeUsuario(ctx, s.bd, usuarioID) // N-22: la agenda cuenta para la cuota
	return uf + ua + ug
}

// bytesSubidasAbiertas suma los tamaños DECLARADOS de las subidas a medias del usuario, para que
// cuenten también para la cuota (N-20): así no se puede reservar espacio abriendo muchas subidas.
func (s *Servidor) bytesSubidasAbiertas(ctx context.Context, usuarioID int64) int64 {
	_, bytes, _ := s.almacenSubidas().ResumenAbiertas(ctx, usuarioID)
	return bytes
}

// cuotaSupera indica si guardar nuevosBytes dejaría al usuario por encima de su cuota. Cuenta lo
// ya guardado (fotos + archivos) Y lo reservado por subidas a medias. Devuelve false si no hay límite.
func (s *Servidor) cuotaSupera(ctx context.Context, u *usuarios.Usuario, nuevosBytes int64) bool {
	lim := s.cuotaBytes(u)
	if lim <= 0 {
		return false
	}
	return s.usoTotalBytes(ctx, u.ID)+s.bytesSubidasAbiertas(ctx, u.ID)+nuevosBytes > lim
}

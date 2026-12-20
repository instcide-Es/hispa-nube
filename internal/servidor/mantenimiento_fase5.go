// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Tareas periódicas de la fase 5a: vaciado automático de las papeleras (fotos y archivos) a los N
// días, recálculo de los avisos de cada usuario, y la memoria de los logins a medias del 2FA.
package servidor

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"os"
	"time"

	"hispanube/internal/ajustes"
	"hispanube/internal/avisos"
	"hispanube/internal/cola"
	"hispanube/internal/fotos"
	"hispanube/internal/usuarios"
)

// tareasPeriodicas: barrido de papeleras + recálculo de avisos. Se llama al arrancar y cada hora.
func (s *Servidor) tareasPeriodicas(ctx context.Context) {
	s.barrerPapeleras(ctx)
	s.recalcularAvisosTodos(ctx)
}

// barrerPapeleras purga definitivamente lo que lleva en la papelera más de papelera_dias días.
func (s *Servidor) barrerPapeleras(ctx context.Context) {
	dias := ajustes.Entero(ctx, s.bd, ajustes.PapeleraDias, 30)
	if dias <= 0 {
		return
	}
	// Fotos.
	caducadas, err := fotos.CaducadasEnPapelera(ctx, s.bd, dias)
	if err == nil {
		for _, f := range caducadas {
			hash, ruta, perr := fotos.Purgar(ctx, s.bd, f.ID, f.UsuarioID)
			if perr != nil {
				continue
			}
			s.borrarOriginalYMiniaturas(hash, ruta)
		}
		if len(caducadas) > 0 {
			s.registro.Info("papelera de fotos vaciada (automático)", "borradas", len(caducadas), "dias", dias)
		}
	}
	// Archivos y carpetas.
	if n := s.almacenArchivos().BarrerPapelera(ctx, dias); n > 0 {
		s.registro.Info("papelera de archivos vaciada (automático)", "purgados", n, "dias", dias)
	}
}

// borrarOriginalYMiniaturas borra del disco el original (si ya no lo usa nadie) y sus miniaturas.
func (s *Servidor) borrarOriginalYMiniaturas(hash, ruta string) {
	if hash == "" {
		return
	}
	if ruta != "" {
		_ = os.Remove(ruta)
	}
	_ = os.Remove(cola.RutaMini(s.cfg.RutaMiniaturas, hash, cola.TamRejilla))
	_ = os.Remove(cola.RutaMini(s.cfg.RutaMiniaturas, hash, cola.TamGrande))
}

// recalcularAvisosTodos repasa los avisos de cada usuario (espacio y fotos repetidas).
func (s *Servidor) recalcularAvisosTodos(ctx context.Context) {
	lista, err := usuarios.Listar(ctx, s.bd)
	if err != nil {
		return
	}
	for i := range lista {
		s.recalcularAvisos(ctx, &lista[i])
	}
}

// recalcularAvisos actualiza los avisos de UN usuario (se llama también tras subir/borrar).
func (s *Servidor) recalcularAvisos(ctx context.Context, u *usuarios.Usuario) {
	// Aviso de espacio: si tiene cuota y ha usado el 90% o más.
	lim := s.cuotaBytes(u)
	if lim > 0 {
		uso := s.usoTotalBytes(ctx, u.ID)
		pct := int(uso * 100 / lim)
		if pct >= 90 {
			texto := "Te queda poco espacio: has usado el " + itoa(pct) + "% de tu cuota."
			_ = avisos.Poner(ctx, s.bd, u.ID, avisos.TipoEspacio, texto, "/archivos")
		} else {
			avisos.Quitar(ctx, s.bd, u.ID, avisos.TipoEspacio)
		}
	} else {
		avisos.Quitar(ctx, s.bd, u.ID, avisos.TipoEspacio)
	}

	// Aviso de fotos «puede que repetidas».
	if n := fotos.ContarGruposRepetidas(ctx, s.bd, u.ID); n > 0 {
		grupos := "grupos"
		if n == 1 {
			grupos = "grupo"
		}
		texto := "Puede que tengas fotos repetidas: " + itoa(n) + " " + grupos + " para revisar."
		_ = avisos.Poner(ctx, s.bd, u.ID, avisos.TipoRepetidas, texto, "/repetidas")
	} else {
		avisos.Quitar(ctx, s.bd, u.ID, avisos.TipoRepetidas)
	}
}

// --- Memoria de los logins a medias del 2FA --------------------------------------------------

const duracionPendiente2FA = 5 * time.Minute

// crearPendiente2FA guarda un login a medias (contraseña correcta, falta el código) y devuelve un
// identificador opaco que viaja en una cookie corta.
func (s *Servidor) crearPendiente2FA(usuarioID int64) string {
	return s.crearPendiente2FADe(usuarioID, false)
}

// crearPendiente2FADe es crearPendiente2FA indicando si el primer paso fue un pase de la app
// (desdeApp) en vez de la contraseña: al acertar el código, la sesión será «de la app».
func (s *Servidor) crearPendiente2FADe(usuarioID int64, desdeApp bool) string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	id := base64.RawURLEncoding.EncodeToString(b)
	s.pend2FAMu.Lock()
	s.pend2FA[id] = pendiente2FA{usuarioID: usuarioID, expira: time.Now().Add(duracionPendiente2FA), desdeApp: desdeApp}
	s.pend2FAMu.Unlock()
	return id
}

// tomarPendiente2FA devuelve el usuario de un login a medias (sin consumirlo todavía).
func (s *Servidor) tomarPendiente2FA(id string) (int64, bool) {
	s.pend2FAMu.Lock()
	defer s.pend2FAMu.Unlock()
	p, ok := s.pend2FA[id]
	if !ok || time.Now().After(p.expira) {
		delete(s.pend2FA, id)
		return 0, false
	}
	return p.usuarioID, true
}

// pendiente2FADesdeApp dice si un login a medias empezó con un pase de la app.
func (s *Servidor) pendiente2FADesdeApp(id string) bool {
	s.pend2FAMu.Lock()
	defer s.pend2FAMu.Unlock()
	return s.pend2FA[id].desdeApp
}

// cerrarPendiente2FA borra un login a medias (al completarse o cancelarse).
func (s *Servidor) cerrarPendiente2FA(id string) {
	s.pend2FAMu.Lock()
	delete(s.pend2FA, id)
	s.pend2FAMu.Unlock()
}

func (s *Servidor) limpiarPendientes2FA() {
	ahora := time.Now()
	s.pend2FAMu.Lock()
	for k, v := range s.pend2FA {
		if ahora.After(v.expira) {
			delete(s.pend2FA, k)
		}
	}
	s.pend2FAMu.Unlock()
}

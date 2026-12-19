// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Acciones de administración de la fase 5a: AJUSTES globales (papelera, versiones, exigir 2FA) y
// quitarle el segundo factor a un usuario (si lo pierde). Solo administrador (ver conAdmin).
package servidor

import (
	"net/http"
	"strconv"
	"strings"

	"hispanube/internal/ajustes"
	"hispanube/internal/usuarios"
)

func (s *Servidor) adminAjustesHandler(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	ctx := r.Context()
	entero := func(campo string, pordef int) int {
		n, err := strconv.Atoi(strings.TrimSpace(r.PostForm.Get(campo)))
		if err != nil || n < 0 {
			return pordef
		}
		return n
	}
	_ = ajustes.FijarEntero(ctx, s.bd, ajustes.PapeleraDias, entero("papelera_dias", 30))
	_ = ajustes.FijarEntero(ctx, s.bd, ajustes.VersionesMax, entero("versiones_max", 10))
	_ = ajustes.FijarEntero(ctx, s.bd, ajustes.VersionesDias, entero("versiones_dias", 90))
	_ = ajustes.FijarBool(ctx, s.bd, ajustes.Exigir2FA, r.PostForm.Get("exigir_2fa") == "1")
	s.volverAlPanel(w, r, "Ajustes guardados.", "")
}

func (s *Servidor) adminQuitar2FAHandler(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err := usuarios.Desactivar2FA(r.Context(), s.bd, id); err != nil {
		s.volverAlPanel(w, r, "", "No se pudo quitar el segundo factor.")
		return
	}
	s.volverAlPanel(w, r, "Segundo factor quitado a la cuenta (podrá entrar solo con la contraseña).", "")
}

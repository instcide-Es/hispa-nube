// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Paquete avisos: avisos sencillos DENTRO de la web (campana en la barra). Nada de correo ni
// Telegram por ahora (no hay servidor de correo); el sitio queda preparado para añadirlos. Hay
// como mucho UN aviso vigente por (usuario, tipo): se actualiza en vez de acumularse.
package avisos

import (
	"context"
	"database/sql"
	"time"
)

// Tipos de aviso.
const (
	TipoEspacio   = "espacio"
	TipoRepetidas = "repetidas"
	TipoPapelera  = "papelera"
	// TipoEntradaApp: se ha entrado en la web con un pase de la app (W-1). Deja rastro de la
	// última vez, por si no ha sido el dueño del móvil.
	TipoEntradaApp = "entrada_app"
)

// Aviso es un aviso para mostrar en la web.
type Aviso struct {
	ID     int64
	Tipo   string
	Texto  string
	URL    string
	Leido  bool
	Creado time.Time
}

// Poner crea o actualiza el aviso de un tipo para un usuario. Si ya había uno de ese tipo, se
// pisa con el texto nuevo y vuelve a quedar sin leer.
func Poner(ctx context.Context, bd *sql.DB, usuarioID int64, tipo, texto, url string) error {
	_, err := bd.ExecContext(ctx, `
		INSERT INTO avisos (usuario_id, tipo, texto, url, leido, creado)
		VALUES (?,?,?,?,0,?)
		ON CONFLICT(usuario_id, tipo) DO UPDATE SET
		    texto = excluded.texto, url = excluded.url, leido = 0, creado = excluded.creado`,
		usuarioID, tipo, texto, url, time.Now().UTC().Format(time.RFC3339))
	return err
}

// Quitar borra el aviso de un tipo (cuando la causa desaparece, p. ej. ya hay espacio).
func Quitar(ctx context.Context, bd *sql.DB, usuarioID int64, tipo string) {
	_, _ = bd.ExecContext(ctx, `DELETE FROM avisos WHERE usuario_id = ? AND tipo = ?`, usuarioID, tipo)
}

// Listar devuelve los avisos del usuario (los más nuevos primero).
func Listar(ctx context.Context, bd *sql.DB, usuarioID int64) ([]Aviso, error) {
	filas, err := bd.QueryContext(ctx,
		`SELECT id, tipo, texto, url, leido, creado FROM avisos
		  WHERE usuario_id = ? ORDER BY creado DESC, id DESC`, usuarioID)
	if err != nil {
		return nil, err
	}
	defer filas.Close()
	var out []Aviso
	for filas.Next() {
		var a Aviso
		var leido int
		var creado string
		if err := filas.Scan(&a.ID, &a.Tipo, &a.Texto, &a.URL, &leido, &creado); err != nil {
			return nil, err
		}
		a.Leido = leido != 0
		a.Creado, _ = time.Parse(time.RFC3339, creado)
		out = append(out, a)
	}
	return out, filas.Err()
}

// SinLeer cuenta los avisos sin leer del usuario (para el número de la campana).
func SinLeer(ctx context.Context, bd *sql.DB, usuarioID int64) int {
	var n int
	_ = bd.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM avisos WHERE usuario_id = ? AND leido = 0`, usuarioID).Scan(&n)
	return n
}

// MarcarLeidos marca todos los avisos del usuario como leídos (al abrir la página de avisos).
func MarcarLeidos(ctx context.Context, bd *sql.DB, usuarioID int64) {
	_, _ = bd.ExecContext(ctx, `UPDATE avisos SET leido = 1 WHERE usuario_id = ?`, usuarioID)
}

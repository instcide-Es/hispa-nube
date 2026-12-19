// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Paquete cola: la cola de miniaturas «domada». Pocos trabajadores, con nice/ionice, que
// AFLOJAN en las ventanas delicadas (copia de ClicGest 04:20–05:40 y copia de fotos 06:00–06:15)
// para no competir por disco y CPU con el resto de la Pi (Plex, Nextcloud, MariaDB).
package cola

import (
	"context"
	"database/sql"
	"log/slog"
	"sync"
	"time"
)

// Cola gestiona la generación de miniaturas en segundo plano.
type Cola struct {
	bd             *sql.DB
	registro       *slog.Logger
	rutaMiniaturas string
	trabajadores   int

	despertar chan struct{} // aviso de «hay trabajo nuevo»
	ahora     func() time.Time
}

// VentanaPausa es un tramo horario (hora local) en el que la cola se queda quieta.
type VentanaPausa struct {
	DesdeH, DesdeM int
	HastaH, HastaM int
}

// ventanasDelicadas: copia diaria de ClicGest (04:20–05:40) y copia de fotos (06:00–06:15).
// Un margen generoso para no pisarlas. Fuera de estos tramos, la cola trabaja (a baja prioridad).
var ventanasDelicadas = []VentanaPausa{
	{4, 20, 5, 40},
	{6, 0, 6, 15},
}

// Nueva crea la cola.
func Nueva(bd *sql.DB, rutaMiniaturas string, trabajadores int, registro *slog.Logger) *Cola {
	if trabajadores < 1 {
		trabajadores = 1
	}
	return &Cola{
		bd:             bd,
		registro:       registro,
		rutaMiniaturas: rutaMiniaturas,
		trabajadores:   trabajadores,
		despertar:      make(chan struct{}, 1),
		ahora:          time.Now,
	}
}

// Despertar avisa a la cola de que hay trabajo nuevo (no bloquea).
func (c *Cola) Despertar() {
	select {
	case c.despertar <- struct{}{}:
	default:
	}
}

// Arrancar pone en marcha los trabajadores hasta que se cancele el contexto.
// Antes, devuelve a 'pendiente' los trabajos que quedaron 'haciendo' en un apagado anterior.
func (c *Cola) Arrancar(ctx context.Context) {
	if _, err := c.bd.ExecContext(ctx,
		`UPDATE trabajos_miniaturas SET estado='pendiente' WHERE estado='haciendo'`); err != nil {
		c.registro.Error("no se pudieron recuperar trabajos a medias", "error", err)
	}
	var wg sync.WaitGroup
	for i := 0; i < c.trabajadores; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			c.trabajar(ctx, n)
		}(i + 1)
	}
	go func() {
		wg.Wait()
		c.registro.Info("cola de miniaturas detenida")
	}()
}

// trabajar es el bucle de un trabajador.
func (c *Cola) trabajar(ctx context.Context, n int) {
	for {
		if ctx.Err() != nil {
			return
		}
		// Si estamos en una ventana delicada, esperar a que pase (revisando de minuto en minuto).
		if c.enPausa(c.ahora()) {
			if !c.dormir(ctx, time.Minute) {
				return
			}
			continue
		}

		trabajo, foto, hay := c.siguienteTrabajo(ctx)
		if !hay {
			// No hay miniaturas que hacer: aprovechar para rellenar huellas perceptuales
			// pendientes (fotos anteriores a esta versión). Si tampoco hay, esperar aviso o
			// un sondeo de respaldo (15 s). Todo sigue respetando las ventanas delicadas.
			if c.unaHuellaPendiente(ctx) {
				if !c.dormir(ctx, 150*time.Millisecond) {
					return
				}
				continue
			}
			select {
			case <-ctx.Done():
				return
			case <-c.despertar:
			case <-time.After(15 * time.Second):
			}
			continue
		}

		err := c.generarMiniaturas(ctx, foto.tipo, foto.hash, foto.ruta)
		c.terminarTrabajo(ctx, trabajo, foto.id, err)
		if err != nil {
			c.registro.Warn("miniatura con error", "foto", foto.id, "error", err)
		} else {
			// Miniatura lista: calcular su huella perceptual (barata, a partir de la miniatura
			// grande ya hecha). Sirve para detectar fotos PARECIDAS. Sin IA.
			c.calcularHuella(ctx, foto.id, foto.tipo, foto.hash)
		}

		// Pequeña pausa entre trabajos para no saturar (buena vecindad).
		if !c.dormir(ctx, 150*time.Millisecond) {
			return
		}
	}
}

type datosFoto struct {
	id   int64
	tipo string
	hash string
	ruta string
}

// siguienteTrabajo coge un trabajo pendiente y lo marca 'haciendo' de forma atómica.
func (c *Cola) siguienteTrabajo(ctx context.Context) (trabajoID int64, foto datosFoto, hay bool) {
	var fid int64
	err := c.bd.QueryRowContext(ctx,
		`SELECT id, foto_id FROM trabajos_miniaturas WHERE estado='pendiente' ORDER BY id LIMIT 1`).
		Scan(&trabajoID, &fid)
	if err != nil {
		return 0, datosFoto{}, false
	}
	res, err := c.bd.ExecContext(ctx,
		`UPDATE trabajos_miniaturas SET estado='haciendo', actualizado=strftime('%Y-%m-%dT%H:%M:%SZ','now')
		  WHERE id=? AND estado='pendiente'`, trabajoID)
	if err != nil {
		return 0, datosFoto{}, false
	}
	if af, _ := res.RowsAffected(); af != 1 {
		return 0, datosFoto{}, false // otro trabajador se adelantó
	}
	foto.id = fid
	err = c.bd.QueryRowContext(ctx,
		`SELECT tipo, hash, ruta FROM fotos WHERE id=?`, fid).Scan(&foto.tipo, &foto.hash, &foto.ruta)
	if err != nil {
		c.terminarTrabajo(ctx, trabajoID, fid, err)
		return 0, datosFoto{}, false
	}
	return trabajoID, foto, true
}

// terminarTrabajo anota el resultado del trabajo y actualiza el estado de la foto.
func (c *Cola) terminarTrabajo(ctx context.Context, trabajoID, fotoID int64, errGen error) {
	if errGen == nil {
		_, _ = c.bd.ExecContext(ctx,
			`UPDATE trabajos_miniaturas SET estado='hecho', error='',
			    actualizado=strftime('%Y-%m-%dT%H:%M:%SZ','now') WHERE id=?`, trabajoID)
		_, _ = c.bd.ExecContext(ctx, `UPDATE fotos SET mini_estado='hecha' WHERE id=?`, fotoID)
		return
	}
	_, _ = c.bd.ExecContext(ctx,
		`UPDATE trabajos_miniaturas SET estado='error', intentos=intentos+1, error=?,
		    actualizado=strftime('%Y-%m-%dT%H:%M:%SZ','now') WHERE id=?`,
		recortar(errGen.Error(), 400), trabajoID)
	_, _ = c.bd.ExecContext(ctx, `UPDATE fotos SET mini_estado='error' WHERE id=?`, fotoID)
}

// ReintentarErrores vuelve a poner como pendientes los trabajos con error (para reintentar).
func (c *Cola) ReintentarErrores(ctx context.Context) (int, error) {
	res, err := c.bd.ExecContext(ctx,
		`UPDATE trabajos_miniaturas SET estado='pendiente' WHERE estado='error'`)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	c.Despertar()
	return int(n), nil
}

// Pendientes cuenta los trabajos aún por hacer (pendiente + haciendo). Para /salud y vigilancia.
func (c *Cola) Pendientes(ctx context.Context) int {
	var n int
	_ = c.bd.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM trabajos_miniaturas WHERE estado IN ('pendiente','haciendo')`).Scan(&n)
	return n
}

// enPausa indica si la hora dada cae dentro de alguna ventana delicada.
func (c *Cola) enPausa(t time.Time) bool {
	min := t.Hour()*60 + t.Minute()
	for _, v := range ventanasDelicadas {
		desde := v.DesdeH*60 + v.DesdeM
		hasta := v.HastaH*60 + v.HastaM
		if min >= desde && min < hasta {
			return true
		}
	}
	return false
}

// dormir espera d o hasta que se cancele el contexto. Devuelve false si se canceló.
func (c *Cola) dormir(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Paquete basedatos: apertura de SQLite (sin cgo, con modernc.org/sqlite) y
// sistema de migraciones sencillo y reanudable.
package basedatos

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"hispanube/migraciones"

	_ "modernc.org/sqlite" // controlador SQLite en Go puro (portable, sin dependencias de C)
)

// BD envuelve *sql.DB por si en el futuro añadimos ayudantes propios.
type BD = sql.DB

// Abrir abre (o crea) el fichero SQLite en modo WAL, con claves foráneas activas y
// un tiempo de espera para no fallar ante bloqueos breves. Crea la carpeta si falta.
func Abrir(ruta string) (*BD, error) {
	if err := os.MkdirAll(filepath.Dir(ruta), 0o750); err != nil {
		return nil, fmt.Errorf("crear carpeta de datos: %w", err)
	}

	// Parámetros del controlador: WAL (lecturas y escrituras concurrentes), espera ante
	// bloqueos (5 s) y claves foráneas. Todo vía DSN para que valga desde el primer arranque.
	dsn := ruta + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)&_pragma=synchronous(NORMAL)"

	bd, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("abrir SQLite: %w", err)
	}
	// SQLite escribe mejor con una sola conexión de escritura; evitamos sorpresas de concurrencia.
	bd.SetMaxOpenConns(1)
	bd.SetConnMaxLifetime(time.Hour)

	ctx, cancelar := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelar()
	if err := bd.PingContext(ctx); err != nil {
		bd.Close()
		return nil, fmt.Errorf("comprobar SQLite: %w", err)
	}
	return bd, nil
}

// Migrar aplica, en orden, las migraciones empotradas que aún no estén registradas.
// Es idempotente y reanudable: cada migración corre dentro de su propia transacción
// y se anota en la tabla «migraciones» solo si tuvo éxito.
func Migrar(ctx context.Context, bd *BD, registro *slog.Logger) error {
	if _, err := bd.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS migraciones (
			version  INTEGER PRIMARY KEY,
			nombre   TEXT NOT NULL,
			aplicada TEXT NOT NULL
		)`); err != nil {
		return fmt.Errorf("crear tabla de control de migraciones: %w", err)
	}

	aplicadas, err := versionesAplicadas(ctx, bd)
	if err != nil {
		return err
	}

	pendientes, err := leerMigraciones()
	if err != nil {
		return err
	}

	for _, m := range pendientes {
		if aplicadas[m.version] {
			continue
		}
		if err := aplicarUna(ctx, bd, m); err != nil {
			return fmt.Errorf("migración %04d (%s): %w", m.version, m.nombre, err)
		}
		registro.Info("migración aplicada", "version", m.version, "nombre", m.nombre)
	}
	return nil
}

type migracion struct {
	version int
	nombre  string
	sql     string
}

func versionesAplicadas(ctx context.Context, bd *BD) (map[int]bool, error) {
	filas, err := bd.QueryContext(ctx, `SELECT version FROM migraciones`)
	if err != nil {
		return nil, fmt.Errorf("leer migraciones aplicadas: %w", err)
	}
	defer filas.Close()
	res := make(map[int]bool)
	for filas.Next() {
		var v int
		if err := filas.Scan(&v); err != nil {
			return nil, err
		}
		res[v] = true
	}
	return res, filas.Err()
}

// leerMigraciones carga los ficheros NNNN_*.sql empotrados, ordenados por número.
func leerMigraciones() ([]migracion, error) {
	entradas, err := fs.ReadDir(migraciones.Archivos, ".")
	if err != nil {
		return nil, fmt.Errorf("listar migraciones: %w", err)
	}
	var ms []migracion
	for _, e := range entradas {
		nombre := e.Name()
		if e.IsDir() || !strings.HasSuffix(nombre, ".sql") {
			continue
		}
		numStr, _, _ := strings.Cut(nombre, "_")
		num, err := strconv.Atoi(numStr)
		if err != nil {
			return nil, fmt.Errorf("nombre de migración sin número al principio: %q", nombre)
		}
		contenido, err := fs.ReadFile(migraciones.Archivos, nombre)
		if err != nil {
			return nil, err
		}
		ms = append(ms, migracion{version: num, nombre: nombre, sql: string(contenido)})
	}
	sort.Slice(ms, func(i, j int) bool { return ms[i].version < ms[j].version })
	return ms, nil
}

func aplicarUna(ctx context.Context, bd *BD, m migracion) error {
	tx, err := bd.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint — si ya hubo Commit, es un no-op

	if _, err := tx.ExecContext(ctx, m.sql); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO migraciones (version, nombre, aplicada) VALUES (?, ?, ?)`,
		m.version, m.nombre, time.Now().UTC().Format(time.RFC3339)); err != nil {
		return err
	}
	return tx.Commit()
}

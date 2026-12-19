// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Segundo factor (2FA/TOTP) a nivel de base de datos: guardar/leer el secreto CIFRADO, activar y
// desactivar, el anti-reuso (último paso aceptado) y los códigos de recuperación (de un solo uso,
// guardados solo como hash). La parte de cripto (TOTP, cifrado) vive en el paquete totp.
package usuarios

import (
	"context"
	"database/sql"
	"errors"
)

// Datos2FA devuelve el secreto CIFRADO, si está activo y el último paso aceptado (anti-reuso).
func Datos2FA(ctx context.Context, bd *sql.DB, id int64) (secretoCifrado string, activo bool, ultimoPaso int64, err error) {
	var act int
	err = bd.QueryRowContext(ctx,
		`SELECT totp_secreto, totp_activo, totp_ultimo_paso FROM usuarios WHERE id = ?`, id).
		Scan(&secretoCifrado, &act, &ultimoPaso)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, 0, errors.New("usuario no encontrado")
	}
	return secretoCifrado, act != 0, ultimoPaso, err
}

// GuardarSecreto2FA guarda un secreto nuevo (cifrado) y lo deja PENDIENTE de confirmar (activo=0).
func GuardarSecreto2FA(ctx context.Context, bd *sql.DB, id int64, secretoCifrado string) error {
	_, err := bd.ExecContext(ctx,
		`UPDATE usuarios SET totp_secreto = ?, totp_activo = 0, totp_ultimo_paso = 0 WHERE id = ?`,
		secretoCifrado, id)
	return err
}

// Activar2FA marca el segundo factor como activo (tras confirmar un código correcto).
func Activar2FA(ctx context.Context, bd *sql.DB, id int64) error {
	_, err := bd.ExecContext(ctx, `UPDATE usuarios SET totp_activo = 1 WHERE id = ?`, id)
	return err
}

// Desactivar2FA apaga el segundo factor y borra el secreto y los códigos de recuperación.
func Desactivar2FA(ctx context.Context, bd *sql.DB, id int64) error {
	if _, err := bd.ExecContext(ctx,
		`UPDATE usuarios SET totp_secreto = '', totp_activo = 0, totp_ultimo_paso = 0 WHERE id = ?`, id); err != nil {
		return err
	}
	_, err := bd.ExecContext(ctx, `DELETE FROM codigos_recuperacion WHERE usuario_id = ?`, id)
	return err
}

// FijarUltimoPaso2FA guarda el último paso de 30 s aceptado (para que no se pueda reutilizar).
func FijarUltimoPaso2FA(ctx context.Context, bd *sql.DB, id, paso int64) error {
	_, err := bd.ExecContext(ctx,
		`UPDATE usuarios SET totp_ultimo_paso = ? WHERE id = ? AND ? > totp_ultimo_paso`, paso, id, paso)
	return err
}

// --- Códigos de recuperación -----------------------------------------------------------------

// GuardarCodigosRecuperacion sustituye los códigos de recuperación del usuario por estos (se
// reciben YA en forma de hash; nunca en claro).
func GuardarCodigosRecuperacion(ctx context.Context, bd *sql.DB, id int64, hashes []string) error {
	tx, err := bd.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM codigos_recuperacion WHERE usuario_id = ?`, id); err != nil {
		return err
	}
	for _, h := range hashes {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO codigos_recuperacion (usuario_id, hash) VALUES (?, ?)`, id, h); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ContarCodigosRecuperacion dice cuántos códigos SIN usar le quedan al usuario.
func ContarCodigosRecuperacion(ctx context.Context, bd *sql.DB, id int64) int {
	var n int
	_ = bd.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM codigos_recuperacion WHERE usuario_id = ? AND usado = 0`, id).Scan(&n)
	return n
}

// ConsumirCodigoRecuperacion comprueba un código contra los hashes sin usar del usuario (en tiempo
// razonable) y, si acierta, lo marca como usado (un solo uso). «verificar» compara un hash con el
// código tecleado (se pasa VerificarContrasena desde fuera para no acoplar).
func ConsumirCodigoRecuperacion(ctx context.Context, bd *sql.DB, id int64, codigo string,
	verificar func(hash, codigo string) bool) (bool, error) {

	filas, err := bd.QueryContext(ctx,
		`SELECT id, hash FROM codigos_recuperacion WHERE usuario_id = ? AND usado = 0`, id)
	if err != nil {
		return false, err
	}
	type cr struct {
		id   int64
		hash string
	}
	var lista []cr
	for filas.Next() {
		var x cr
		if err := filas.Scan(&x.id, &x.hash); err != nil {
			filas.Close()
			return false, err
		}
		lista = append(lista, x)
	}
	filas.Close()
	for _, x := range lista {
		if verificar(x.hash, codigo) {
			_, _ = bd.ExecContext(ctx, `UPDATE codigos_recuperacion SET usado = 1 WHERE id = ?`, x.id)
			return true, nil
		}
	}
	return false, nil
}

// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Paquete usuarios: alta de usuarios y hash de contraseñas con argon2id.
// Las contraseñas nunca se guardan ni se registran en claro.
package usuarios

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

// Parámetros argon2id. Equilibrados para una Raspberry Pi: seguros sin ahogar la máquina.
const (
	argonTiempo  = 3         // número de pasadas
	argonMemoria = 64 * 1024 // 64 MiB
	argonHilos   = 2         // uso moderado de CPU (la Pi comparte con Plex/Nextcloud)
	argonLargo   = 32        // bytes de hash
	salLargo     = 16        // bytes de sal
)

// Usuario representa una fila de la tabla usuarios.
type Usuario struct {
	ID         int64
	Usuario    string
	Nombre     string
	Hash       string
	EsAdmin    bool
	Habilitado bool
	CuotaMB    int  // cuota de espacio del usuario en MB; 0 = usar el valor por defecto del servidor
	TotpActivo bool // segundo factor (TOTP) activado
	Creado     string
}

// HashContrasena devuelve el hash argon2id en formato PHC, p. ej.:
//
//	$argon2id$v=19$m=65536,t=3,p=2$<sal b64>$<hash b64>
func HashContrasena(contrasena string) (string, error) {
	sal := make([]byte, salLargo)
	if _, err := rand.Read(sal); err != nil {
		return "", fmt.Errorf("generar sal: %w", err)
	}
	hash := argon2.IDKey([]byte(contrasena), sal, argonTiempo, argonMemoria, argonHilos, argonLargo)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argonMemoria, argonTiempo, argonHilos,
		base64.RawStdEncoding.EncodeToString(sal),
		base64.RawStdEncoding.EncodeToString(hash),
	), nil
}

// VerificarContrasena comprueba una contraseña contra un hash PHC en tiempo constante.
func VerificarContrasena(hashPHC, contrasena string) (bool, error) {
	partes := strings.Split(hashPHC, "$")
	// ["", "argon2id", "v=19", "m=..,t=..,p=..", sal, hash]
	if len(partes) != 6 || partes[1] != "argon2id" {
		return false, errors.New("formato de hash no reconocido")
	}
	var version int
	if _, err := fmt.Sscanf(partes[2], "v=%d", &version); err != nil {
		return false, fmt.Errorf("versión de argon2: %w", err)
	}
	var mem uint32
	var tiempo uint32
	var hilos uint8
	if _, err := fmt.Sscanf(partes[3], "m=%d,t=%d,p=%d", &mem, &tiempo, &hilos); err != nil {
		return false, fmt.Errorf("parámetros de argon2: %w", err)
	}
	sal, err := base64.RawStdEncoding.DecodeString(partes[4])
	if err != nil {
		return false, fmt.Errorf("sal: %w", err)
	}
	esperado, err := base64.RawStdEncoding.DecodeString(partes[5])
	if err != nil {
		return false, fmt.Errorf("hash: %w", err)
	}
	calculado := argon2.IDKey([]byte(contrasena), sal, tiempo, mem, hilos, uint32(len(esperado)))
	return subtle.ConstantTimeCompare(esperado, calculado) == 1, nil
}

// hashRelleno es un hash argon2id válido de una contraseña imposible. Se usa para que, cuando
// el usuario NO existe, el login tarde lo mismo que cuando existe (tiempo constante): así no se
// puede deducir qué nombres de acceso existen midiendo el tiempo de respuesta.
var hashRelleno string

func init() {
	h, err := HashContrasena("__relleno_tiempo_constante__")
	if err == nil {
		hashRelleno = h
	}
}

// HashRelleno devuelve un hash contra el que verificar cuando el usuario no existe.
func HashRelleno() string { return hashRelleno }

// Crear da de alta un usuario con la contraseña ya convertida a hash argon2id.
func Crear(ctx context.Context, bd *sql.DB, usuario, nombre, contrasena string, esAdmin bool) error {
	usuario = strings.TrimSpace(usuario)
	if usuario == "" {
		return errors.New("el nombre de acceso no puede estar vacío")
	}
	hash, err := HashContrasena(contrasena)
	if err != nil {
		return err
	}
	admin := 0
	if esAdmin {
		admin = 1
	}
	_, err = bd.ExecContext(ctx,
		`INSERT INTO usuarios (usuario, nombre, hash_contrasena, es_admin) VALUES (?, ?, ?, ?)`,
		usuario, nombre, hash, admin)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return fmt.Errorf("ya existe un usuario con el nombre de acceso %q", usuario)
		}
		return fmt.Errorf("insertar usuario: %w", err)
	}
	return nil
}

// ObtenerPorUsuario busca un usuario por su nombre de acceso. Devuelve (nil, nil) si no existe.
func ObtenerPorUsuario(ctx context.Context, bd *sql.DB, usuario string) (*Usuario, error) {
	return escanearUno(bd.QueryRowContext(ctx,
		`SELECT id, usuario, nombre, hash_contrasena, es_admin, habilitado, cuota_mb, totp_activo, creado
		   FROM usuarios WHERE usuario = ?`, strings.TrimSpace(usuario)))
}

// ObtenerPorID busca un usuario por su id. Devuelve (nil, nil) si no existe.
func ObtenerPorID(ctx context.Context, bd *sql.DB, id int64) (*Usuario, error) {
	return escanearUno(bd.QueryRowContext(ctx,
		`SELECT id, usuario, nombre, hash_contrasena, es_admin, habilitado, cuota_mb, totp_activo, creado
		   FROM usuarios WHERE id = ?`, id))
}

// Existe indica si ya hay un usuario con ese nombre de acceso.
func Existe(ctx context.Context, bd *sql.DB, usuario string) (bool, error) {
	u, err := ObtenerPorUsuario(ctx, bd, usuario)
	return u != nil, err
}

// Listar devuelve todos los usuarios (para el panel de administración), orden alfabético.
func Listar(ctx context.Context, bd *sql.DB) ([]Usuario, error) {
	filas, err := bd.QueryContext(ctx,
		`SELECT id, usuario, nombre, hash_contrasena, es_admin, habilitado, cuota_mb, totp_activo, creado
		   FROM usuarios ORDER BY usuario COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer filas.Close()
	var out []Usuario
	for filas.Next() {
		var u Usuario
		var admin, hab, totp int
		if err := filas.Scan(&u.ID, &u.Usuario, &u.Nombre, &u.Hash, &admin, &hab, &u.CuotaMB, &totp, &u.Creado); err != nil {
			return nil, err
		}
		u.EsAdmin = admin != 0
		u.Habilitado = hab != 0
		u.TotpActivo = totp != 0
		out = append(out, u)
	}
	return out, filas.Err()
}

// ContarFotos dice cuántas fotos tiene un usuario (para avisar antes de eliminar la cuenta).
func ContarFotos(ctx context.Context, bd *sql.DB, id int64) (int, error) {
	var n int
	err := bd.QueryRowContext(ctx, `SELECT COUNT(*) FROM fotos WHERE usuario_id = ?`, id).Scan(&n)
	return n, err
}

// ContarAdmins dice cuántos administradores habilitados hay (para no quedarse sin ninguno).
func ContarAdmins(ctx context.Context, bd *sql.DB) (int, error) {
	var n int
	err := bd.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM usuarios WHERE es_admin = 1 AND habilitado = 1`).Scan(&n)
	return n, err
}

// EstablecerAdmin marca o desmarca a un usuario como administrador.
func EstablecerAdmin(ctx context.Context, bd *sql.DB, id int64, admin bool) error {
	v := 0
	if admin {
		v = 1
	}
	_, err := bd.ExecContext(ctx, `UPDATE usuarios SET es_admin = ? WHERE id = ?`, v, id)
	return err
}

// EstablecerHabilitado habilita o deshabilita una cuenta. Al DESHABILITAR, además, echa al
// usuario de todas partes: borra sus sesiones web y revoca sus fichas de app (tokens_app), para
// que deshabilitar la cuenta le corte el paso AL INSTANTE (antes seguía dentro con la sesión o el
// token ya abiertos). La caché de autenticación DAV, al vivir en memoria del servidor, la vacía
// quien llama (el handler), ver N-1.
func EstablecerHabilitado(ctx context.Context, bd *sql.DB, id int64, habilitado bool) error {
	v := 0
	if habilitado {
		v = 1
	}
	if _, err := bd.ExecContext(ctx, `UPDATE usuarios SET habilitado = ? WHERE id = ?`, v, id); err != nil {
		return err
	}
	if !habilitado {
		return cerrarAccesos(ctx, bd, id, false)
	}
	return nil
}

// cerrarAccesos echa a un usuario de todas partes a nivel de base de datos: borra sus sesiones web
// y revoca sus fichas de app. Si revocarAppPass es true, revoca también sus contraseñas de
// aplicación (CardDAV/CalDAV). No toca la caché DAV en memoria (de eso se encarga el servidor).
func cerrarAccesos(ctx context.Context, bd *sql.DB, id int64, revocarAppPass bool) error {
	if _, err := bd.ExecContext(ctx, `DELETE FROM sesiones WHERE usuario_id = ?`, id); err != nil {
		return err
	}
	if _, err := bd.ExecContext(ctx,
		`UPDATE tokens_app SET revocado = 1 WHERE usuario_id = ? AND revocado = 0`, id); err != nil {
		return err
	}
	if revocarAppPass {
		if _, err := bd.ExecContext(ctx,
			`UPDATE contrasenas_app SET revocada = 1 WHERE usuario_id = ? AND revocada = 0`, id); err != nil {
			return err
		}
	}
	return nil
}

// EstablecerNombre cambia el «nombre a mostrar» de una cuenta (el que se ve en la barra y en los
// saludos). No toca el nombre de acceso ni nada de la seguridad. Un nombre vacío no se guarda.
func EstablecerNombre(ctx context.Context, bd *sql.DB, id int64, nombre string) error {
	nombre = strings.TrimSpace(nombre)
	if nombre == "" {
		return errors.New("el nombre a mostrar no puede estar vacío")
	}
	_, err := bd.ExecContext(ctx, `UPDATE usuarios SET nombre = ? WHERE id = ?`, nombre, id)
	return err
}

// EstablecerCuota fija la cuota de espacio del usuario en MB (0 = usar el valor por defecto).
func EstablecerCuota(ctx context.Context, bd *sql.DB, id int64, cuotaMB int) error {
	if cuotaMB < 0 {
		cuotaMB = 0
	}
	_, err := bd.ExecContext(ctx, `UPDATE usuarios SET cuota_mb = ? WHERE id = ?`, cuotaMB, id)
	return err
}

// RestablecerContrasena cambia la contraseña de un usuario (ya validada por la política). Cambiar
// la contraseña CIERRA todo lo que colgaba de la vieja: borra las sesiones web, revoca las fichas
// de app y revoca las contraseñas de aplicación. Así, si alguien tenía una sesión o un token
// robado, cambiar la contraseña se lo corta de verdad (antes no cortaba nada). La caché DAV en
// memoria la vacía el handler (ver N-2).
func RestablecerContrasena(ctx context.Context, bd *sql.DB, id int64, nueva string) error {
	hash, err := HashContrasena(nueva)
	if err != nil {
		return err
	}
	if _, err = bd.ExecContext(ctx, `UPDATE usuarios SET hash_contrasena = ? WHERE id = ?`, hash, id); err != nil {
		return err
	}
	return cerrarAccesos(ctx, bd, id, true)
}

// Eliminar borra la cuenta y, por las claves foráneas en cascada, sus filas de fotos, sesiones,
// tokens de app y pertenencias a grupos. OJO: NO borra los ficheros originales del disco (los
// archivos de sus fotos quedan guardados); borrarlos del disco, si se quisiera, es un paso aparte.
func Eliminar(ctx context.Context, bd *sql.DB, id int64) error {
	_, err := bd.ExecContext(ctx, `DELETE FROM usuarios WHERE id = ?`, id)
	return err
}

func escanearUno(fila *sql.Row) (*Usuario, error) {
	var u Usuario
	var admin, hab, totp int
	err := fila.Scan(&u.ID, &u.Usuario, &u.Nombre, &u.Hash, &admin, &hab, &u.CuotaMB, &totp, &u.Creado)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	u.EsAdmin = admin != 0
	u.Habilitado = hab != 0
	u.TotpActivo = totp != 0
	return &u, nil
}

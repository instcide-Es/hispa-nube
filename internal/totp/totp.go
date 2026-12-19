// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Paquete totp: segundo factor TOTP (RFC 6238) hecho a mano con la biblioteca estándar
// (HMAC-SHA1, 6 cifras, paso de 30 s), más el cifrado del secreto en reposo (AES-GCM) con una
// clave LOCAL que vive en un fichero de la carpeta de datos (nunca en el repositorio ni en claro).
//
// Seguridad:
//   - El secreto del usuario se guarda CIFRADO en la base; la clave de cifrado está en un fichero
//     aparte (0600). Quien robe solo la base no puede sacar los secretos.
//   - Ventana de tiempo de ±1 paso (tolera relojes un poco desfasados) y ANTI-REUSO: quien verifica
//     guarda el último «paso» aceptado y rechaza códigos de ese paso o anteriores (no se puede
//     reutilizar un código ya usado dentro de su ventana).
package totp

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"
)

const (
	Digitos = 6
	PasoSeg = 30
)

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// GenerarSecreto crea un secreto nuevo (160 bits) en base32 (lo que piden las apps de códigos).
func GenerarSecreto() (string, error) {
	b := make([]byte, 20)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return b32.EncodeToString(b), nil
}

// URLOtpauth construye la URL otpauth:// para el QR (emisor y cuenta solo para que se vea bonito
// en la app del móvil; no llevan datos sensibles de la máquina).
func URLOtpauth(emisor, cuenta, secreto string) string {
	etiqueta := url.PathEscape(emisor + ":" + cuenta)
	v := url.Values{}
	v.Set("secret", secreto)
	v.Set("issuer", emisor)
	v.Set("algorithm", "SHA1")
	v.Set("digits", fmt.Sprintf("%d", Digitos))
	v.Set("period", fmt.Sprintf("%d", PasoSeg))
	return "otpauth://totp/" + etiqueta + "?" + v.Encode()
}

// codigoEnPaso calcula el código TOTP de un paso concreto.
func codigoEnPaso(secreto string, paso int64) (string, error) {
	clave, err := b32.DecodeString(strings.ToUpper(strings.TrimSpace(secreto)))
	if err != nil {
		return "", fmt.Errorf("secreto no válido: %w", err)
	}
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], uint64(paso))
	mac := hmac.New(sha1.New, clave)
	mac.Write(buf[:])
	suma := mac.Sum(nil)
	desp := suma[len(suma)-1] & 0x0f
	valor := (uint32(suma[desp]&0x7f) << 24) | (uint32(suma[desp+1]) << 16) |
		(uint32(suma[desp+2]) << 8) | uint32(suma[desp+3])
	mod := uint32(1)
	for i := 0; i < Digitos; i++ {
		mod *= 10
	}
	return fmt.Sprintf("%0*d", Digitos, valor%mod), nil
}

// CodigoActual devuelve el código TOTP del instante dado (útil para pruebas y herramientas).
func CodigoActual(secreto string, ahora time.Time) (string, error) {
	return codigoEnPaso(secreto, ahora.Unix()/PasoSeg)
}

// Verificar comprueba un código contra el secreto en una ventana de ±1 paso. Devuelve el paso en
// el que encajó (para el anti-reuso). ultimoPaso es el último paso ya aceptado: un código de ese
// paso o anterior se RECHAZA (no se puede reutilizar). Devuelve (0, false) si no vale.
func Verificar(secreto, codigo string, ahora time.Time, ultimoPaso int64) (int64, bool) {
	codigo = strings.TrimSpace(codigo)
	if len(codigo) != Digitos {
		return 0, false
	}
	pasoActual := ahora.Unix() / PasoSeg
	for d := int64(-1); d <= 1; d++ {
		paso := pasoActual + d
		if paso <= ultimoPaso {
			continue // anti-reuso: ya se usó un código de este paso o posterior
		}
		esperado, err := codigoEnPaso(secreto, paso)
		if err != nil {
			return 0, false
		}
		if subtle.ConstantTimeCompare([]byte(esperado), []byte(codigo)) == 1 {
			return paso, true
		}
	}
	return 0, false
}

// --- Cifrado del secreto en reposo (AES-GCM) -------------------------------------------------

// CargarClave lee la clave de cifrado de un fichero (32 bytes). Si no existe, la crea con bytes
// aleatorios y permisos 0600. Así el secreto del 2FA nunca se guarda descifrable solo con la base.
func CargarClave(ruta string) ([]byte, error) {
	b, err := os.ReadFile(ruta)
	if err == nil {
		if len(b) < 32 {
			return nil, errors.New("la clave de cifrado del 2FA es demasiado corta")
		}
		return b[:32], nil
	}
	if !os.IsNotExist(err) {
		return nil, err
	}
	clave := make([]byte, 32)
	if _, err := rand.Read(clave); err != nil {
		return nil, err
	}
	if err := os.WriteFile(ruta, clave, 0o600); err != nil {
		return nil, err
	}
	return clave, nil
}

// Cifrar devuelve el texto cifrado (base64) de un secreto con AES-256-GCM.
func Cifrar(clave []byte, textoPlano string) (string, error) {
	bloque, err := aes.NewCipher(clave)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(bloque)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	cifrado := gcm.Seal(nonce, nonce, []byte(textoPlano), nil)
	return base64.RawStdEncoding.EncodeToString(cifrado), nil
}

// Descifrar deshace lo de Cifrar.
func Descifrar(clave []byte, cifradoB64 string) (string, error) {
	datos, err := base64.RawStdEncoding.DecodeString(cifradoB64)
	if err != nil {
		return "", err
	}
	bloque, err := aes.NewCipher(clave)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(bloque)
	if err != nil {
		return "", err
	}
	if len(datos) < gcm.NonceSize() {
		return "", errors.New("secreto cifrado corrupto")
	}
	nonce, cuerpo := datos[:gcm.NonceSize()], datos[gcm.NonceSize():]
	plano, err := gcm.Open(nil, nonce, cuerpo, nil)
	if err != nil {
		return "", err
	}
	return string(plano), nil
}

// --- Códigos de recuperación -----------------------------------------------------------------

// GenerarCodigosRecuperacion crea n códigos legibles (grupos de letras/números, sin caracteres
// confusos). El que los guarda debe guardar solo su HASH (nunca en claro).
func GenerarCodigosRecuperacion(n int) ([]string, error) {
	const alfabeto = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789" // sin I, O, 0, 1
	codigos := make([]string, 0, n)
	for i := 0; i < n; i++ {
		b := make([]byte, 10)
		if _, err := rand.Read(b); err != nil {
			return nil, err
		}
		var sb strings.Builder
		for j, x := range b {
			if j == 5 {
				sb.WriteByte('-')
			}
			sb.WriteByte(alfabeto[int(x)%len(alfabeto)])
		}
		codigos = append(codigos, sb.String())
	}
	return codigos, nil
}

// NormalizarCodigo deja un código de recuperación en forma canónica para comparar (mayúsculas,
// sin espacios ni guiones).
func NormalizarCodigo(c string) string {
	c = strings.ToUpper(strings.TrimSpace(c))
	c = strings.ReplaceAll(c, "-", "")
	c = strings.ReplaceAll(c, " ", "")
	return c
}

package totp

import (
	"testing"
	"time"
)

func TestTOTPRoundtripYAntirreuso(t *testing.T) {
	sec, err := GenerarSecreto()
	if err != nil {
		t.Fatal(err)
	}
	ahora := time.Unix(1765000000, 0)
	paso := ahora.Unix() / PasoSeg
	codigo, err := codigoEnPaso(sec, paso)
	if err != nil {
		t.Fatal(err)
	}
	// Código correcto, sin último paso: debe valer.
	p, ok := Verificar(sec, codigo, ahora, 0)
	if !ok || p != paso {
		t.Fatalf("código correcto rechazado: ok=%v p=%d paso=%d", ok, p, paso)
	}
	// Anti-reuso: con ultimoPaso = p, el mismo código ya NO debe valer.
	if _, ok := Verificar(sec, codigo, ahora, p); ok {
		t.Fatal("anti-reuso falló: se aceptó un código ya usado")
	}
	// Código incorrecto.
	if _, ok := Verificar(sec, "000000", ahora, 0); ok && codigo != "000000" {
		t.Fatal("se aceptó un código incorrecto")
	}
	// Ventana: el código del paso anterior también debe valer (tolerancia de reloj).
	codigoAnt, _ := codigoEnPaso(sec, paso-1)
	if _, ok := Verificar(sec, codigoAnt, ahora, 0); !ok && codigoAnt != codigo {
		t.Fatal("no se aceptó el código del paso anterior (ventana -1)")
	}
}

func TestCifrarDescifrar(t *testing.T) {
	clave := make([]byte, 32)
	for i := range clave {
		clave[i] = byte(i)
	}
	secreto := "JBSWY3DPEHPK3PXP"
	c, err := Cifrar(clave, secreto)
	if err != nil {
		t.Fatal(err)
	}
	if c == secreto {
		t.Fatal("el cifrado no cambió nada")
	}
	d, err := Descifrar(clave, c)
	if err != nil {
		t.Fatal(err)
	}
	if d != secreto {
		t.Fatalf("descifrado distinto: %q != %q", d, secreto)
	}
}

func TestRecuperacion(t *testing.T) {
	cs, err := GenerarCodigosRecuperacion(10)
	if err != nil || len(cs) != 10 {
		t.Fatalf("códigos: %v %d", err, len(cs))
	}
	if NormalizarCodigo(" ab-cd 12 ") != "ABCD12" {
		t.Fatalf("normalizar mal: %q", NormalizarCodigo(" ab-cd 12 "))
	}
}

// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Paquete huella: HUELLA PERCEPTUAL de una imagen (dHash de 64 bits). Sirve para detectar fotos
// PARECIDAS (la misma foto reeditada, recortada o reenviada por WhatsApp), NO para reconocer qué
// sale en ellas. Es un cálculo barato, en Go puro (sin IA, sin redes neuronales, sin dependencias):
//
//  1. se achica la imagen a 9x8 en escala de grises,
//  2. por cada fila se compara cada píxel con el de su derecha (8 comparaciones x 8 filas = 64 bits),
//  3. el resultado es un número de 64 bits que se guarda como 16 caracteres hexadecimales.
//
// Dos fotos parecidas tienen huellas que se diferencian en MUY POCOS bits (distancia de Hamming
// pequeña). La huella se calcula a partir de la miniatura GRANDE ya hecha (no del original), así
// que es muy rápida y encaja en la cola «domada».
package huella

import (
	"fmt"
	"image"
	_ "image/gif" // por si alguna miniatura fuese gif
	"image/jpeg"  // las miniaturas se guardan en jpeg
	_ "image/png" // tolerancia
	"math/bits"
	"os"
	"strconv"
)

const (
	anchoMuestra = 9
	altoMuestra  = 8
)

// DeFicheroJPEG calcula el dHash de una imagen en disco (normalmente la miniatura grande).
// Devuelve 16 caracteres hex. Error si no se puede decodificar.
func DeFicheroJPEG(ruta string) (string, error) {
	f, err := os.Open(ruta)
	if err != nil {
		return "", err
	}
	defer f.Close()
	img, err := jpeg.Decode(f)
	if err != nil {
		// Reintento con cualquier formato registrado (png/gif) por si acaso.
		if _, errSeek := f.Seek(0, 0); errSeek == nil {
			if img2, _, err2 := image.Decode(f); err2 == nil {
				img = img2
				err = nil
			}
		}
		if err != nil {
			return "", err
		}
	}
	return deImagen(img), nil
}

// deImagen hace el dHash de una imagen ya decodificada.
func deImagen(img image.Image) string {
	b := img.Bounds()
	anchoSrc := b.Dx()
	altoSrc := b.Dy()
	if anchoSrc < 1 || altoSrc < 1 {
		return ""
	}
	// Luminancia media de cada celda de la rejilla anchoMuestra x altoMuestra (muestreo por bloques).
	grises := make([]float64, anchoMuestra*altoMuestra)
	for ty := 0; ty < altoMuestra; ty++ {
		for tx := 0; tx < anchoMuestra; tx++ {
			x0 := b.Min.X + tx*anchoSrc/anchoMuestra
			x1 := b.Min.X + (tx+1)*anchoSrc/anchoMuestra
			y0 := b.Min.Y + ty*altoSrc/altoMuestra
			y1 := b.Min.Y + (ty+1)*altoSrc/altoMuestra
			if x1 <= x0 {
				x1 = x0 + 1
			}
			if y1 <= y0 {
				y1 = y0 + 1
			}
			var suma float64
			var n float64
			for y := y0; y < y1; y++ {
				for x := x0; x < x1; x++ {
					r, g, bb, _ := img.At(x, y).RGBA() // 0..65535
					// Luminancia perceptual aproximada.
					suma += 0.299*float64(r) + 0.587*float64(g) + 0.114*float64(bb)
					n++
				}
			}
			if n == 0 {
				n = 1
			}
			grises[ty*anchoMuestra+tx] = suma / n
		}
	}
	// dHash: comparar cada píxel con el de su derecha.
	var h uint64
	bit := 0
	for ty := 0; ty < altoMuestra; ty++ {
		for tx := 0; tx < anchoMuestra-1; tx++ {
			izq := grises[ty*anchoMuestra+tx]
			der := grises[ty*anchoMuestra+tx+1]
			if izq > der {
				h |= 1 << uint(bit)
			}
			bit++
		}
	}
	return fmt.Sprintf("%016x", h)
}

// Distancia devuelve la distancia de Hamming entre dos huellas hex (cuántos bits difieren).
// Si alguna no es válida, devuelve 64 (lo más lejos posible).
func Distancia(a, b string) int {
	if len(a) != 16 || len(b) != 16 {
		return 64
	}
	ua, err1 := strconv.ParseUint(a, 16, 64)
	ub, err2 := strconv.ParseUint(b, 16, 64)
	if err1 != nil || err2 != nil {
		return 64
	}
	return bits.OnesCount64(ua ^ ub)
}

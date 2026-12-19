package huella

import (
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
)

func guardarJPEG(t *testing.T, img image.Image, calidad int) string {
	t.Helper()
	ruta := filepath.Join(t.TempDir(), "x.jpg")
	f, err := os.Create(ruta)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := jpeg.Encode(f, img, &jpeg.Options{Quality: calidad}); err != nil {
		t.Fatal(err)
	}
	return ruta
}

// imagen con un degradado diagonal (determinista).
func degradado(w, h, desp int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			v := uint8((x + y + desp) % 256)
			img.Set(x, y, color.RGBA{v, v, v, 255})
		}
	}
	return img
}

func TestDHashParecidasVsDistintas(t *testing.T) {
	base := degradado(300, 200, 0)
	// «misma» foto re-guardada con otra calidad (como un reenvío de WhatsApp): huella casi igual.
	rBase := guardarJPEG(t, base, 90)
	rReenv := guardarJPEG(t, base, 55)
	// foto claramente distinta.
	otra := image.NewRGBA(image.Rect(0, 0, 300, 200))
	for y := 0; y < 200; y++ {
		for x := 0; x < 300; x++ {
			if (x/10+y/10)%2 == 0 {
				otra.Set(x, y, color.White)
			} else {
				otra.Set(x, y, color.Black)
			}
		}
	}
	rOtra := guardarJPEG(t, otra, 90)

	hBase, err := DeFicheroJPEG(rBase)
	if err != nil {
		t.Fatal(err)
	}
	hReenv, err := DeFicheroJPEG(rReenv)
	if err != nil {
		t.Fatal(err)
	}
	hOtra, err := DeFicheroJPEG(rOtra)
	if err != nil {
		t.Fatal(err)
	}
	dParecidas := Distancia(hBase, hReenv)
	dDistintas := Distancia(hBase, hOtra)
	if dParecidas > 6 {
		t.Fatalf("dos versiones de la misma foto salieron demasiado lejos: %d", dParecidas)
	}
	if dDistintas <= 10 {
		t.Fatalf("dos fotos distintas salieron demasiado cerca: %d", dDistintas)
	}
	t.Logf("distancia parecidas=%d distintas=%d", dParecidas, dDistintas)
}

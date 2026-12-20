// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package medios

import "testing"

func TestNormalizarOrigen(t *testing.T) {
	casos := []struct{ in, out string }{
		{"Camera", "Cámara"},
		{"camera", "Cámara"},
		{"DCIM", "Cámara"},
		{"Cámara", "Cámara"},
		{"WhatsApp Images", "WhatsApp"},
		{"WhatsApp Video", "WhatsApp"},
		{"Android/media/com.whatsapp/WhatsApp/Media/WhatsApp Images", "WhatsApp"},
		// Lo que manda la app desde la 0.10: la ruta de la carpeta, no solo su nombre.
		{"Android/media/com.whatsapp/WhatsApp/Media/WhatsApp Images/Sent", "WhatsApp"},
		{"Android/media/com.whatsapp/WhatsApp/Media/WhatsApp Video", "WhatsApp"},
		{"Android/media/com.whatsapp.w4b/WhatsApp Business/Media/WhatsApp Business Images", "WhatsApp"},
		{"/storage/emulated/0/WhatsApp/Media/WhatsApp Images/Sent", "WhatsApp"},
		{"DCIM/Camera", "Cámara"},
		{"/storage/emulated/0/DCIM/Camera", "Cámara"},
		{"DCIM/Screenshots", "Capturas"},
		{"Pictures/Screenshots", "Capturas"},
		{"Pictures/Telegram", "Telegram"},
		{"Telegram/Telegram Images/otra", "Telegram"},
		{"Download", "Descargas"},
		{"Pictures", "Imágenes"},
		{"Movies", "Vídeos"},
		{"Pictures/Viaje a Cambrils", "Viaje a Cambrils"},
		{"Screenshots", "Capturas"},
		{"Screenshot", "Capturas"},
		{"Capturas", "Capturas"},
		{"Download", "Descargas"},
		{"Downloads", "Descargas"},
		{"Descargas", "Descargas"},
		{"Telegram", "Telegram"},
		{"Telegram Images", "Telegram"},
		{"Instagram", "Instagram"},
		{"Signal", "Signal"},
		{"Messenger", "Messenger"},
		{"", "Importadas"},
		{"   ", "Importadas"},
		{"Importadas", "Importadas"},
		{"Subida web", "Subida web"},
		{"MiCarpeta", "MiCarpeta"},
		{"fotos boda", "Fotos boda"},
		{`C:\Users\x\Vacaciones`, "Vacaciones"},
		{"/sdcard/Pictures/raras/", "Raras"},
	}
	for _, c := range casos {
		if got := NormalizarOrigen(c.in); got != c.out {
			t.Errorf("NormalizarOrigen(%q) = %q; se esperaba %q", c.in, got, c.out)
		}
	}
}

func TestNormalizarOrigenLargo(t *testing.T) {
	largo := ""
	for i := 0; i < 200; i++ {
		largo += "a"
	}
	got := NormalizarOrigen(largo)
	if n := len([]rune(got)); n > 60 {
		t.Errorf("origen demasiado largo: %d runas", n)
	}
}

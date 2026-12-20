// Hispa Nube — tema claro / oscuro.
// Se carga en el <head> de TODAS las páginas (plantilla «cabeza») como script BLOQUEANTE, antes
// de pintar, para que no haya ni un parpadeo al cambiar de tema. La CSP va con script-src 'self'
// (sin 'unsafe-inline'), por eso esto es un fichero y no un <script> en línea.
//
// La preferencia del usuario se guarda SOLO en su navegador (localStorage «hispa-tema»):
//   "claro"   -> siempre claro
//   "oscuro"  -> siempre oscuro
//   "sistema" -> lo que tenga puesto el aparato (y sigue los cambios en caliente)
// Por defecto «sistema»: así quien tenga el móvil/PC en claro lo ve igual que hasta ahora.
"use strict";

(function () {
  var CLAVE = "hispa-tema";
  var raiz = document.documentElement;
  var mq = null;
  try { mq = window.matchMedia("(prefers-color-scheme: dark)"); } catch (e) {}

  function preferencia() {
    var p;
    try { p = localStorage.getItem(CLAVE); } catch (e) { p = null; }
    return (p === "claro" || p === "oscuro" || p === "sistema") ? p : "sistema";
  }
  function esOscuro(pref) {
    if (pref === "oscuro") return true;
    if (pref === "claro") return false;
    return !!(mq && mq.matches); // sistema
  }
  function aplicar() {
    var pref = preferencia();
    var oscuro = esOscuro(pref);
    raiz.setAttribute("data-tema", oscuro ? "oscuro" : "claro");
    raiz.setAttribute("data-tema-pref", pref);
    // El color de la barra del navegador (móvil) a juego con la cabecera.
    try {
      var m = document.querySelector('meta[name="theme-color"]');
      if (m) m.setAttribute("content", oscuro ? "#0d1726" : "#1565c0");
    } catch (e) {}
    refrescarControles(pref, oscuro);
  }

  // Aplicar YA (síncrono, antes de pintar).
  aplicar();

  // Si el usuario sigue al sistema, reaccionar a que el aparato cambie de claro a oscuro.
  if (mq) {
    var alCambiarSistema = function () { if (preferencia() === "sistema") aplicar(); };
    if (mq.addEventListener) mq.addEventListener("change", alCambiarSistema);
    else if (mq.addListener) mq.addListener(alCambiarSistema);
  }

  function guardar(pref) {
    try { localStorage.setItem(CLAVE, pref); } catch (e) {}
    aplicar();
  }

  // API por si otras partes quieren consultarla/cambiarla.
  window.HispaTema = {
    preferencia: preferencia,
    esOscuro: function () { return esOscuro(preferencia()); },
    poner: guardar
  };

  // --- Controles de la interfaz (se cablean cuando el DOM está listo) ------------------------
  function refrescarControles(pref, oscuro) {
    // Botón rápido de la barra: muestra a dónde se va (si estás en oscuro, ofrece «claro»).
    var b = document.getElementById("cambia-tema");
    if (b) {
      b.textContent = oscuro ? "☀️" : "🌙";
      var destino = oscuro ? "claro" : "oscuro";
      b.setAttribute("aria-label", oscuro ? "Cambiar a tema claro" : "Cambiar a tema oscuro");
      b.setAttribute("title", oscuro ? "Tema claro" : "Tema oscuro");
      b.dataset.destino = destino;
    }
    // Selector de «Aspecto» (tres opciones) en «Tu cuenta y seguridad».
    var ops = document.querySelectorAll(".opcion-tema");
    for (var i = 0; i < ops.length; i++) {
      var esta = ops[i].dataset.tema === pref;
      ops[i].setAttribute("aria-pressed", esta ? "true" : "false");
    }
  }

  function cablear() {
    var b = document.getElementById("cambia-tema");
    if (b && !b.dataset.listo) {
      b.dataset.listo = "1";
      b.addEventListener("click", function () { guardar(b.dataset.destino || "oscuro"); });
    }
    var ops = document.querySelectorAll(".opcion-tema");
    for (var i = 0; i < ops.length; i++) {
      (function (op) {
        if (op.dataset.listo) return;
        op.dataset.listo = "1";
        op.addEventListener("click", function () { guardar(op.dataset.tema); });
      })(ops[i]);
    }
    refrescarControles(preferencia(), esOscuro(preferencia()));
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", cablear);
  } else {
    cablear();
  }
})();

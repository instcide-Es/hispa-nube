// Hispa Nube — JS base cargado en todas las páginas.
// Sustituye a los antiguos onsubmit="return confirm(...)" en línea, para que la CSP pueda ir SIN
// 'unsafe-inline' en script-src (N-19). Un formulario con data-confirmar="mensaje" pide confirmación
// antes de enviarse.
(function () {
  "use strict";

  // Marca en el menú la página en la que se está (aria-current + subrayado: se ve por FORMA, no
  // solo por color), para saber siempre dónde se anda.
  try {
    var aqui = location.pathname.replace(/\/+$/, "");
    var mejor = null;
    document.querySelectorAll(".barra .menu a").forEach(function (a) {
      var ruta = a.pathname.replace(/\/+$/, "");
      if (!ruta) return;
      // «/origen» pertenece a «Por origen» (/origenes); «/album/3» a «Álbumes» (/albumes)…
      var base = ruta.replace(/e?s$/, "");
      if (aqui === ruta || aqui.indexOf(ruta + "/") === 0 || aqui === base || aqui.indexOf(base + "/") === 0) {
        if (!mejor || ruta.length > mejor.pathname.length) mejor = a;
      }
    });
    if (mejor) mejor.setAttribute("aria-current", "page");
  } catch (e) {}
  document.addEventListener(
    "submit",
    function (e) {
      var f = e.target;
      if (f && f.getAttribute && f.getAttribute("data-confirmar")) {
        if (!window.confirm(f.getAttribute("data-confirmar"))) {
          e.preventDefault();
          e.stopPropagation();
        }
      }
    },
    true
  );
})();

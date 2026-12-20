// Hispa Nube — JS base cargado en todas las páginas.
// Sustituye a los antiguos onsubmit="return confirm(...)" en línea, para que la CSP pueda ir SIN
// 'unsafe-inline' en script-src (N-19). Un formulario con data-confirmar="mensaje" pide confirmación
// antes de enviarse.
(function () {
  "use strict";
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

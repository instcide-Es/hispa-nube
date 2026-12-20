// Hispa Nube — JS base cargado en todas las páginas (plantilla «pie»).
// Dos cosas:
//   1) Marca en el menú la página en la que se está (aria-current + subrayado).
//   2) window.HN: avisos y confirmaciones PROPIOS (un modal bonito en español) que SUSTITUYEN a
//      los alert()/confirm()/prompt() del navegador en toda la web (mejora 9). La CSP va con
//      script-src 'self' (sin 'unsafe-inline'); por eso todo esto está en ficheros de /estaticos y
//      las confirmaciones de formularios se piden con data-confirmar="mensaje" (no onsubmit en línea).
"use strict";

// ============================ Modales propios (window.HN) ============================
// HN.aviso(texto, opc)      -> Promise que se resuelve al pulsar «Entendido».
// HN.confirmar(texto, opc)  -> Promise<boolean> (true si acepta).
// HN.pedir(texto, opc)      -> Promise<string|null> (el texto escrito, o null si cancela).
// opc: { titulo, aceptar, cancelar, peligro:true, valor, marcador }
(function () {
  "use strict";

  function construir(tipo, texto, opc) {
    opc = opc || {};
    return new Promise(function (resolver) {
      var fondo = document.createElement("div");
      fondo.className = "modal-fondo";
      var caja = document.createElement("div");
      caja.className = "modal-caja";
      caja.setAttribute("role", tipo === "aviso" ? "alertdialog" : "dialog");
      caja.setAttribute("aria-modal", "true");

      if (opc.titulo) {
        var h = document.createElement("h2");
        h.textContent = opc.titulo;
        caja.appendChild(h);
      }
      var p = document.createElement("p");
      p.style.whiteSpace = "pre-line";   // respeta los saltos de línea del mensaje
      p.style.fontSize = "1.1rem";
      p.textContent = texto;
      caja.appendChild(p);

      var entrada = null;
      if (tipo === "pedir") {
        entrada = document.createElement("input");
        entrada.type = "text";
        entrada.value = opc.valor || "";
        if (opc.marcador) entrada.placeholder = opc.marcador;
        entrada.setAttribute("autocomplete", "off");
        caja.appendChild(entrada);
      }

      var botones = document.createElement("div");
      botones.className = "hn-modal-botones";
      botones.style.cssText = "display:flex;gap:10px;flex-wrap:wrap;justify-content:flex-end;margin-top:18px";

      function cerrar(valor) {
        document.removeEventListener("keydown", alTeclado, true);
        fondo.remove();
        document.body.style.overflow = previo;
        resolver(valor);
      }

      if (tipo !== "aviso") {
        var btnCancelar = document.createElement("button");
        btnCancelar.type = "button";
        btnCancelar.className = "boton-sec";
        btnCancelar.textContent = opc.cancelar || "Cancelar";
        btnCancelar.addEventListener("click", function () { cerrar(tipo === "confirmar" ? false : null); });
        botones.appendChild(btnCancelar);
      }

      var btnOk = document.createElement("button");
      btnOk.type = "button";
      btnOk.className = "boton-grande";
      // Peligro: rojo SÓLIDO fijo con texto blanco (buen contraste en los DOS temas; la variable
      // --rojo se aclara en oscuro para leerla como TEXTO, pero sería mal fondo para texto blanco).
      if (opc.peligro) { btnOk.style.background = "#c62828"; btnOk.style.borderColor = "#c62828"; btnOk.style.color = "#fff"; }
      btnOk.textContent = opc.aceptar || (tipo === "aviso" ? "Entendido" : (tipo === "confirmar" ? "Sí" : "Aceptar"));
      btnOk.addEventListener("click", function () {
        if (tipo === "confirmar") cerrar(true);
        else if (tipo === "pedir") cerrar(entrada.value);
        else cerrar(true);
      });
      botones.appendChild(btnOk);
      caja.appendChild(botones);

      fondo.appendChild(caja);
      // Tocar fuera de la caja = cancelar (en avisos, cerrar).
      fondo.addEventListener("click", function (e) {
        if (e.target === fondo) cerrar(tipo === "confirmar" ? false : (tipo === "pedir" ? null : true));
      });

      function alTeclado(e) {
        if (e.key === "Escape") { e.preventDefault(); cerrar(tipo === "confirmar" ? false : (tipo === "pedir" ? null : true)); }
        else if (e.key === "Enter" && tipo !== "aviso") {
          // En «pedir», Enter desde el campo acepta; evitamos doble disparo con avisos.
          if (document.activeElement === entrada || document.activeElement === btnOk) { e.preventDefault(); btnOk.click(); }
        }
      }
      document.addEventListener("keydown", alTeclado, true);

      var previo = document.body.style.overflow;
      document.body.appendChild(fondo);
      document.body.style.overflow = "hidden";
      // Foco: en «pedir» al campo; si no, al botón principal.
      setTimeout(function () { (entrada || btnOk).focus(); }, 0);
    });
  }

  window.HN = {
    aviso: function (texto, opc) { return construir("aviso", texto, opc); },
    confirmar: function (texto, opc) { return construir("confirmar", texto, opc); },
    pedir: function (texto, opc) { return construir("pedir", texto, opc); }
  };
})();

// ============================ Menú + confirmaciones de formulario ============================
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

  // Un formulario con data-confirmar="mensaje" pide confirmación con NUESTRO modal (antes era el
  // confirm() del navegador). Como el modal es asíncrono, paramos el envío y, si acepta, reenviamos.
  document.addEventListener(
    "submit",
    function (e) {
      var f = e.target;
      if (!f || !f.getAttribute) return;
      var msg = f.getAttribute("data-confirmar");
      if (!msg || f.dataset.hnConfirmado === "1") return;   // ya confirmado: dejar pasar
      e.preventDefault();
      e.stopPropagation();
      var peligro = /borra|vaciar|eliminar|definitiv|revocar|quitar|desactivar|cerrar todas|desconectar/i.test(msg);
      HN.confirmar(msg, { titulo: "Confirma", aceptar: "Sí", cancelar: "No", peligro: peligro }).then(function (ok) {
        if (ok) { f.dataset.hnConfirmado = "1"; f.submit(); }
      });
    },
    true
  );
})();

// ============================ «Puede que repetidas» ============================
// Botones por grupo: «Marcar todas menos la primera» (deja una y marca el resto) y «Desmarcar el
// grupo». Solo marcan casillas: nada se borra hasta pulsar «Enviar las marcadas a la papelera».
// La foto marcada lleva la clase «sel» (borde + tilde ✓): se distingue por forma, no por color.
(function () {
  "use strict";
  var pagina = document.querySelector('main[data-pagina="repetidas"]');
  if (!pagina) return;

  function casillas(raiz) {
    return Array.prototype.slice.call(raiz.querySelectorAll('input[type="checkbox"][name="borrar"]'));
  }
  function refrescar() {
    var total = 0;
    Array.prototype.forEach.call(pagina.querySelectorAll(".grupo-repetidas"), function (grupo) {
      var lista = casillas(grupo), n = 0;
      lista.forEach(function (c) {
        var celda = c.closest(".celda");
        if (celda) celda.classList.toggle("sel", c.checked);
        if (c.checked) n++;
      });
      total += n;
      var cuenta = grupo.querySelector("[data-cuenta-grupo]");
      if (cuenta) {
        cuenta.textContent = n === 0 ? "" :
          (n === 1 ? "1 marcada" : n + " marcadas") + (n === lista.length ? " (¡todo el grupo!)" : "");
      }
    });
    Array.prototype.forEach.call(pagina.querySelectorAll("[data-cuenta-marcadas]"), function (e) {
      e.textContent = total > 0 ? " (" + total + ")" : "";
    });
  }
  pagina.addEventListener("click", function (e) {
    var boton = e.target.closest ? e.target.closest("[data-menos-primera], [data-desmarcar-grupo]") : null;
    if (!boton) return;
    var grupo = boton.closest(".grupo-repetidas");
    if (!grupo) return;
    var marcar = boton.hasAttribute("data-menos-primera");
    casillas(grupo).forEach(function (c, i) { c.checked = marcar && i > 0; });
    refrescar();
  });
  pagina.addEventListener("change", refrescar);
  window.addEventListener("pageshow", refrescar);   // al volver atrás el navegador repone las casillas
  refrescar();
})();

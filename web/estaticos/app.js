// Hispa Nube — interfaz de la fase 1.
// Sencillo y sin dependencias. Todo en español. Pensado para ir fluido con miles de fotos
// (carga por páginas) y para gente mayor (botones grandes, visor claro).
"use strict";

(function () {
  const PREFIJO = (document.querySelector('meta[name="prefijo"]') || {}).content || "";
  const CSRF = (document.querySelector('meta[name="csrf"]') || {}).content || "";
  const U = (p) => PREFIJO + p;

  // Llamada a la API con el token CSRF en la cabecera.
  function api(url, opciones) {
    opciones = opciones || {};
    opciones.headers = Object.assign({ "X-CSRF-Token": CSRF }, opciones.headers || {});
    return fetch(url, opciones);
  }

  const MESES = ["enero", "febrero", "marzo", "abril", "mayo", "junio",
    "julio", "agosto", "septiembre", "octubre", "noviembre", "diciembre"];

  function fechaDiaBonita(dia) {              // dia = "AAAA-MM-DD"
    const p = dia.split("-");
    if (p.length !== 3) return dia;
    return parseInt(p[2], 10) + " de " + MESES[parseInt(p[1], 10) - 1] + " de " + p[0];
  }
  function fechaHoraBonita(iso) {
    const d = new Date(iso);
    if (isNaN(d)) return "";
    return d.getUTCDate() + " de " + MESES[d.getUTCMonth()] + " de " + d.getUTCFullYear() +
      ", " + String(d.getUTCHours()).padStart(2, "0") + ":" + String(d.getUTCMinutes()).padStart(2, "0");
  }

  const principal = document.querySelector("main");
  const pagina = principal ? principal.dataset.pagina : "";

  // ---------------------------------------------------------------------------------------
  // Visor a pantalla completa (compartido por «fotos» y «album»).
  // ---------------------------------------------------------------------------------------
  // «op» (opcional) lo pone la página que lo usa:
  //   total()      cuántas fotos hay en TODA la vista (no solo las ya cargadas), para el «N de M»
  //   hayMas()     si quedan páginas por cargar;  cargarMas()  las pide (devuelve una promesa)
  //   alBorrar(it) aviso de que esa foto se ha ido a la papelera (para cuadrar contadores)
  function crearVisor(obtenerItems, op) {
    op = op || {};
    const visor = document.getElementById("visor");
    if (!visor) return null;
    const btnAnt = document.getElementById("visor-ant");
    const btnSig = document.getElementById("visor-sig");
    const medio = document.getElementById("visor-medio");
    const fecha = document.getElementById("visor-fecha");
    const descargar = document.getElementById("visor-descargar");
    const btnAlbum = document.getElementById("visor-album");
    let idx = -1;
    let abiertoHist = false; // hemos metido un estado en el historial (para el botón Atrás)

    // --- Zoom del visor -----------------------------------------------------------------------
    // Pensado para fotos: rueda del ratón o pellizco para acercar (1x a 5x), arrastrar para
    // moverse cuando está ampliada, y doble clic/toque para acercar o volver. Al cambiar de foto
    // o cerrar, el zoom vuelve siempre a 1x. A 1x los gestos no estorban al visor de siempre.
    const ESC_MAX = 5;
    let escala = 1, tx = 0, ty = 0;
    const acotar = (v, a, b) => Math.max(a, Math.min(b, v));
    function medioActual() { return medio.firstElementChild; }
    function limitarPan() {
      const el = medioActual();
      if (!el || escala <= 1) { tx = 0; ty = 0; return; }
      const r = medio.getBoundingClientRect();
      const maxX = Math.max(0, (el.offsetWidth * escala - r.width) / 2);
      const maxY = Math.max(0, (el.offsetHeight * escala - r.height) / 2);
      tx = acotar(tx, -maxX, maxX); ty = acotar(ty, -maxY, maxY);
    }
    function aplicarZoom() {
      const el = medioActual();
      if (!el) return;
      el.style.transformOrigin = "center center";
      el.style.transform = "translate(" + tx + "px," + ty + "px) scale(" + escala + ")";
      el.style.cursor = escala > 1 ? "grab" : "";
    }
    function reiniciarZoom() { escala = 1; tx = 0; ty = 0; aplicarZoom(); }
    // Acerca/aleja por «factor» manteniendo bajo el puntero (cx,cy) el punto de la foto que había.
    function zoomEn(factor, cx, cy) {
      const r = medio.getBoundingClientRect();
      const ccx = r.left + r.width / 2, ccy = r.top + r.height / 2;
      const s2 = acotar(escala * factor, 1, ESC_MAX);
      const f = s2 / escala;
      tx = (cx - ccx) - ((cx - ccx) - tx) * f;
      ty = (cy - ccy) - ((cy - ccy) - ty) * f;
      escala = s2;
      limitarPan(); aplicarZoom();
    }
    function alternarZoom(cx, cy) {
      if (escala > 1) reiniciarZoom();
      else zoomEn(2.5, cx, cy);
    }

    function pintar() {
      const items = obtenerItems();
      if (idx < 0 || idx >= items.length) return;
      const it = items[idx];
      medio.innerHTML = "";
      escala = 1; tx = 0; ty = 0; // cada foto empieza a 1x
      if (it.tipo === "video") {
        const v = document.createElement("video");
        v.controls = true; v.src = U("/original/" + it.id); v.autoplay = true;
        medio.appendChild(v);
      } else {
        const img = document.createElement("img");
        img.alt = "";
        img.src = U("/miniatura/" + it.id + "?t=grande");
        // Respaldo: si la miniatura grande fallara, mostrar el original directamente.
        img.onerror = () => { if (!img.dataset.respaldo) { img.dataset.respaldo = "1"; img.src = U("/original/" + it.id); } };
        medio.appendChild(img);
      }
      aplicarZoom();
      // Posición «N de M» (cuando hay más de una) y la fecha, para no perderse al pasar fotos.
      // M es el total de la vista, aunque todavía no se hayan cargado todas las páginas.
      const total = Math.max(items.length, op.total ? op.total() : 0);
      const pos = total > 1 ? (idx + 1) + " de " + total : "";
      const f = it.tomada ? fechaHoraBonita(it.tomada) : "";
      fecha.textContent = pos && f ? pos + "  ·  " + f : (pos || f);
      descargar.href = U("/descargar/" + it.id);
      // El botón de favorito dice cómo está ESTA foto (antes se quedaba con lo de la anterior).
      pintarFavorito(it);
      // Las flechas solo salen si hay hacia dónde ir (en la primera no hay «anterior»…).
      const quedan = idx < items.length - 1 || (op.hayMas && op.hayMas());
      if (btnAnt) btnAnt.hidden = idx <= 0;
      if (btnSig) btnSig.hidden = !quedan;
      // Cerca del final de lo cargado: ir pidiendo la página siguiente para no cortar el paseo.
      if (op.cargarMas && idx >= items.length - 4 && op.hayMas && op.hayMas()) op.cargarMas();
    }
    function pintarFavorito(it) {
      const b = document.getElementById("visor-favorito");
      if (!b) return;
      b.textContent = it.favorita ? "⭐ Favorita" : "☆ Favorito";
      b.setAttribute("aria-pressed", it.favorita ? "true" : "false");
      b.title = it.favorita ? "Quitar de favoritos" : "Marcar como favorita";
    }

    // Cierre de verdad: oculta el visor y limpia (sin tocar el historial).
    function cerrarReal() {
      visor.hidden = true;
      document.body.style.overflow = "";
      medio.innerHTML = "";
      reiniciarZoom();
      window.removeEventListener("popstate", alAtras);
      abiertoHist = false;
    }
    // El botón ATRÁS del móvil cierra el visor (no sale de la página).
    function alAtras() { cerrarReal(); }

    // Cierre pedido por el usuario (X, Esc, tocar fuera): si metimos estado, retrocede
    // (eso dispara popstate -> cerrarReal); si no, cierra directamente.
    function cerrar() {
      if (abiertoHist && history.state && history.state.visorHN) history.back();
      else cerrarReal();
    }

    function abrir(i) {
      idx = i;
      visor.hidden = false;
      document.body.style.overflow = "hidden";
      pintar();
      // Añadir una entrada al historial para que «Atrás» cierre el visor.
      try { history.pushState({ visorHN: true }, ""); abiertoHist = true; window.addEventListener("popstate", alAtras); } catch (e) {}
    }
    let esperandoMas = false;
    async function mover(d) {
      const items = obtenerItems();
      const n = idx + d;
      if (n >= 0 && n < items.length) { idx = n; pintar(); return; }
      // Al final de lo cargado pero quedan más: se pide la página siguiente y se sigue.
      if (d > 0 && op.cargarMas && op.hayMas && op.hayMas() && !esperandoMas) {
        esperandoMas = true;
        try { await op.cargarMas(); } catch (e) {}
        esperandoMas = false;
        if (!visor.hidden && idx + 1 < obtenerItems().length) { idx++; pintar(); }
      }
    }

    document.getElementById("visor-cerrar").addEventListener("click", cerrar);
    document.getElementById("visor-ant").addEventListener("click", (e) => { e.stopPropagation(); mover(-1); });
    document.getElementById("visor-sig").addEventListener("click", (e) => { e.stopPropagation(); mover(1); });

    // Botones visibles de zoom «+ / −» (mejora 3): además de la rueda, el doble clic/toque y el
    // pellizco (que siguen igual), para quien no conozca esos gestos. Acercan/alejan por el centro.
    if (!visor.querySelector(".visor-zoom")) {
      const cz = document.createElement("div");
      cz.className = "visor-zoom";
      const bMas = document.createElement("button"); bMas.type = "button"; bMas.textContent = "+"; bMas.setAttribute("aria-label", "Acercar"); bMas.title = "Acercar";
      const bMenos = document.createElement("button"); bMenos.type = "button"; bMenos.textContent = "−"; bMenos.setAttribute("aria-label", "Alejar"); bMenos.title = "Alejar";
      cz.appendChild(bMas); cz.appendChild(bMenos);
      visor.appendChild(cz);
      const centro = () => { const r = medio.getBoundingClientRect(); return [r.left + r.width / 2, r.top + r.height / 2]; };
      bMas.addEventListener("click", (e) => { e.stopPropagation(); const c = centro(); zoomEn(1.5, c[0], c[1]); });
      bMenos.addEventListener("click", (e) => { e.stopPropagation(); const c = centro(); zoomEn(1 / 1.5, c[0], c[1]); });
    }
    // Tocar el fondo (el propio visor o la zona oscura alrededor de la foto) cierra.
    // (Si se acaba de arrastrar la foto ampliada y se suelta sobre el fondo, eso NO es «tocar
    // fuera»: no debe cerrar.)
    let acabaDeArrastrar = false;
    visor.addEventListener("click", (e) => { if (e.target === visor && !acabaDeArrastrar) cerrar(); });
    medio.addEventListener("click", (e) => { if (e.target === medio && !acabaDeArrastrar) cerrar(); });

    // --- Gestos de zoom en el visor -----------------------------------------------------------
    // Ratón: rueda para acercar/alejar (centrado en el cursor) y doble clic para acercar/volver.
    medio.addEventListener("wheel", (e) => {
      if (visor.hidden) return;
      e.preventDefault();
      zoomEn(e.deltaY < 0 ? 1.25 : 1 / 1.25, e.clientX, e.clientY);
    }, { passive: false });
    medio.addEventListener("dblclick", (e) => { e.preventDefault(); alternarZoom(e.clientX, e.clientY); });
    // Ratón: arrastrar para desplazarse cuando está ampliada.
    let ratonArrastra = false, rx = 0, ry = 0;
    medio.addEventListener("mousedown", (e) => {
      if (escala <= 1) return;
      ratonArrastra = true; rx = e.clientX; ry = e.clientY; e.preventDefault();
      const el = medioActual(); if (el) el.style.cursor = "grabbing";
    });
    window.addEventListener("mousemove", (e) => {
      if (!ratonArrastra) return;
      if (Math.abs(e.clientX - rx) + Math.abs(e.clientY - ry) > 2) acabaDeArrastrar = true;
      tx += e.clientX - rx; ty += e.clientY - ry; rx = e.clientX; ry = e.clientY;
      limitarPan(); aplicarZoom();
    });
    window.addEventListener("mouseup", () => {
      if (!ratonArrastra) return;
      ratonArrastra = false; const el = medioActual(); if (el) el.style.cursor = "grab";
      // El «click» que sigue a soltar llega enseguida; pasado ese instante, todo vuelve a lo normal.
      setTimeout(() => { acabaDeArrastrar = false; }, 0);
    });

    // Táctil: pellizco para acercar/alejar, arrastre de un dedo para desplazarse (ampliada) y
    // doble toque para acercar/volver. A 1x no interceptamos nada (el visor funciona igual).
    let distPrev = 0, pinchando = false, tocLastX = 0, tocLastY = 0, unDedo = false;
    let ultTap = 0, tapX = 0, tapY = 0, movioTap = false;
    let iniX = 0, iniY = 0, huboPellizco = false;   // para «deslizar» a 1x (pasar de foto)
    const dist2 = (t) => {
      const dx = t[0].clientX - t[1].clientX, dy = t[0].clientY - t[1].clientY;
      return Math.hypot(dx, dy);
    };
    medio.addEventListener("touchstart", (e) => {
      if (e.touches.length === 2) {
        pinchando = true; distPrev = dist2(e.touches); e.preventDefault();
      } else if (e.touches.length === 1) {
        unDedo = true; movioTap = false;
        // En un vídeo el dedo de lado mueve su barra de tiempo: ahí no se «desliza» de foto.
        huboPellizco = !!(e.target && e.target.tagName === "VIDEO");
        tocLastX = e.touches[0].clientX; tocLastY = e.touches[0].clientY;
        iniX = tocLastX; iniY = tocLastY;
      }
    }, { passive: false });
    medio.addEventListener("touchmove", (e) => {
      if (pinchando && e.touches.length === 2) {
        const d = dist2(e.touches);
        const mx = (e.touches[0].clientX + e.touches[1].clientX) / 2;
        const my = (e.touches[0].clientY + e.touches[1].clientY) / 2;
        if (distPrev > 0) zoomEn(d / distPrev, mx, my);
        distPrev = d; movioTap = true; huboPellizco = true; e.preventDefault();
      } else if (unDedo && escala > 1 && e.touches.length === 1) {
        tx += e.touches[0].clientX - tocLastX; ty += e.touches[0].clientY - tocLastY;
        tocLastX = e.touches[0].clientX; tocLastY = e.touches[0].clientY;
        movioTap = true; limitarPan(); aplicarZoom(); e.preventDefault();
      } else if (unDedo && e.touches.length === 1) {
        // A 1x no se mueve nada, pero se apunta por dónde va el dedo (para el deslizamiento).
        tocLastX = e.touches[0].clientX; tocLastY = e.touches[0].clientY;
        if (Math.abs(tocLastX - iniX) + Math.abs(tocLastY - iniY) > 12) movioTap = true;
      }
    }, { passive: false });
    medio.addEventListener("touchend", (e) => {
      if (pinchando && e.touches.length < 2) { pinchando = false; if (escala <= 1) reiniciarZoom(); }
      if (unDedo && e.touches.length === 0) {
        unDedo = false;
        // Deslizar el dedo de lado con la foto a 1x pasa a la siguiente / anterior, como en la
        // galería del móvil. (Ampliada no: ahí el dedo mueve la foto.)
        const dx = tocLastX - iniX, dy = tocLastY - iniY;
        if (!huboPellizco && escala <= 1 && Math.abs(dx) > 60 && Math.abs(dx) > 1.5 * Math.abs(dy)) {
          mover(dx < 0 ? 1 : -1); ultTap = 0;
        } else
        if (!movioTap) { // ha sido un toque limpio: ¿doble toque?
          const ahora = Date.now();
          if (ahora - ultTap < 300 && Math.abs(tapX - tocLastX) < 40 && Math.abs(tapY - tocLastY) < 40) {
            e.preventDefault(); alternarZoom(tocLastX, tocLastY); ultTap = 0;
          } else { ultTap = ahora; tapX = tocLastX; tapY = tocLastY; }
        }
      }
    }, { passive: false });

    document.addEventListener("keydown", (e) => {
      if (visor.hidden) return;
      if (e.key === "Escape") cerrar();
      else if (e.key === "ArrowLeft") mover(-1);
      else if (e.key === "ArrowRight") mover(1);
      else if (e.key === "+" || e.key === "-" || e.key === "0") {   // zoom también con el teclado
        const r = medio.getBoundingClientRect();
        if (e.key === "0") reiniciarZoom();
        else zoomEn(e.key === "+" ? 1.25 : 1 / 1.25, r.left + r.width / 2, r.top + r.height / 2);
      }
    });
    if (btnAlbum) btnAlbum.onclick = () => { const it = obtenerItems()[idx]; if (it) elegirAlbum([it.id]); };

    // Favorito (marcar/desmarcar) y borrar (a la papelera) desde el visor.
    const btnFav = document.getElementById("visor-favorito");
    if (btnFav) btnFav.onclick = async () => {
      const it = obtenerItems()[idx]; if (!it) return;
      try {
        const r = await api(U("/foto/" + it.id + "/favorito"), { method: "POST" });
        const d = await r.json();
        if (!r.ok) throw new Error(d.error || "");
        it.favorita = !!d.favorito;
        if (obtenerItems()[idx] === it) pintarFavorito(it);
        avisar(it.favorita ? "Guardada en tus favoritos" : "Quitada de tus favoritos");
      } catch (e) { HN.aviso("No se ha podido cambiar el favorito. Prueba otra vez en un momento."); }
    };
    const btnBorrar = document.getElementById("visor-borrar");
    if (btnBorrar) btnBorrar.onclick = async () => {
      const items = obtenerItems();
      const it = items[idx]; if (!it) return;
      if (!(await HN.confirmar(it.tipo === "video"
        ? "¿Enviar este vídeo a la papelera? Podrás recuperarlo desde «Papelera de fotos»."
        : "¿Enviar esta foto a la papelera? Podrás recuperarla desde «Papelera de fotos».",
        { titulo: "Enviar a la papelera", aceptar: "Sí, a la papelera", peligro: true }))) return;
      try {
        const r = await api(U("/foto/" + it.id + "/borrar"), { method: "POST" });
        if (!r.ok) throw new Error("no borrada");            // si el servidor dice que no, no se quita de la vista
        const celda = document.querySelector('.celda[data-id="' + it.id + '"]');
        if (celda) celda.remove();
        const pos = items.indexOf(it);
        if (pos >= 0) items.splice(pos, 1);
        if (op.alBorrar) op.alBorrar(it);
        avisar(it.tipo === "video" ? "Vídeo enviado a la papelera" : "Foto enviada a la papelera");
        if (items.length === 0) { cerrar(); return; }      // era la última: volver a la galería
        if (idx >= items.length) idx = items.length - 1;    // era el final: mostrar la anterior
        pintar();                                           // si no, se ve la SIGUIENTE (mismo idx)
      } catch (e) { HN.aviso("No se ha podido borrar. Prueba otra vez en un momento."); }
    };
    return { abrir, idActual: () => { const it = obtenerItems()[idx]; return it ? it.id : 0; } };
  }

  // ---------------------------------------------------------------------------------------
  // Modal para elegir álbum (añadir fotos). Se construye al vuelo.
  // ---------------------------------------------------------------------------------------
  async function elegirAlbum(ids, alTerminar) {
    if (!ids || !ids.length) return;
    let albumes = [];
    try {
      const r = await api(U("/api/albumes"));
      albumes = (await r.json()).albumes || [];
    } catch (e) { albumes = []; }

    const fondo = document.createElement("div");
    fondo.className = "visor"; fondo.style.background = "rgba(8,14,26,.8)";
    const caja = document.createElement("div");
    caja.style.cssText = "background:#fff;color:#15223b;max-width:420px;margin:auto;border-radius:14px;padding:22px;width:90%;align-self:center";
    caja.innerHTML = "<h2 style='margin-top:0'>Añadir a un álbum</h2>";
    const lista = document.createElement("div");
    lista.style.cssText = "display:flex;flex-direction:column;gap:8px;max-height:50vh;overflow:auto";

    function cerrar() { fondo.remove(); document.body.style.overflow = ""; }

    albumes.forEach((a) => {
      const b = document.createElement("button");
      b.className = "boton-sec"; b.textContent = a.nombre + " (" + a.num_fotos + ")";
      b.style.textAlign = "left";
      b.onclick = async () => {
        let bien = false;
        try {
          const r = await api(U("/api/albumes/" + a.id + "/fotos"), {
            method: "POST", headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ fotos: ids }),
          });
          bien = r.ok;
        } catch (e) {}
        if (!bien) { HN.aviso("No se han podido añadir al álbum. Prueba otra vez en un momento."); return; }
        cerrar();
        avisar(ids.length + (ids.length === 1 ? " foto añadida" : " fotos añadidas") + " a «" + a.nombre + "»");
        if (alTerminar) alTerminar();
      };
      lista.appendChild(b);
    });

    const nuevo = document.createElement("button");
    nuevo.className = "boton-grande"; nuevo.textContent = "➕ Crear álbum nuevo";
    nuevo.style.marginTop = "10px";
    nuevo.onclick = async () => {
      const nombre = await HN.pedir("¿Cómo quieres llamar al álbum nuevo?", { titulo: "Álbum nuevo", marcador: "Nombre del álbum", aceptar: "Crear" });
      if (!nombre) return;
      const r = await api(U("/api/albumes"), {
        method: "POST", headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ nombre: nombre }),
      });
      const d = await r.json();
      if (d.id) {
        await api(U("/api/albumes/" + d.id + "/fotos"), {
          method: "POST", headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ fotos: ids }),
        });
        cerrar();
        avisar("Álbum «" + nombre + "» creado con " + ids.length + (ids.length === 1 ? " foto" : " fotos"));
        if (alTerminar) alTerminar();
      } else {
        HN.aviso(d.error || "No se pudo crear el álbum");
      }
    };

    const cancelar = document.createElement("button");
    cancelar.className = "boton-sec"; cancelar.textContent = "Cancelar"; cancelar.style.marginTop = "6px";
    cancelar.onclick = cerrar;

    if (!albumes.length) {
      const p = document.createElement("p"); p.style.color = "#5b6b85";
      p.textContent = "Todavía no tienes álbumes.";
      caja.appendChild(p);
    }
    caja.appendChild(lista); caja.appendChild(nuevo); caja.appendChild(cancelar);
    fondo.appendChild(caja);
    fondo.addEventListener("click", (e) => { if (e.target === fondo) cerrar(); });
    document.body.appendChild(fondo);
    document.body.style.overflow = "hidden";
  }

  // Aviso breve («Foto enviada a la papelera»). Solo uno a la vez, y siempre por ENCIMA de lo que
  // haya pegado abajo (la barra de selección o el pie del visor), para que no tape los botones.
  let _aviso = null;
  function avisar(texto) {
    if (_aviso) _aviso.remove();
    const t = document.createElement("div");
    t.className = "aviso-flotante";
    t.setAttribute("role", "status");
    t.textContent = texto;
    let abajo = 24;
    const visor = document.getElementById("visor");
    const barra = document.getElementById("barra-seleccion");
    const pieVisor = visor && !visor.hidden ? visor.querySelector(".visor-pie") : null;
    if (pieVisor) abajo = pieVisor.offsetHeight + 14;
    else if (barra && !barra.hidden) abajo = barra.offsetHeight + 14;
    t.style.bottom = abajo + "px";
    document.body.appendChild(t);
    _aviso = t;
    setTimeout(() => { t.remove(); if (_aviso === t) _aviso = null; }, 3200);
  }

  // ---------------------------------------------------------------------------------------
  // Construcción de una celda de la cuadrícula.
  // ---------------------------------------------------------------------------------------
  function celda(it, alAbrir, alSeleccionar, estaSeleccionada, alPulsacionLarga) {
    const c = document.createElement("div");
    c.className = "celda";
    c.dataset.id = it.id;
    const img = document.createElement("img");
    img.loading = "lazy";
    img.src = U("/miniatura/" + it.id + "?t=rejilla");
    img.alt = "";
    c.appendChild(img);
    if (it.tipo === "video") {
      const m = document.createElement("span");
      m.className = "marca-video";
      m.textContent = "▶" + (it.duracion ? " " + segundos(it.duracion) : "");
      c.appendChild(m);
    }
    // La selección se marca con borde + una tilde (✓) sobre la foto (ver .celda.sel::after en el
    // CSS): se distingue por forma y no solo por color, pensando en el daltonismo.
    if (estaSeleccionada && estaSeleccionada()) c.classList.add("sel");
    c.addEventListener("click", (ev) => {
      if (modoSeleccion()) { alSeleccionar(it, c, ev); }
      else { alAbrir(it); }
    });
    // Pulsación larga en el móvil: empieza un rango («toca otra foto para marcar hasta ahí»).
    if (alPulsacionLarga) {
      let temp = null, movido = false, conDedo = false;
      // Con el dedo, la pulsación larga es nuestra (marcar un rango): que no salte además el menú
      // del navegador («Abrir imagen…»). Con el ratón, el botón derecho sigue como siempre.
      c.addEventListener("contextmenu", (e) => { if (conDedo) e.preventDefault(); });
      c.addEventListener("touchstart", () => {
        movido = false; conDedo = true;
        temp = setTimeout(() => { if (!movido) { temp = null; alPulsacionLarga(it, c); } }, 550);
      }, { passive: true });
      const cancelar = () => { movido = true; if (temp) { clearTimeout(temp); temp = null; } };
      c.addEventListener("touchmove", cancelar, { passive: true });
      c.addEventListener("touchend", () => { if (temp) { clearTimeout(temp); temp = null; } });
    }
    return c;
  }

  function segundos(s) {
    const m = Math.floor(s / 60), r = s % 60;
    return m + ":" + String(r).padStart(2, "0");
  }

  // Estado de selección compartido.
  let _modoSel = false;
  const seleccion = new Set();
  function modoSeleccion() { return _modoSel; }

  // =======================================================================================
  // PÁGINA: línea de tiempo (fotos)
  // =======================================================================================
  function iniciarTimeline() {
    const linea = document.getElementById("linea");
    const centinela = document.getElementById("centinela");
    const cargandoEl = document.getElementById("cargando");
    const recuentoEl = document.getElementById("recuento");
    // Si la página trae data-origen, la línea de tiempo se filtra a esa colección por procedencia
    // (es la MISMA vista, reutilizada). Sin data-origen, es toda la galería.
    const origen = principal.dataset.origen || "";
    const items = [];               // todas las fotos cargadas, en orden
    const grupos = {};              // dia -> elemento .rejilla
    const cabeceras = {};           // dia -> botón de selección de la cabecera
    const gruposMarcados = new Set(); // días marcados «entero»: sus fotos nuevas entran ya marcadas
    let cursor = "";
    let hayMas = true;
    let cargando = false;
    let modoTodo = false;           // «Seleccionar todo» activo: lo que se cargue entra marcado
    let anclaIdx = null;            // última foto marcada de una en una (para rango con Mayús/pulsación)
    let rangoPendiente = false;     // tras una pulsación larga: la próxima foto cierra el rango

    let total = parseInt(principal.dataset.total || "0", 10) || 0; // cuántas hay en toda la vista
    const vacioEl = document.getElementById("vacio-origen");

    const visor = crearVisor(() => items, {
      total: () => total,
      hayMas: () => hayMas,
      cargarMas: () => cargar(),
      alBorrar: (it) => {
        if (total > 0) total--;
        seleccion.delete(it.id);
        // Si el día se ha quedado sin fotos, fuera también su cabecera.
        const rej = grupos[it.dia];
        if (rej && !rej.querySelector(".celda")) {
          const grupo = rej.closest(".dia-grupo"); if (grupo) grupo.remove();
          delete grupos[it.dia]; delete cabeceras[it.dia]; gruposMarcados.delete(it.dia);
        }
        anclaIdx = null;
        actualizarRecuento();
        if (_modoSel) refrescar();
      },
    });

    function apiFotosUrl() {
      let u = "/api/fotos?cursor=" + encodeURIComponent(cursor) + "&limite=120";
      if (origen) u += "&origen=" + encodeURIComponent(origen);
      return U(u);
    }

    function cabeceraGrupo(dia) {
      const h = document.createElement("h2");
      h.className = "dia-cabecera";
      const btn = document.createElement("button");
      btn.type = "button";
      btn.className = "sel-grupo";
      btn.dataset.estado = "nada";
      btn.setAttribute("aria-pressed", "false");
      btn.setAttribute("aria-label", "Seleccionar todas las fotos de " + fechaDiaBonita(dia));
      const marca = document.createElement("span"); marca.className = "marca-grupo"; marca.setAttribute("aria-hidden", "true");
      const txt = document.createElement("span"); txt.className = "fecha-grupo"; txt.textContent = fechaDiaBonita(dia);
      btn.appendChild(marca); btn.appendChild(txt);
      btn.addEventListener("click", () => alternarGrupo(dia));
      h.appendChild(btn);
      cabeceras[dia] = btn;
      return h;
    }

    function anadirItems(nuevos) {
      nuevos.forEach((it) => {
        items.push(it);
        let rej = grupos[it.dia];
        if (!rej) {
          const grupo = document.createElement("section");
          grupo.className = "dia-grupo";
          rej = document.createElement("div");
          rej.className = "rejilla";
          grupo.appendChild(cabeceraGrupo(it.dia)); grupo.appendChild(rej);
          linea.appendChild(grupo);
          grupos[it.dia] = rej;
        }
        // Si estamos en «todo» o el día está marcado entero, la foto entra ya seleccionada.
        if (modoTodo || gruposMarcados.has(it.dia)) seleccion.add(it.id);
        rej.appendChild(celda(it,
          (x) => visor.abrir(items.indexOf(x)),
          (x, c, ev) => alSeleccionar(x, c, ev),
          () => seleccion.has(it.id),
          (x) => empezarRango(x)));
      });
      pintarCabeceras();
      actualizarRecuento();
    }

    function actualizarRecuento() {
      if (!recuentoEl) return;
      const n = Math.max(total, items.length);
      if (origen) {
        // Colección por origen: «41 fotos» (el total de verdad, no lo cargado hasta ahora).
        recuentoEl.textContent = n + (n === 1 ? " foto" : " fotos");
        if (vacioEl) vacioEl.hidden = n > 0 || hayMas;
      } else {
        // Toda la galería: el mismo texto que pinta el servidor, puesto al día tras borrar.
        recuentoEl.textContent = n === 0 ? "Aquí irán apareciendo tus fotos"
          : (n === 1 ? "1 recuerdo guardado" : n + " recuerdos guardados");
      }
    }

    let primera = true, enCurso = null;
    function cargar() {
      if (enCurso) return enCurso;            // ya hay una petición en marcha: se espera a esa
      if (!hayMas) return Promise.resolve();
      enCurso = cargarPagina().finally(() => { enCurso = null; });
      return enCurso;
    }
    async function cargarPagina() {
      cargando = true;
      cargandoEl.textContent = "Cargando…";
      cargandoEl.hidden = false;
      let bien = false;
      try {
        const r = await api(apiFotosUrl());
        if (!r.ok) throw new Error("respuesta " + r.status);
        const d = await r.json();
        if (primera) { primera = false; if (typeof d.total === "number" && d.total > 0) total = d.total; }
        hayMas = !!d.hay_mas;
        cursor = d.cursor || "";
        anadirItems(d.fotos || []);
        actualizarRecuento();
        bien = true;
      } catch (e) {
        console.error(e);
      } finally {
        cargando = false;
        cargandoEl.hidden = bien;
        // Si falla (sin conexión, sesión caducada…), se dice claro en vez de quedarse en blanco.
        if (!bien) cargandoEl.textContent = "No se han podido cargar las fotos. Comprueba la conexión y recarga la página.";
      }
    }

    // Scroll infinito.
    if ("IntersectionObserver" in window) {
      const obs = new IntersectionObserver((e) => { if (e[0].isIntersecting) cargar(); }, { rootMargin: "600px" });
      obs.observe(centinela);
    }
    cargar();

    // --- Selección (una a una, por grupos, por rango y todo) ---
    const barraSel = document.getElementById("barra-seleccion");
    const textoSel = document.getElementById("texto-seleccion");
    const btnSel = document.getElementById("btn-seleccionar");

    function marcarCelda(id, on) {
      const c = linea.querySelector('.celda[data-id="' + id + '"]');
      if (c) c.classList.toggle("sel", on);
    }

    const btnBorrarSel = document.getElementById("btn-borrar-sel");

    function refrescar() {
      textoSel.textContent = seleccion.size + (seleccion.size === 1 ? " seleccionada" : " seleccionadas");
      barraSel.hidden = !_modoSel;
      // Hueco al final de la página del alto de la barra, para que no tape las últimas fotos.
      document.body.style.paddingBottom = _modoSel ? barraSel.offsetHeight + "px" : "";
      if (btnBorrarSel) {
        btnBorrarSel.textContent = "🗑️ Borrar seleccionadas" + (seleccion.size ? " (" + seleccion.size + ")" : "");
        btnBorrarSel.disabled = seleccion.size === 0;
      }
      pintarCabeceras();
    }

    async function borrarSeleccionadas() {
      const ids = [...seleccion];
      if (!ids.length) { HN.aviso("Primero marca las fotos que quieras borrar."); return; }
      const n = ids.length;
      if (!(await HN.confirmar("¿Borrar " + n + (n === 1 ? " foto?" : " fotos?") +
          "\n\nIrán a la papelera de fotos; podrás recuperarlas desde allí.",
          { titulo: "Enviar a la papelera", aceptar: "Sí, a la papelera", peligro: true }))) return;
      try {
        const r = await api(U("/api/fotos/borrar"), {
          method: "POST", headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ fotos: ids }),
        });
        const d = await r.json();
        if (!r.ok) { HN.aviso("No se han podido borrar. Prueba otra vez en un momento."); return; }
        const b = d.borradas || n;
        avisar(b === 1 ? "1 foto enviada a la papelera" : b + " fotos enviadas a la papelera");
        setTimeout(() => location.reload(), 700);
      } catch (e) { HN.aviso("No se han podido borrar. Prueba otra vez en un momento."); }
    }

    function pintarCabeceras() {
      for (const dia in grupos) {
        const btn = cabeceras[dia]; if (!btn) continue;
        const celdas = grupos[dia].querySelectorAll(".celda");
        let sel = 0;
        celdas.forEach((c) => { if (seleccion.has(Number(c.dataset.id))) sel++; });
        const estado = celdas.length && sel === celdas.length ? "todo" : (sel > 0 ? "parte" : "nada");
        btn.dataset.estado = estado;
        btn.setAttribute("aria-pressed", estado === "todo" ? "true" : "false");
        btn.firstChild.textContent = estado === "todo" ? "✓" : (estado === "parte" ? "–" : "");
      }
    }

    function activarSeleccion() {
      if (_modoSel) return;
      _modoSel = true;
      if (btnSel) btnSel.textContent = "Terminar";
      barraSel.hidden = false;
    }

    function alSeleccionar(it, c, ev) {
      const idx = items.indexOf(it);
      // Rango: con Mayús+clic (PC) o tras una pulsación larga (móvil), desde el ancla hasta aquí.
      if (((ev && ev.shiftKey) || rangoPendiente) && anclaIdx !== null) {
        if (ev && ev.shiftKey && ev.preventDefault) ev.preventDefault();
        seleccionarRango(anclaIdx, idx);
        rangoPendiente = false;
        anclaIdx = idx;
        refrescar();
        return;
      }
      if (seleccion.has(it.id)) { seleccion.delete(it.id); c.classList.remove("sel"); }
      else { seleccion.add(it.id); c.classList.add("sel"); }
      anclaIdx = idx;
      refrescar();
    }

    function empezarRango(it) {
      activarSeleccion();
      anclaIdx = items.indexOf(it);
      rangoPendiente = true;
      if (!seleccion.has(it.id)) { seleccion.add(it.id); marcarCelda(it.id, true); }
      refrescar();
      avisar("Toca otra foto para marcar hasta ahí");
    }

    function seleccionarRango(a, b) {
      const lo = Math.min(a, b), hi = Math.max(a, b);
      for (let i = lo; i <= hi; i++) {
        const it = items[i]; if (!it) continue;
        seleccion.add(it.id); marcarCelda(it.id, true);
      }
    }

    function alternarGrupo(dia) {
      activarSeleccion();
      const celdas = [...grupos[dia].querySelectorAll(".celda")];
      const todos = celdas.length > 0 && celdas.every((c) => seleccion.has(Number(c.dataset.id)));
      if (todos) {
        gruposMarcados.delete(dia);
        celdas.forEach((c) => { seleccion.delete(Number(c.dataset.id)); c.classList.remove("sel"); });
      } else {
        gruposMarcados.add(dia);
        celdas.forEach((c) => { seleccion.add(Number(c.dataset.id)); c.classList.add("sel"); });
      }
      refrescar();
    }

    async function seleccionarTodo() {
      activarSeleccion();
      try {
        let u = "/api/fotos/ids"; if (origen) u += "?origen=" + encodeURIComponent(origen);
        const r = await api(U(u));
        if (!r.ok) throw new Error("respuesta " + r.status);
        const d = await r.json();
        (d.ids || []).forEach((id) => seleccion.add(Number(id)));
      } catch (e) {
        console.error(e);
        HN.aviso("No se han podido marcar todas. Comprueba la conexión y prueba otra vez.");
        return;
      }
      modoTodo = true;
      for (const dia in grupos) gruposMarcados.add(dia);
      linea.querySelectorAll(".celda").forEach((c) => { if (seleccion.has(Number(c.dataset.id))) c.classList.add("sel"); });
      refrescar();
    }

    function terminarSeleccion() {
      _modoSel = false;
      if (btnSel) btnSel.textContent = "Seleccionar";
      quitarTodo();
    }

    function quitarTodo() {
      modoTodo = false;
      gruposMarcados.clear();
      anclaIdx = null; rangoPendiente = false;
      seleccion.clear();
      linea.querySelectorAll(".celda.sel").forEach((c) => c.classList.remove("sel"));
      refrescar();
    }

    if (btnSel) btnSel.onclick = () => {
      _modoSel = !_modoSel;
      btnSel.textContent = _modoSel ? "Terminar" : "Seleccionar";
      barraSel.hidden = !_modoSel;
      if (!_modoSel) quitarTodo();
      refrescar();
    };
    const btnCancelar = document.getElementById("btn-cancelar-seleccion");
    if (btnCancelar) btnCancelar.onclick = () => terminarSeleccion();
    const btnTodo = document.getElementById("btn-sel-todo");
    if (btnTodo) btnTodo.onclick = () => seleccionarTodo();
    const btnNada = document.getElementById("btn-sel-nada");
    if (btnNada) btnNada.onclick = () => quitarTodo();
    const btnAnadir = document.getElementById("btn-anadir-album");
    if (btnAnadir) btnAnadir.onclick = () => {
      if (!seleccion.size) { HN.aviso("Primero toca las fotos que quieras."); return; }
      // Una vez añadidas al álbum, la selección ya ha cumplido: se cierra sola.
      elegirAlbum([...seleccion], terminarSeleccion);
    };
    if (btnBorrarSel) btnBorrarSel.onclick = () => borrarSeleccionadas();
  }

  // =======================================================================================
  // PÁGINA: álbum (ver fotos de un álbum, quitar, borrar álbum)
  // =======================================================================================
  async function iniciarAlbum() {
    const albumID = principal.dataset.album;
    const linea = document.getElementById("linea");
    const vacio = document.getElementById("album-vacio");
    const recuento = document.getElementById("recuento-album");
    const items = [];
    const visor = crearVisor(() => items);

    try {
      const r = await api(U("/api/albumes/" + albumID + "/fotos"));
      const d = await r.json();
      (d.fotos || []).forEach((it) => items.push(it));
    } catch (e) { console.error(e); }

    recuento.textContent = items.length + (items.length === 1 ? " foto" : " fotos");
    if (!items.length) { vacio.hidden = false; }
    items.forEach((it) => {
      linea.appendChild(celda(it,
        (x) => visor.abrir(items.indexOf(x)),
        (x, c) => { if (seleccion.has(x.id)) { seleccion.delete(x.id); c.classList.remove("sel"); } else { seleccion.add(x.id); c.classList.add("sel"); } actualizar(); },
        () => seleccion.has(it.id)));
    });

    const barraSel = document.getElementById("barra-seleccion");
    const textoSel = document.getElementById("texto-seleccion");
    const btnSel = document.getElementById("btn-seleccionar");
    function actualizar() { textoSel.textContent = seleccion.size + (seleccion.size === 1 ? " seleccionada" : " seleccionadas"); }
    if (btnSel) btnSel.onclick = () => { _modoSel = !_modoSel; btnSel.textContent = _modoSel ? "Terminar" : "Seleccionar para quitar"; barraSel.hidden = !_modoSel; };
    const btnCancelar = document.getElementById("btn-cancelar-seleccion");
    if (btnCancelar) btnCancelar.onclick = () => { _modoSel = false; btnSel.textContent = "Seleccionar para quitar"; barraSel.hidden = true; seleccion.clear(); linea.querySelectorAll(".sel").forEach(c => c.classList.remove("sel")); };
    const btnQuitar = document.getElementById("btn-quitar-album");
    if (btnQuitar) btnQuitar.onclick = async () => {
      if (!seleccion.size) { HN.aviso("Primero toca las fotos que quieras quitar."); return; }
      await api(U("/api/albumes/" + albumID + "/quitar"), {
        method: "POST", headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ fotos: [...seleccion] }),
      });
      location.reload();
    };
    const btnBorrar = document.getElementById("btn-borrar-album");
    if (btnBorrar) btnBorrar.onclick = async () => {
      if (!(await HN.confirmar("¿Borrar este álbum? Las fotos NO se borran, solo el álbum.",
        { titulo: "Borrar álbum", aceptar: "Sí, borrar el álbum", peligro: true }))) return;
      await api(U("/api/albumes/" + albumID + "/borrar"), { method: "POST" });
      location.href = U("/albumes");
    };
  }

  // =======================================================================================
  // PÁGINA: lista de álbumes
  // =======================================================================================
  async function iniciarAlbumes() {
    const rej = document.getElementById("rejilla-albumes");
    const sin = document.getElementById("sin-albumes");
    const btnNuevo = document.getElementById("btn-nuevo-album");

    async function cargar() {
      rej.innerHTML = "";
      let albumes = [];
      try { albumes = (await (await api(U("/api/albumes"))).json()).albumes || []; } catch (e) {}
      sin.hidden = albumes.length > 0;
      albumes.forEach((a) => {
        const carta = document.createElement("a");
        carta.className = "carta-album";
        carta.href = U("/album/" + a.id);
        const portada = document.createElement("div");
        portada.className = "portada";
        if (a.portada_id) {
          const img = document.createElement("img");
          img.loading = "lazy"; img.alt = ""; img.src = U("/miniatura/" + a.portada_id + "?t=rejilla");
          portada.appendChild(img);
        }
        const pie = document.createElement("div");
        pie.className = "pie-album";
        pie.innerHTML = "<b></b><span></span>";
        pie.querySelector("b").textContent = a.nombre;
        pie.querySelector("span").textContent = a.num_fotos + (a.num_fotos === 1 ? " foto" : " fotos");
        carta.appendChild(portada); carta.appendChild(pie);
        rej.appendChild(carta);
      });
    }
    if (btnNuevo) btnNuevo.onclick = async () => {
      const nombre = await HN.pedir("¿Cómo quieres llamar al álbum nuevo?", { titulo: "Álbum nuevo", marcador: "Nombre del álbum", aceptar: "Crear" });
      if (!nombre) return;
      const r = await api(U("/api/albumes"), {
        method: "POST", headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ nombre: nombre }),
      });
      const d = await r.json();
      if (d.error) { HN.aviso(d.error); return; }
      cargar();
    };
    cargar();
  }

  // =======================================================================================
  // PÁGINA: por origen (colecciones vivas por procedencia)
  // =======================================================================================
  async function iniciarOrigenes() {
    const rej = document.getElementById("rejilla-origenes");
    const sin = document.getElementById("sin-origenes");
    let lista = [];
    try { lista = (await (await api(U("/api/origenes"))).json()).colecciones || []; } catch (e) { console.error(e); }
    sin.hidden = lista.length > 0;
    lista.forEach((col) => {
      const carta = document.createElement("a");
      carta.className = "carta-album";
      carta.href = U("/origen?o=" + encodeURIComponent(col.origen));
      const portada = document.createElement("div");
      portada.className = "portada";
      if (col.portada_id) {
        const img = document.createElement("img");
        img.loading = "lazy"; img.alt = ""; img.src = U("/miniatura/" + col.portada_id + "?t=rejilla");
        portada.appendChild(img);
      }
      const pie = document.createElement("div");
      pie.className = "pie-album";
      pie.innerHTML = "<b></b><span></span>";
      pie.querySelector("b").textContent = col.origen;
      pie.querySelector("span").textContent = col.num_fotos + (col.num_fotos === 1 ? " foto" : " fotos");
      carta.appendChild(portada); carta.appendChild(pie);
      rej.appendChild(carta);
    });
  }

  // =======================================================================================
  // PÁGINA: subir
  // =======================================================================================
  function iniciarSubir() {
    const zona = document.getElementById("zona");
    const entrada = document.getElementById("entrada-ficheros");
    const btn = document.getElementById("btn-elegir");
    const lista = document.getElementById("lista-subida");
    const resumen = document.getElementById("resumen");
    const resumenTexto = document.getElementById("resumen-texto");
    const verFotos = document.getElementById("ver-fotos");

    let totalOk = 0, totalDup = 0, totalErr = 0, enCurso = 0, encolados = 0;

    btn.onclick = () => entrada.click();
    entrada.onchange = () => { encolar(entrada.files); entrada.value = ""; };

    ["dragenter", "dragover"].forEach((ev) => zona.addEventListener(ev, (e) => { e.preventDefault(); zona.classList.add("encima"); }));
    ["dragleave", "drop"].forEach((ev) => zona.addEventListener(ev, (e) => { e.preventDefault(); zona.classList.remove("encima"); }));
    zona.addEventListener("drop", (e) => { if (e.dataTransfer && e.dataTransfer.files) encolar(e.dataTransfer.files); });

    const cola = [];
    const MAX_PARALELO = 2;

    function encolar(ficheros) {
      resumen.hidden = false;
      for (const f of ficheros) {
        encolados++;
        const li = document.createElement("li");
        const nombre = document.createElement("span"); nombre.className = "nombre"; nombre.textContent = f.name;
        const prog = document.createElement("span"); prog.className = "barra-prog"; prog.innerHTML = "<i></i>";
        const estado = document.createElement("span"); estado.className = "estado"; estado.textContent = "en cola";
        li.appendChild(nombre); li.appendChild(prog); li.appendChild(estado);
        lista.appendChild(li);
        cola.push({ f, li, prog: prog.firstChild, estado });
      }
      actualizarResumen();
      bombear();
    }

    function bombear() {
      while (enCurso < MAX_PARALELO && cola.length) {
        const t = cola.shift();
        subirUno(t);
      }
    }

    function subirUno(t) {
      enCurso++;
      t.estado.textContent = "subiendo";
      const fd = new FormData();
      fd.append("lastmod", String(t.f.lastModified || 0));
      fd.append("fichero", t.f, t.f.name);
      const xhr = new XMLHttpRequest();
      xhr.open("POST", U("/api/subir"));
      xhr.setRequestHeader("X-CSRF-Token", CSRF);
      xhr.upload.onprogress = (e) => { if (e.lengthComputable) t.prog.style.width = Math.round(e.loaded / e.total * 100) + "%"; };
      xhr.onload = () => {
        enCurso--;
        let r = null;
        try { r = JSON.parse(xhr.responseText); } catch (e) {}
        const res = r && r.resultados && r.resultados[0];
        if (xhr.status === 200 && res && res.estado === "guardada") { t.prog.style.width = "100%"; t.estado.textContent = "✔ guardada"; t.estado.className = "estado estado-ok"; totalOk++; }
        else if (res && res.estado === "duplicada") { t.prog.style.width = "100%"; t.estado.textContent = "ya la tenías"; t.estado.className = "estado estado-dup"; totalDup++; }
        else { t.estado.textContent = "✕ " + ((res && res.error) || (r && r.error) || "no se ha podido subir"); t.estado.className = "estado estado-err"; totalErr++; }
        actualizarResumen();
        bombear();
      };
      xhr.onerror = () => { enCurso--; t.estado.textContent = "✕ sin conexión"; t.estado.className = "estado estado-err"; totalErr++; actualizarResumen(); bombear(); };
      xhr.send(fd);
    }

    function actualizarResumen() {
      const hechos = totalOk + totalDup + totalErr;
      let txt = "Subidas " + totalOk + " · ya tenías " + totalDup;
      if (totalErr) txt += " · errores " + totalErr;
      txt += "  (" + hechos + " de " + encolados + ")";
      resumenTexto.textContent = txt;
      verFotos.hidden = !(hechos === encolados && totalOk > 0);
    }
  }

  // ---------------------------------------------------------------------------------------
  if (pagina === "fotos") iniciarTimeline();
  else if (pagina === "album") iniciarAlbum();
  else if (pagina === "albumes") iniciarAlbumes();
  else if (pagina === "origenes") iniciarOrigenes();
  else if (pagina === "subir") iniciarSubir();
})();

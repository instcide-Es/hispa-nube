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
  function crearVisor(obtenerItems) {
    const visor = document.getElementById("visor");
    if (!visor) return null;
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
      const pos = items.length > 1 ? (idx + 1) + " de " + items.length : "";
      const f = it.tomada ? fechaHoraBonita(it.tomada) : "";
      fecha.textContent = pos && f ? pos + "  ·  " + f : (pos || f);
      descargar.href = U("/descargar/" + it.id);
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
    function mover(d) {
      const items = obtenerItems();
      const n = idx + d;
      if (n >= 0 && n < items.length) { idx = n; pintar(); }
    }

    document.getElementById("visor-cerrar").addEventListener("click", cerrar);
    document.getElementById("visor-ant").addEventListener("click", (e) => { e.stopPropagation(); mover(-1); });
    document.getElementById("visor-sig").addEventListener("click", (e) => { e.stopPropagation(); mover(1); });
    // Tocar el fondo (el propio visor o la zona oscura alrededor de la foto) cierra.
    visor.addEventListener("click", (e) => { if (e.target === visor) cerrar(); });
    medio.addEventListener("click", (e) => { if (e.target === medio) cerrar(); });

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
      tx += e.clientX - rx; ty += e.clientY - ry; rx = e.clientX; ry = e.clientY;
      limitarPan(); aplicarZoom();
    });
    window.addEventListener("mouseup", () => {
      if (!ratonArrastra) return;
      ratonArrastra = false; const el = medioActual(); if (el) el.style.cursor = "grab";
    });

    // Táctil: pellizco para acercar/alejar, arrastre de un dedo para desplazarse (ampliada) y
    // doble toque para acercar/volver. A 1x no interceptamos nada (el visor funciona igual).
    let distPrev = 0, pinchando = false, tocLastX = 0, tocLastY = 0, unDedo = false;
    let ultTap = 0, tapX = 0, tapY = 0, movioTap = false;
    const dist2 = (t) => {
      const dx = t[0].clientX - t[1].clientX, dy = t[0].clientY - t[1].clientY;
      return Math.hypot(dx, dy);
    };
    medio.addEventListener("touchstart", (e) => {
      if (e.touches.length === 2) {
        pinchando = true; distPrev = dist2(e.touches); e.preventDefault();
      } else if (e.touches.length === 1) {
        unDedo = true; movioTap = false;
        tocLastX = e.touches[0].clientX; tocLastY = e.touches[0].clientY;
      }
    }, { passive: false });
    medio.addEventListener("touchmove", (e) => {
      if (pinchando && e.touches.length === 2) {
        const d = dist2(e.touches);
        const mx = (e.touches[0].clientX + e.touches[1].clientX) / 2;
        const my = (e.touches[0].clientY + e.touches[1].clientY) / 2;
        if (distPrev > 0) zoomEn(d / distPrev, mx, my);
        distPrev = d; movioTap = true; e.preventDefault();
      } else if (unDedo && escala > 1 && e.touches.length === 1) {
        tx += e.touches[0].clientX - tocLastX; ty += e.touches[0].clientY - tocLastY;
        tocLastX = e.touches[0].clientX; tocLastY = e.touches[0].clientY;
        movioTap = true; limitarPan(); aplicarZoom(); e.preventDefault();
      }
    }, { passive: false });
    medio.addEventListener("touchend", (e) => {
      if (pinchando && e.touches.length < 2) { pinchando = false; if (escala <= 1) reiniciarZoom(); }
      if (unDedo && e.touches.length === 0) {
        unDedo = false;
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
    });
    if (btnAlbum) btnAlbum.onclick = () => { const it = obtenerItems()[idx]; if (it) elegirAlbum([it.id]); };

    // Favorito (marcar/desmarcar) y borrar (a la papelera) desde el visor.
    const btnFav = document.getElementById("visor-favorito");
    if (btnFav) btnFav.onclick = async () => {
      const it = obtenerItems()[idx]; if (!it) return;
      try {
        const r = await api(U("/foto/" + it.id + "/favorito"), { method: "POST" });
        const d = await r.json();
        btnFav.textContent = d.favorito ? "⭐ Favorita" : "☆ Favorito";
      } catch (e) { alert("No se pudo marcar como favorita"); }
    };
    const btnBorrar = document.getElementById("visor-borrar");
    if (btnBorrar) btnBorrar.onclick = async () => {
      const items = obtenerItems();
      const it = items[idx]; if (!it) return;
      if (!confirm("¿Enviar esta foto a la papelera? Podrás recuperarla desde «Papelera de fotos».")) return;
      try {
        await api(U("/foto/" + it.id + "/borrar"), { method: "POST" });
        const celda = document.querySelector('.celda[data-id="' + it.id + '"]');
        if (celda) celda.remove();
        items.splice(idx, 1);
        avisar("Foto enviada a la papelera");
        if (items.length === 0) { cerrar(); return; }      // era la última: volver a la galería
        if (idx >= items.length) idx = items.length - 1;    // era el final: mostrar la anterior
        pintar();                                           // si no, se ve la SIGUIENTE (mismo idx)
      } catch (e) { alert("No se pudo borrar"); }
    };
    return { abrir, idActual: () => { const it = obtenerItems()[idx]; return it ? it.id : 0; } };
  }

  // ---------------------------------------------------------------------------------------
  // Modal para elegir álbum (añadir fotos). Se construye al vuelo.
  // ---------------------------------------------------------------------------------------
  async function elegirAlbum(ids) {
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
        await api(U("/api/albumes/" + a.id + "/fotos"), {
          method: "POST", headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ fotos: ids }),
        });
        cerrar();
        avisar(ids.length + (ids.length === 1 ? " foto añadida" : " fotos añadidas") + " a «" + a.nombre + "»");
      };
      lista.appendChild(b);
    });

    const nuevo = document.createElement("button");
    nuevo.className = "boton-grande"; nuevo.textContent = "➕ Crear álbum nuevo";
    nuevo.style.marginTop = "10px";
    nuevo.onclick = async () => {
      const nombre = prompt("Nombre del álbum nuevo:");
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
      } else {
        alert(d.error || "No se pudo crear el álbum");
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

  function avisar(texto) {
    const t = document.createElement("div");
    t.textContent = texto;
    t.style.cssText = "position:fixed;left:50%;bottom:90px;transform:translateX(-50%);background:#0d47a1;color:#fff;padding:12px 18px;border-radius:12px;z-index:60;box-shadow:0 4px 14px rgba(0,0,0,.3);font-weight:600;max-width:90%";
    document.body.appendChild(t);
    setTimeout(() => t.remove(), 3000);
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
      let temp = null, movido = false;
      c.addEventListener("touchstart", () => {
        movido = false;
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

    const visor = crearVisor(() => items);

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
      if (!recuentoEl || !origen) return; // en /fotos lo pinta el servidor; aquí (colección) lo llevamos
      const n = items.length;
      recuentoEl.textContent = n + (n === 1 ? " foto" : " fotos") + (hayMas ? " o más" : "");
    }

    async function cargar() {
      if (cargando || !hayMas) return;
      cargando = true;
      cargandoEl.hidden = false;
      try {
        const r = await api(apiFotosUrl());
        const d = await r.json();
        anadirItems(d.fotos || []);
        cursor = d.cursor || "";
        hayMas = !!d.hay_mas;
        actualizarRecuento();
      } catch (e) {
        console.error(e);
      } finally {
        cargando = false;
        cargandoEl.hidden = true;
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
      if (btnBorrarSel) {
        btnBorrarSel.textContent = "🗑️ Borrar seleccionadas" + (seleccion.size ? " (" + seleccion.size + ")" : "");
        btnBorrarSel.disabled = seleccion.size === 0;
      }
      pintarCabeceras();
    }

    async function borrarSeleccionadas() {
      const ids = [...seleccion];
      if (!ids.length) { alert("Primero marca las fotos que quieras borrar."); return; }
      const n = ids.length;
      if (!confirm("¿Borrar " + n + (n === 1 ? " foto?" : " fotos?") +
          "\n\nIrán a la papelera de fotos; podrás recuperarlas desde allí.")) return;
      try {
        const r = await api(U("/api/fotos/borrar"), {
          method: "POST", headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ fotos: ids }),
        });
        const d = await r.json();
        if (!r.ok) { alert(d.error || "No se pudieron borrar."); return; }
        avisar((d.borradas || n) + " enviada(s) a la papelera");
        setTimeout(() => location.reload(), 700);
      } catch (e) { alert("No se pudieron borrar."); }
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
        const d = await (await api(U(u))).json();
        (d.ids || []).forEach((id) => seleccion.add(Number(id)));
      } catch (e) { console.error(e); }
      modoTodo = true;
      for (const dia in grupos) gruposMarcados.add(dia);
      linea.querySelectorAll(".celda").forEach((c) => { if (seleccion.has(Number(c.dataset.id))) c.classList.add("sel"); });
      refrescar();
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
    if (btnCancelar) btnCancelar.onclick = () => { _modoSel = false; if (btnSel) btnSel.textContent = "Seleccionar"; quitarTodo(); barraSel.hidden = true; };
    const btnTodo = document.getElementById("btn-sel-todo");
    if (btnTodo) btnTodo.onclick = () => seleccionarTodo();
    const btnNada = document.getElementById("btn-sel-nada");
    if (btnNada) btnNada.onclick = () => quitarTodo();
    const btnAnadir = document.getElementById("btn-anadir-album");
    if (btnAnadir) btnAnadir.onclick = () => {
      if (!seleccion.size) { alert("Primero toca las fotos que quieras."); return; }
      elegirAlbum([...seleccion]);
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
      if (!seleccion.size) { alert("Primero toca las fotos que quieras quitar."); return; }
      await api(U("/api/albumes/" + albumID + "/quitar"), {
        method: "POST", headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ fotos: [...seleccion] }),
      });
      location.reload();
    };
    const btnBorrar = document.getElementById("btn-borrar-album");
    if (btnBorrar) btnBorrar.onclick = async () => {
      if (!confirm("¿Borrar este álbum? Las fotos NO se borran, solo el álbum.")) return;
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
          img.loading = "lazy"; img.src = U("/miniatura/" + a.portada_id + "?t=rejilla");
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
      const nombre = prompt("Nombre del álbum nuevo:");
      if (!nombre) return;
      const r = await api(U("/api/albumes"), {
        method: "POST", headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ nombre: nombre }),
      });
      const d = await r.json();
      if (d.error) { alert(d.error); return; }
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
        else { t.estado.textContent = "✕ " + ((res && res.error) || "error"); t.estado.className = "estado estado-err"; totalErr++; }
        actualizarResumen();
        bombear();
      };
      xhr.onerror = () => { enCurso--; t.estado.textContent = "✕ error de red"; t.estado.className = "estado estado-err"; totalErr++; actualizarResumen(); bombear(); };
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

// Hispa Nube — interfaz de COMPARTIR (fase 3). Sencillo, sin dependencias, todo en español y con
// botones grandes (pensado para gente mayor). Cubre:
//   - el botón «Compartir» de un álbum o una foto (modal con enlace público y compartir con gente),
//   - la página «Compartido» (revocar enlaces y comparticiones),
//   - la página de un álbum «Compartido conmigo» (ver y, con permiso, editar),
//   - las galerías PÚBLICAS de los enlaces (sin cuenta), con visor y descarga si se permite.
"use strict";

(function () {
  const PREFIJO = (document.querySelector('meta[name="prefijo"]') || {}).content || "";
  const CSRF = (document.querySelector('meta[name="csrf"]') || {}).content || "";
  const U = (p) => PREFIJO + p;

  function api(url, opciones) {
    opciones = opciones || {};
    opciones.headers = Object.assign({ "X-CSRF-Token": CSRF }, opciones.headers || {});
    return fetch(url, opciones);
  }
  function postJSON(url, cuerpo) {
    return api(url, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(cuerpo || {}) });
  }
  function avisar(texto) {
    const t = document.createElement("div");
    t.textContent = texto;
    t.className = "aviso-flotante";
    document.body.appendChild(t);
    setTimeout(() => t.remove(), 3200);
  }
  const MESES = ["enero", "febrero", "marzo", "abril", "mayo", "junio", "julio", "agosto", "septiembre", "octubre", "noviembre", "diciembre"];
  function segundos(s) { const m = Math.floor(s / 60), r = s % 60; return m + ":" + String(r).padStart(2, "0"); }

  // ---------------------------------------------------------------------------------------
  // Modal genérico (caja blanca centrada sobre fondo oscuro).
  // ---------------------------------------------------------------------------------------
  function modal() {
    const fondo = document.createElement("div");
    fondo.className = "modal-fondo";
    const caja = document.createElement("div");
    caja.className = "modal-caja";
    fondo.appendChild(caja);
    function cerrar() { fondo.remove(); document.body.style.overflow = ""; }
    fondo.addEventListener("click", (e) => { if (e.target === fondo) cerrar(); });
    document.body.appendChild(fondo);
    document.body.style.overflow = "hidden";
    return { caja, cerrar };
  }

  // ---------------------------------------------------------------------------------------
  // Botón «Compartir» de un álbum o una foto → modal de compartir.
  // ---------------------------------------------------------------------------------------
  async function abrirCompartir(tipo, recursoId, titulo) {
    const m = modal();
    m.caja.innerHTML =
      '<h2>Compartir «' + escapar(titulo) + '»</h2>' +
      '<div class="comp-bloque">' +
      '  <h3>🔗 Enlace para cualquiera (sin cuenta)</h3>' +
      '  <label>Permiso' +
      '    <select id="comp-permiso-enl"><option value="ver">Solo ver</option><option value="descargar">Ver y descargar</option></select>' +
      '  </label>' +
      '  <label>Contraseña (opcional)<input type="text" id="comp-clave" autocomplete="off" placeholder="sin contraseña"></label>' +
      '  <label>Caduca en (días, 0 = nunca)<input type="number" id="comp-dias" min="0" value="0"></label>' +
      '  <button type="button" class="boton-grande" id="comp-crear-enl">Crear enlace</button>' +
      '  <div id="comp-enl-resultado" hidden><p class="sub">Copia este enlace y compártelo:</p>' +
      '    <div class="comp-url"><input type="text" id="comp-url" readonly><button type="button" class="boton-sec" id="comp-copiar">Copiar</button></div>' +
      '  </div>' +
      '</div>' +
      '<div class="comp-bloque">' +
      '  <h3>👥 Con alguien de la nube</h3>' +
      '  <label>Persona o grupo<select id="comp-destino"></select></label>' +
      '  <label>Permiso<select id="comp-permiso-usu"><option value="ver">Ver</option><option value="editar">Editar (añadir y quitar fotos)</option></select></label>' +
      '  <button type="button" class="boton-grande" id="comp-compartir">Compartir</button>' +
      '</div>' +
      '<button type="button" class="boton-sec" id="comp-cerrar">Cerrar</button>';

    m.caja.querySelector("#comp-cerrar").onclick = m.cerrar;

    // Crear enlace público.
    m.caja.querySelector("#comp-crear-enl").onclick = async () => {
      const permiso = m.caja.querySelector("#comp-permiso-enl").value;
      const clave = m.caja.querySelector("#comp-clave").value;
      const dias = parseInt(m.caja.querySelector("#comp-dias").value, 10) || 0;
      const r = await postJSON(U("/api/compartir/enlace"), { tipo: tipo, recurso_id: recursoId, permiso: permiso, clave: clave, caduca_dias: dias });
      const d = await r.json();
      if (!r.ok) { avisar(d.error || "No se pudo crear el enlace"); return; }
      const res = m.caja.querySelector("#comp-enl-resultado");
      res.hidden = false;
      m.caja.querySelector("#comp-url").value = d.url;
    };
    m.caja.querySelector("#comp-copiar").onclick = () => {
      const inp = m.caja.querySelector("#comp-url");
      inp.select();
      try { navigator.clipboard.writeText(inp.value); } catch (e) { document.execCommand("copy"); }
      avisar("Enlace copiado");
    };

    // Cargar destinos y compartir con usuario/grupo.
    const sel = m.caja.querySelector("#comp-destino");
    try {
      const d = await (await api(U("/api/compartir/destinos"))).json();
      const gu = document.createElement("optgroup"); gu.label = "Personas";
      (d.usuarios || []).forEach((u) => { const o = document.createElement("option"); o.value = "usuario:" + u.id; o.textContent = u.nombre; gu.appendChild(o); });
      const gg = document.createElement("optgroup"); gg.label = "Grupos";
      (d.grupos || []).forEach((g) => { const o = document.createElement("option"); o.value = "grupo:" + g.id; o.textContent = g.nombre; gg.appendChild(o); });
      if (gu.children.length) sel.appendChild(gu);
      if (gg.children.length) sel.appendChild(gg);
      if (!sel.children.length) { const o = document.createElement("option"); o.textContent = "(no hay nadie más)"; o.value = ""; sel.appendChild(o); }
    } catch (e) {}

    m.caja.querySelector("#comp-compartir").onclick = async () => {
      const v = sel.value;
      if (!v) { avisar("No hay nadie con quien compartir"); return; }
      const [dt, did] = v.split(":");
      const permiso = m.caja.querySelector("#comp-permiso-usu").value;
      const r = await postJSON(U("/api/compartir/usuario"), { tipo: tipo, recurso_id: recursoId, destino_tipo: dt, destino_id: parseInt(did, 10), permiso: permiso });
      const d = await r.json();
      if (!r.ok) { avisar(d.error || "No se pudo compartir"); return; }
      avisar("Compartido");
    };
  }
  window.abrirCompartir = abrirCompartir;

  function escapar(s) { const d = document.createElement("div"); d.textContent = s || ""; return d.innerHTML; }

  // ---------------------------------------------------------------------------------------
  // Visor sencillo reutilizable (recibe la lista de items y cómo obtener sus URLs).
  //   item: { id, tipo }
  //   urls(item) → { ver, descargar|null }
  // ---------------------------------------------------------------------------------------
  function crearVisor(items, urls) {
    const visor = document.getElementById("visor");
    if (!visor) return null;
    const medio = document.getElementById("visor-medio");
    const descargar = document.getElementById("visor-descargar");
    let idx = -1;
    function pintar() {
      const it = items[idx]; if (!it) return;
      const u = urls(it);
      medio.innerHTML = "";
      if (it.tipo === "video" && u.descargar) {
        const v = document.createElement("video"); v.controls = true; v.src = u.descargar; v.autoplay = true; medio.appendChild(v);
      } else {
        const img = document.createElement("img"); img.alt = ""; img.src = u.ver; medio.appendChild(img);
      }
      if (descargar) {
        if (u.descargar) { descargar.hidden = false; descargar.href = u.descargar; }
        else { descargar.hidden = true; }
      }
    }
    function abrir(i) { idx = i; visor.hidden = false; document.body.style.overflow = "hidden"; pintar(); }
    function cerrar() { visor.hidden = true; document.body.style.overflow = ""; medio.innerHTML = ""; }
    function mover(d) { const n = idx + d; if (n >= 0 && n < items.length) { idx = n; pintar(); } }
    document.getElementById("visor-cerrar").addEventListener("click", cerrar);
    const ant = document.getElementById("visor-ant"), sig = document.getElementById("visor-sig");
    if (ant) ant.addEventListener("click", (e) => { e.stopPropagation(); mover(-1); });
    if (sig) sig.addEventListener("click", (e) => { e.stopPropagation(); mover(1); });
    visor.addEventListener("click", (e) => { if (e.target === visor) cerrar(); });
    medio.addEventListener("click", (e) => { if (e.target === medio) cerrar(); });
    document.addEventListener("keydown", (e) => { if (visor.hidden) return; if (e.key === "Escape") cerrar(); else if (e.key === "ArrowLeft") mover(-1); else if (e.key === "ArrowRight") mover(1); });
    return { abrir };
  }

  // ---------------------------------------------------------------------------------------
  // Página: galería PÚBLICA de un álbum (enlace sin cuenta).
  // ---------------------------------------------------------------------------------------
  function iniciarPublicoAlbum(main) {
    const base = main.dataset.base;
    const puedeDescargar = main.dataset.descargar === "1";
    const celdas = Array.prototype.slice.call(document.querySelectorAll("#rejilla-publica .celda"));
    const items = celdas.map((c) => ({ id: c.dataset.id, tipo: c.dataset.video ? "video" : "foto" }));
    const urls = (it) => ({ ver: base + "/ver/" + it.id, descargar: puedeDescargar ? base + "/d/" + it.id : null });
    const visor = crearVisor(items, urls);
    celdas.forEach((c, i) => { c.addEventListener("click", (e) => { e.preventDefault(); if (visor) visor.abrir(i); }); });
  }

  // Página: foto PÚBLICA única.
  function iniciarPublicoFoto(main) {
    const base = main.dataset.base;
    const id = main.dataset.id;
    const puedeDescargar = main.dataset.descargar === "1";
    const btn = document.getElementById("pub-descargar");
    if (btn && puedeDescargar) { btn.href = base + "/d/" + id; btn.hidden = false; }
  }

  // ---------------------------------------------------------------------------------------
  // Página: «Compartido» (lo que yo comparto) → revocar.
  // ---------------------------------------------------------------------------------------
  function iniciarCompartido() {
    document.querySelectorAll("[data-revocar-enlace]").forEach((b) => {
      b.onclick = async () => {
        if (!(await HN.confirmar("¿Dejar de compartir este enlace? El que lo tenga dejará de poder abrirlo.", { titulo: "Dejar de compartir", aceptar: "Sí, revocar", peligro: true }))) return;
        const r = await api(U("/api/compartir/enlace/" + b.dataset.revocarEnlace + "/revocar"), { method: "POST" });
        if (r.ok) { const fila = b.closest(".fila-comp"); if (fila) fila.remove(); avisar("Enlace revocado"); }
        else { const d = await r.json().catch(() => ({})); avisar(d.error || "No se pudo revocar"); }
      };
    });
    document.querySelectorAll("[data-revocar-comparticion]").forEach((b) => {
      b.onclick = async () => {
        if (!(await HN.confirmar("¿Dejar de compartir con esta persona o grupo?", { titulo: "Dejar de compartir", aceptar: "Sí, revocar", peligro: true }))) return;
        const r = await api(U("/api/compartir/" + b.dataset.revocarComparticion + "/revocar"), { method: "POST" });
        if (r.ok) { const fila = b.closest(".fila-comp"); if (fila) fila.remove(); avisar("Compartición revocada"); }
        else { const d = await r.json().catch(() => ({})); avisar(d.error || "No se pudo revocar"); }
      };
    });
    document.querySelectorAll("[data-copiar]").forEach((b) => {
      b.onclick = () => { const inp = b.previousElementSibling; inp.select(); try { navigator.clipboard.writeText(inp.value); } catch (e) { document.execCommand("copy"); } avisar("Enlace copiado"); };
    });
  }

  // ---------------------------------------------------------------------------------------
  // Página: un álbum «Compartido conmigo» (ver y, con permiso, editar).
  // ---------------------------------------------------------------------------------------
  async function iniciarCompartidoAlbum(main) {
    const albumID = main.dataset.album;
    const puedeEditar = main.dataset.editar === "1";
    const linea = document.getElementById("linea");
    const vacio = document.getElementById("album-vacio");
    const recuento = document.getElementById("recuento-album");
    let items = [];
    const urls = (it) => ({ ver: U("/compartido/miniatura/" + it.id + "?t=grande"), descargar: U("/compartido/descargar/" + it.id) });
    const seleccion = new Set();

    async function cargar() {
      linea.innerHTML = ""; items = [];
      try { const d = await (await api(U("/api/compartido/album/" + albumID + "/fotos"))).json(); items = d.fotos || []; } catch (e) {}
      recuento.textContent = items.length + (items.length === 1 ? " foto" : " fotos");
      if (vacio) vacio.hidden = items.length > 0;
      const visor = crearVisor(items, urls);
      items.forEach((it, i) => {
        const c = document.createElement("div"); c.className = "celda"; c.dataset.id = it.id;
        const img = document.createElement("img"); img.loading = "lazy"; img.src = U("/compartido/miniatura/" + it.id + "?t=rejilla"); c.appendChild(img);
        if (it.tipo === "video") { const m = document.createElement("span"); m.className = "marca-video"; m.textContent = "▶" + (it.duracion ? " " + segundos(it.duracion) : ""); c.appendChild(m); }
        c.onclick = () => {
          if (window._modoQuitar) { if (seleccion.has(it.id)) { seleccion.delete(it.id); c.classList.remove("sel"); } else { seleccion.add(it.id); c.classList.add("sel"); } }
          else if (visor) visor.abrir(i);
        };
        linea.appendChild(c);
      });
    }
    await cargar();

    if (puedeEditar) {
      const btnQuitar = document.getElementById("btn-quitar-modo");
      const btnAplicar = document.getElementById("btn-quitar-aplicar");
      const btnAnadir = document.getElementById("btn-anadir-mias");
      if (btnQuitar) btnQuitar.onclick = () => { window._modoQuitar = !window._modoQuitar; btnQuitar.textContent = window._modoQuitar ? "Terminar" : "Quitar fotos"; if (btnAplicar) btnAplicar.hidden = !window._modoQuitar; if (!window._modoQuitar) { seleccion.clear(); linea.querySelectorAll(".sel").forEach(c => c.classList.remove("sel")); } };
      if (btnAplicar) btnAplicar.onclick = async () => {
        if (!seleccion.size) { avisar("Toca primero las fotos a quitar"); return; }
        const r = await postJSON(U("/api/compartido/album/" + albumID + "/quitar"), { fotos: [...seleccion] });
        if (r.ok) { seleccion.clear(); window._modoQuitar = false; btnQuitar.textContent = "Quitar fotos"; btnAplicar.hidden = true; cargar(); avisar("Fotos quitadas"); }
        else { avisar("No se pudo quitar"); }
      };
      if (btnAnadir) btnAnadir.onclick = () => abrirPicker(albumID, cargar);
    }
  }

  // Picker compacto: elige fotos PROPIAS (de tu línea de tiempo) para añadirlas al álbum compartido.
  async function abrirPicker(albumID, trasAnadir) {
    const m = modal();
    m.caja.innerHTML = '<h2>Añadir mis fotos</h2><p class="sub">Toca tus fotos para seleccionarlas.</p><div id="picker" class="rejilla picker"></div><div class="picker-pie"><button type="button" class="boton-grande" id="picker-anadir">Añadir las seleccionadas</button><button type="button" class="boton-sec" id="picker-cerrar">Cerrar</button></div>';
    const rej = m.caja.querySelector("#picker");
    const sel = new Set();
    try {
      const d = await (await api(U("/api/fotos?limite=120"))).json();
      (d.fotos || []).forEach((it) => {
        const c = document.createElement("div"); c.className = "celda"; const img = document.createElement("img"); img.loading = "lazy"; img.src = U("/miniatura/" + it.id + "?t=rejilla"); c.appendChild(img);
        c.onclick = () => { if (sel.has(it.id)) { sel.delete(it.id); c.classList.remove("sel"); } else { sel.add(it.id); c.classList.add("sel"); } };
        rej.appendChild(c);
      });
    } catch (e) {}
    m.caja.querySelector("#picker-cerrar").onclick = m.cerrar;
    m.caja.querySelector("#picker-anadir").onclick = async () => {
      if (!sel.size) { avisar("No has seleccionado fotos"); return; }
      const r = await postJSON(U("/api/compartido/album/" + albumID + "/anadir"), { fotos: [...sel] });
      const d = await r.json().catch(() => ({}));
      if (r.ok) { m.cerrar(); avisar(d.anadidas === 1 ? "1 foto añadida" : (d.anadidas || 0) + " fotos añadidas"); trasAnadir(); }
      else { avisar(d.error || "No se pudo añadir"); }
    };
  }

  // ---------------------------------------------------------------------------------------
  // Arranque según la página y los botones presentes.
  // ---------------------------------------------------------------------------------------
  const main = document.querySelector("main");
  const pagina = main ? main.dataset.pagina : "";
  if (pagina === "publico-album") iniciarPublicoAlbum(main);
  else if (pagina === "publico-foto") iniciarPublicoFoto(main);
  else if (pagina === "compartido") iniciarCompartido();
  else if (pagina === "compartido-album") iniciarCompartidoAlbum(main);

  // Botones «Compartir» (en álbum propio y foto propia).
  document.querySelectorAll("[data-compartir-tipo]").forEach((b) => {
    b.addEventListener("click", () => abrirCompartir(b.dataset.compartirTipo, parseInt(b.dataset.compartirId, 10), b.dataset.compartirTitulo || ""));
  });
})();

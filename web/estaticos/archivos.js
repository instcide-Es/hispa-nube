// Hispa Nube — gestor de ARCHIVOS (fase 4). Sin dependencias, todo en español y con botones
// grandes (gente mayor). Hace la subida con BARRA DE PROGRESO y REANUDABLE por trozos: calcula el
// sha256 del fichero (en trozos, sin cargarlo entero en memoria) para que el servidor sepa si ya
// lo tiene (no lo sube dos veces) y para poder reanudar si se corta la red.
"use strict";

(function () {
  const PREFIJO = (document.querySelector('meta[name="prefijo"]') || {}).content || "";
  const CSRF = (document.querySelector('meta[name="csrf"]') || {}).content || "";
  const U = (p) => PREFIJO + p;
  const TROZO = 8 * 1024 * 1024; // 8 MiB por trozo

  // --- Botón «Nueva carpeta»: muestra/oculta el formulario ---------------------------------
  const btnNueva = document.getElementById("btn-nueva-carpeta");
  const formNueva = document.getElementById("form-nueva-carpeta");
  if (btnNueva && formNueva) {
    btnNueva.addEventListener("click", () => {
      formNueva.hidden = !formNueva.hidden;
      if (!formNueva.hidden) { const i = formNueva.querySelector('input[name="nombre"]'); if (i) i.focus(); }
    });
  }

  // --- Subida ------------------------------------------------------------------------------
  const main = document.querySelector('main[data-pagina="archivos"]');
  if (!main) return; // en otras páginas (p. ej. carpeta compartida) la subida va por formulario normal
  const carpetaID = parseInt(main.dataset.carpeta || "0", 10) || 0;

  const entrada = document.getElementById("entrada-ficheros");
  const zona = document.getElementById("zona-soltar");
  const lista = document.getElementById("lista-subida");

  const abrir = () => entrada && entrada.click();
  ["btn-elegir-ficheros", "btn-elegir-ficheros-2"].forEach((id) => {
    const b = document.getElementById(id);
    if (b) b.addEventListener("click", abrir);
  });

  if (entrada) {
    entrada.addEventListener("change", () => { subirVarios(entrada.files); entrada.value = ""; });
  }
  if (zona) {
    ["dragenter", "dragover"].forEach((ev) => zona.addEventListener(ev, (e) => { e.preventDefault(); zona.classList.add("encima"); }));
    ["dragleave", "drop"].forEach((ev) => zona.addEventListener(ev, (e) => { e.preventDefault(); zona.classList.remove("encima"); }));
    zona.addEventListener("drop", (e) => { if (e.dataTransfer && e.dataTransfer.files) subirVarios(e.dataTransfer.files); });
  }

  let subiendo = false;
  async function subirVarios(ficheros) {
    if (!ficheros || !ficheros.length || subiendo) return;
    subiendo = true;
    let algunoOk = false;
    for (const f of ficheros) {
      try {
        const ok = await subirUno(f);
        algunoOk = algunoOk || ok;
      } catch (e) {
        // el estado ya se pinta dentro de subirUno
      }
    }
    subiendo = false;
    if (algunoOk) {
      // Recargar para ver la carpeta con los ficheros nuevos.
      setTimeout(() => location.reload(), 700);
    }
  }

  function filaSubida(nombre) {
    const li = document.createElement("li");
    li.innerHTML = '<span class="nombre"></span><span class="barra-prog"><i></i></span><span class="estado"></span>';
    li.querySelector(".nombre").textContent = nombre;
    lista.appendChild(li);
    return {
      prog: (frac) => { li.querySelector(".barra-prog > i").style.width = Math.round(frac * 100) + "%"; },
      estado: (txt, clase) => { const e = li.querySelector(".estado"); e.textContent = txt; e.className = "estado " + (clase || ""); },
    };
  }

  async function subirUno(file) {
    const ui = filaSubida(file.name);
    ui.estado("preparando…");
    let hash;
    try {
      hash = await sha256DeBlob(file, (frac) => ui.prog(frac * 0.25)); // el hash ocupa el primer 25%
    } catch (e) {
      ui.estado("error al leer", "estado-err");
      return false;
    }

    // Iniciar.
    let d;
    try {
      const r = await postJSON(U("/api/archivos/subida/iniciar"), {
        hash: hash, nombre: file.name, tamano: file.size, carpeta_id: carpetaID,
      });
      d = await r.json();
      if (!r.ok) { ui.estado(d.error || "error", "estado-err"); return false; }
    } catch (e) { ui.estado("error de red", "estado-err"); return false; }

    if (d.estado === "duplicado") { ui.prog(1); ui.estado("ya estaba", "estado-dup"); return true; }

    const subidaID = d.subida_id;
    let recibido = d.recibido || 0;

    // Enviar trozos desde «recibido» (reanuda si ya había parte subida).
    while (recibido < file.size) {
      const fin = Math.min(recibido + TROZO, file.size);
      const trozo = file.slice(recibido, fin);
      let rr, dd;
      try {
        rr = await fetch(U("/api/archivos/subida/" + encodeURIComponent(subidaID) + "?offset=" + recibido), {
          method: "PUT", headers: { "X-CSRF-Token": CSRF }, body: trozo,
        });
        dd = await rr.json().catch(() => ({}));
      } catch (e) { ui.estado("red interrumpida; reintenta", "estado-err"); return false; }
      if (rr.status === 409) {
        // El servidor dice desde dónde seguir (reanudar).
        recibido = dd.recibido || 0;
        continue;
      }
      if (!rr.ok) { ui.estado(dd.error || "error al subir", "estado-err"); return false; }
      recibido = dd.recibido || fin;
      ui.prog(0.25 + 0.7 * (recibido / Math.max(file.size, 1)));
    }

    // Completar (verifica hash y guarda).
    try {
      const r = await postJSON(U("/api/archivos/subida/" + encodeURIComponent(subidaID) + "/completar"), {
        carpeta_id: carpetaID, nombre: file.name,
      });
      const dc = await r.json().catch(() => ({}));
      if (!r.ok) { ui.estado(dc.error || "no se pudo guardar", "estado-err"); return false; }
    } catch (e) { ui.estado("error al terminar", "estado-err"); return false; }

    ui.prog(1);
    ui.estado("subido ✓", "estado-ok");
    return true;
  }

  function postJSON(url, cuerpo) {
    return fetch(url, {
      method: "POST",
      headers: { "X-CSRF-Token": CSRF, "Content-Type": "application/json" },
      body: JSON.stringify(cuerpo || {}),
    });
  }

  // --- SHA-256 en streaming (sin cargar el fichero entero en memoria) ----------------------
  async function sha256DeBlob(blob, prog) {
    const h = new Sha256();
    const total = blob.size;
    let leido = 0;
    while (leido < total) {
      const fin = Math.min(leido + TROZO, total);
      const buf = await blob.slice(leido, fin).arrayBuffer();
      h.update(new Uint8Array(buf));
      leido = fin;
      if (prog) prog(total ? leido / total : 1);
    }
    return h.hex();
  }

  // Implementación compacta y estándar de SHA-256 (FIPS 180-4), por bloques.
  const K = new Uint32Array([
    0x428a2f98, 0x71374491, 0xb5c0fbcf, 0xe9b5dba5, 0x3956c25b, 0x59f111f1, 0x923f82a4, 0xab1c5ed5,
    0xd807aa98, 0x12835b01, 0x243185be, 0x550c7dc3, 0x72be5d74, 0x80deb1fe, 0x9bdc06a7, 0xc19bf174,
    0xe49b69c1, 0xefbe4786, 0x0fc19dc6, 0x240ca1cc, 0x2de92c6f, 0x4a7484aa, 0x5cb0a9dc, 0x76f988da,
    0x983e5152, 0xa831c66d, 0xb00327c8, 0xbf597fc7, 0xc6e00bf3, 0xd5a79147, 0x06ca6351, 0x14292967,
    0x27b70a85, 0x2e1b2138, 0x4d2c6dfc, 0x53380d13, 0x650a7354, 0x766a0abb, 0x81c2c92e, 0x92722c85,
    0xa2bfe8a1, 0xa81a664b, 0xc24b8b70, 0xc76c51a3, 0xd192e819, 0xd6990624, 0xf40e3585, 0x106aa070,
    0x19a4c116, 0x1e376c08, 0x2748774c, 0x34b0bcb5, 0x391c0cb3, 0x4ed8aa4a, 0x5b9cca4f, 0x682e6ff3,
    0x748f82ee, 0x78a5636f, 0x84c87814, 0x8cc70208, 0x90befffa, 0xa4506ceb, 0xbef9a3f7, 0xc67178f2,
  ]);
  function rotr(x, n) { return (x >>> n) | (x << (32 - n)); }
  function Sha256() {
    this.h = new Uint32Array([0x6a09e667, 0xbb67ae85, 0x3c6ef372, 0xa54ff53a, 0x510e527f, 0x9b05688c, 0x1f83d9ab, 0x5be0cd19]);
    this.buf = new Uint8Array(128);
    this.bufLen = 0;
    this.total = 0; // bytes (JS number, seguro hasta ~9 PB)
    this.w = new Uint32Array(64);
  }
  Sha256.prototype._bloque = function (p, off) {
    const w = this.w;
    for (let i = 0; i < 16; i++) {
      w[i] = (p[off + 4 * i] << 24) | (p[off + 4 * i + 1] << 16) | (p[off + 4 * i + 2] << 8) | (p[off + 4 * i + 3]);
    }
    for (let i = 16; i < 64; i++) {
      const s0 = rotr(w[i - 15], 7) ^ rotr(w[i - 15], 18) ^ (w[i - 15] >>> 3);
      const s1 = rotr(w[i - 2], 17) ^ rotr(w[i - 2], 19) ^ (w[i - 2] >>> 10);
      w[i] = (w[i - 16] + s0 + w[i - 7] + s1) | 0;
    }
    let a = this.h[0], b = this.h[1], c = this.h[2], d = this.h[3], e = this.h[4], f = this.h[5], g = this.h[6], hh = this.h[7];
    for (let i = 0; i < 64; i++) {
      const S1 = rotr(e, 6) ^ rotr(e, 11) ^ rotr(e, 25);
      const ch = (e & f) ^ (~e & g);
      const t1 = (hh + S1 + ch + K[i] + w[i]) | 0;
      const S0 = rotr(a, 2) ^ rotr(a, 13) ^ rotr(a, 22);
      const maj = (a & b) ^ (a & c) ^ (b & c);
      const t2 = (S0 + maj) | 0;
      hh = g; g = f; f = e; e = (d + t1) | 0; d = c; c = b; b = a; a = (t1 + t2) | 0;
    }
    this.h[0] = (this.h[0] + a) | 0; this.h[1] = (this.h[1] + b) | 0; this.h[2] = (this.h[2] + c) | 0; this.h[3] = (this.h[3] + d) | 0;
    this.h[4] = (this.h[4] + e) | 0; this.h[5] = (this.h[5] + f) | 0; this.h[6] = (this.h[6] + g) | 0; this.h[7] = (this.h[7] + hh) | 0;
  };
  Sha256.prototype.update = function (data) {
    this.total += data.length;
    let p = 0;
    if (this.bufLen > 0) {
      const need = 64 - this.bufLen;
      const take = Math.min(need, data.length);
      this.buf.set(data.subarray(0, take), this.bufLen);
      this.bufLen += take; p = take;
      if (this.bufLen === 64) { this._bloque(this.buf, 0); this.bufLen = 0; }
    }
    for (; p + 64 <= data.length; p += 64) this._bloque(data, p);
    if (p < data.length) { this.buf.set(data.subarray(p), 0); this.bufLen = data.length - p; }
  };
  Sha256.prototype.hex = function () {
    const bl = this.bufLen;
    const tam = bl < 56 ? 64 : 128;
    const t = new Uint8Array(tam);
    t.set(this.buf.subarray(0, bl), 0);
    t[bl] = 0x80;
    const bits = this.total * 8;
    const hi = Math.floor(bits / 0x100000000);
    const lo = bits >>> 0;
    const dv = new DataView(t.buffer);
    dv.setUint32(tam - 8, hi >>> 0);
    dv.setUint32(tam - 4, lo >>> 0);
    for (let off = 0; off < tam; off += 64) this._bloque(t, off);
    let out = "";
    for (let i = 0; i < 8; i++) out += ("00000000" + (this.h[i] >>> 0).toString(16)).slice(-8);
    return out;
  };
})();

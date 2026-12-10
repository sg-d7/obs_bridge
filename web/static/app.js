"use strict";

// A felület állapota mindig a bridge által küldött állapotot tükrözi.
let state = { connected: false, scenes: [], programSceneUuid: "", inputs: [], stream: null, record: null };

const $ = (id) => document.getElementById(id);

// Lejárt vagy hiányzó munkamenetnél a belépési oldalra irányít.
function checkAuth(res) {
  if (res.status === 401) {
    location.href = "/login";
    return false;
  }
  return true;
}

// Élő frissítés: a bridge minden változáskor elküldi a teljes állapotot.
let events = null;
let retryTimer = null;

function connectEvents() {
  clearTimeout(retryTimer);
  events = new EventSource("/api/events");
  events.addEventListener("state", (e) => render(JSON.parse(e.data)));
  events.addEventListener("error", async () => {
    // Az EventSource magától újracsatlakozik, ha teheti; ha végleg lezárta
    // (pl. 401 miatt), megnézzük, miért, és mi indítjuk újra.
    showBridgeDown();
    if (events.readyState !== EventSource.CLOSED) return;
    try {
      const res = await fetch("/api/state", { cache: "no-store" });
      if (!checkAuth(res)) return;
    } catch {
      // a bridge nem érhető el; később újrapróbáljuk
    }
    retryTimer = setTimeout(connectEvents, 3000);
  });
}

function showBridgeDown() {
  render({ ...state, connected: false, error: "A bridge nem érhető el, újrakapcsolódás…" });
}

async function setScene(uuid) {
  try {
    const res = await fetch("/api/scene", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ sceneUuid: uuid }),
    });
    if (!checkAuth(res)) return;
    const body = await res.json();
    if (!res.ok) {
      showToast(body.error || "A jelenetváltás sikertelen.");
      return;
    }
    render(body);
  } catch {
    showToast("A bridge nem érhető el.");
  }
}

function render(next) {
  state = next;
  receivedAt = performance.now();

  // Beállított OBS cím nélkül nincs mit vezérelni: irány a Beállítások oldal.
  if (state.errorCode === "not_configured") {
    location.href = "/beallitasok";
    return;
  }

  const conn = $("conn");
  conn.textContent = state.connected ? "OBS kapcsolódva" : "Nincs OBS kapcsolat";
  conn.className = "conn " + (state.connected ? "ok" : "down");

  const banner = $("banner");
  banner.hidden = state.connected;
  banner.textContent = state.connected ? "" : state.error || "Nincs kapcsolat az OBS-hez.";

  $("restart").hidden = !state.restartRequired;
  renderItems();
  renderInputs();
  renderOutput("stream", state.stream);
  renderOutput("record", state.record);

  const program = state.scenes.find((s) => s.uuid === state.programSceneUuid);
  $("program-name").textContent = state.connected && program ? program.name : "—";

  // Stúdió módban a jelenetgomb az előnézetet állítja, és az „Átmenet” gomb küldi élőbe.
  const studio = state.connected && state.studioMode;
  $("studio-label").hidden = !studio;
  const transition = $("transition");
  transition.hidden = !studio;
  transition.disabled = !state.connected;

  const grid = $("scenes");
  grid.replaceChildren(
    // Az elrejtett jelenetek nem jelennek meg; az élő jelenet neve fent ettől még látszik.
    ...state.scenes.filter((scene) => !scene.hidden).map((scene) => {
      const btn = document.createElement("button");
      btn.type = "button";
      btn.textContent = scene.name;
      btn.disabled = !state.connected;
      if (scene.uuid === state.programSceneUuid) {
        btn.classList.add("live");
        btn.setAttribute("aria-current", "true");
      }
      if (studio && scene.uuid === state.previewSceneUuid) {
        btn.classList.add("preview");
      }
      btn.addEventListener("click", () => setScene(scene.uuid));
      return btn;
    }),
  );
}

// --- Stream és felvétel ---

const OUTPUTS = {
  stream: { start: "Stream indítása", stop: "Stream leállítása", live: "ÉLŐ", confirm: "Biztosan leállítod a streamet?" },
  record: { start: "Felvétel indítása", stop: "Felvétel leállítása", live: "FELVÉTEL", confirm: "Biztosan leállítod a felvételt?" },
};

// receivedAt: mikor érkezett az utolsó állapot; az időtartamot ehhez képest
// léptetjük helyben, a bridge pedig időnként szinkronizálja.
let receivedAt = performance.now();

function outputDuration(out) {
  if (!out || !out.active) return 0;
  if (out.paused) return out.durationMs; // szüneteltetve nem lép
  return out.durationMs + (performance.now() - receivedAt);
}

function formatDuration(ms) {
  const total = Math.floor(ms / 1000);
  const pad = (n) => String(n).padStart(2, "0");
  return `${pad(Math.floor(total / 3600))}:${pad(Math.floor(total / 60) % 60)}:${pad(total % 60)}`;
}

function renderOutput(name, out) {
  const el = $(name);
  const text = OUTPUTS[name];
  const active = state.connected && out && out.active;
  el.classList.toggle("active", !!active);
  const paused = active && out.paused;
  el.classList.toggle("paused", !!paused);
  el.querySelector('[data-role="status"]').textContent =
    !state.connected ? "—" : paused ? "SZÜNETEL" : active ? text.live : "Leállítva";
  el.querySelector('[data-role="time"]').textContent = active ? formatDuration(outputDuration(out)) : "";
  const btn = el.querySelector('[data-role="toggle"]');
  btn.textContent = active ? text.stop : text.start;
  btn.disabled = !state.connected;

  if (name === "record") {
    const pauseBtn = el.querySelector('[data-role="pause"]');
    pauseBtn.hidden = !active;
    pauseBtn.textContent = paused ? "Folytatás" : "Szünet";
    pauseBtn.disabled = !state.connected;
    // A fájlnév felvétel közben és leállítás után is látszik, a következő indításig.
    const file = el.querySelector('[data-role="file"]');
    const showFile = state.connected && out && (active || out.fileName);
    file.textContent = showFile ? out.fileName || "—" : "";
  }
}

async function sendOutputAction(name, action) {
  try {
    const res = await fetch("/api/" + name, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ action }),
    });
    if (!checkAuth(res)) return;
    const body = await res.json();
    if (!res.ok) {
      showToast(body.error || "A művelet sikertelen.");
      return;
    }
    render(body);
  } catch {
    showToast("A bridge nem érhető el.");
  }
}

async function toggleOutput(name) {
  const out = state[name];
  const action = out && out.active ? "stop" : "start";
  if (action === "stop" && !confirm(OUTPUTS[name].confirm)) return;
  await sendOutputAction(name, action);
}

for (const name of Object.keys(OUTPUTS)) {
  $(name).querySelector('[data-role="toggle"]').addEventListener("click", () => toggleOutput(name));
}
// Szüneteltetés és folytatás: megerősítés nélkül (K7.5).
$("record").querySelector('[data-role="pause"]').addEventListener("click", () =>
  sendOutputAction("record", state.record && state.record.paused ? "resume" : "pause"),
);

// Az időtartam másodpercenkénti frissítése.
setInterval(() => {
  for (const name of Object.keys(OUTPUTS)) {
    const out = state[name];
    if (state.connected && out && out.active) {
      $(name).querySelector('[data-role="time"]').textContent = formatDuration(outputDuration(out));
    }
  }
}, 1000);

$("transition").addEventListener("click", async () => {
  try {
    const res = await fetch("/api/transition", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: "{}",
    });
    if (!checkAuth(res)) return;
    const body = await res.json();
    if (!res.ok) {
      showToast(body.error || "Az átmenet sikertelen.");
      return;
    }
    render(body);
  } catch {
    showToast("A bridge nem érhető el.");
  }
});

// --- Jelenetelemek ---

function renderItems() {
  const items = state.connected ? state.items || [] : [];
  const scene = state.scenes.find((s) => s.uuid === state.itemsSceneUuid);
  $("items-scene").textContent = state.connected && scene ? "· " + scene.name : "";
  $("items-empty").hidden = !state.connected || items.length > 0;

  $("items").replaceChildren(
    ...items.map((item) => {
      const label = document.createElement("label");
      label.className = "item-row" + (item.group ? " in-group" : "") + (item.isGroup ? " group" : "");

      const name = document.createElement("span");
      name.className = "item-name";
      name.textContent = item.name;

      const toggle = document.createElement("input");
      toggle.type = "checkbox";
      toggle.className = "switch";
      toggle.checked = item.enabled;
      toggle.setAttribute("aria-label", `${item.name} látható`);
      toggle.addEventListener("change", async () => {
        try {
          const res = await fetch("/api/sceneitem", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({
              sceneUuid: state.itemsSceneUuid,
              groupName: item.group || "",
              sceneItemId: item.sceneItemId,
              enabled: toggle.checked,
            }),
          });
          if (!checkAuth(res)) return;
          const body = await res.json();
          if (!res.ok) {
            showToast(body.error || "A láthatóság módosítása sikertelen.");
            toggle.checked = item.enabled; // vissza a valós állapotra
            return;
          }
          render(body);
        } catch {
          showToast("A bridge nem érhető el.");
          toggle.checked = item.enabled;
        }
      });

      label.append(name, toggle);
      return label;
    }),
  );
}

// --- Audio ---

// A csúszka −60…0 dB; a legalsó állás −100 dB-t (gyakorlatilag csend) jelent.
const SLIDER_MIN_DB = -60;
const SILENCE_DB = -100;

function sliderToDb(v) {
  const db = Number(v);
  return db <= SLIDER_MIN_DB ? SILENCE_DB : db;
}

function dbToSlider(db) {
  return Math.max(SLIDER_MIN_DB, Math.min(0, db));
}

function formatDb(db) {
  return db <= SLIDER_MIN_DB ? "−∞ dB" : `${db.toFixed(1).replace("-", "−")} dB`;
}

// A húzás alatt álló csúszkákat a beérkező állapot nem írja felül.
const dragging = new Set();
const inputRows = new Map(); // uuid → sor elemei

async function postInput(path, payload) {
  try {
    const res = await fetch(path, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(payload),
    });
    if (!checkAuth(res)) return;
    if (!res.ok) {
      const body = await res.json().catch(() => ({}));
      showToast(body.error || "A művelet sikertelen.");
    }
  } catch {
    showToast("A bridge nem érhető el.");
  }
}

function createInputRow(uuid) {
  const row = document.createElement("div");
  row.className = "input-row";

  const name = document.createElement("span");
  name.className = "input-name";

  const mute = document.createElement("button");
  mute.type = "button";
  mute.className = "mute";
  mute.addEventListener("click", () => {
    const input = state.inputs.find((i) => i.uuid === uuid);
    if (input) postInput("/api/input/mute", { inputUuid: uuid, muted: !input.muted });
  });

  const slider = document.createElement("input");
  slider.type = "range";
  slider.min = String(SLIDER_MIN_DB);
  slider.max = "0";
  slider.step = "0.5";
  slider.setAttribute("aria-label", "Hangerő");

  const value = document.createElement("span");
  value.className = "input-db";

  // Húzás közben legfeljebb 10 kérés másodpercenként, elengedéskor a végső érték.
  let lastSent = 0;
  let pending = null;
  const send = () => {
    lastSent = performance.now();
    pending = null;
    postInput("/api/input/volume", { inputUuid: uuid, volumeDb: sliderToDb(slider.value) });
  };
  slider.addEventListener("pointerdown", () => dragging.add(uuid));
  // Ha a felhasználó csak megérinti a csúszkát, "change" nem jön: elengedéskor
  // a tiltást mindenképp feloldjuk.
  const release = () => setTimeout(() => dragging.delete(uuid), 300);
  slider.addEventListener("pointerup", release);
  slider.addEventListener("pointercancel", release);
  slider.addEventListener("input", () => {
    dragging.add(uuid);
    value.textContent = formatDb(sliderToDb(slider.value));
    const wait = 100 - (performance.now() - lastSent);
    if (wait <= 0) send();
    else if (!pending) pending = setTimeout(send, wait);
  });
  slider.addEventListener("change", () => {
    clearTimeout(pending);
    send();
    dragging.delete(uuid);
  });

  row.append(name, mute, slider, value);
  return { row, name, mute, slider, value };
}

function renderInputs() {
  const list = $("inputs");
  const inputs = state.connected ? (state.inputs || []).filter((i) => !i.hidden) : [];
  $("inputs-empty").hidden = !state.connected || inputs.length > 0;

  const seen = new Set();
  const rows = inputs.map((input) => {
    seen.add(input.uuid);
    let r = inputRows.get(input.uuid);
    if (!r) {
      r = createInputRow(input.uuid);
      inputRows.set(input.uuid, r);
    }
    r.name.textContent = input.name;
    r.mute.textContent = input.muted ? "Némítva" : "Némítás";
    r.mute.classList.toggle("muted", input.muted);
    r.mute.setAttribute("aria-pressed", String(input.muted));
    r.row.classList.toggle("muted", input.muted);
    if (!dragging.has(input.uuid)) {
      r.slider.value = String(dbToSlider(input.volumeDb));
      r.value.textContent = formatDb(input.volumeDb);
    }
    return r.row;
  });
  for (const uuid of inputRows.keys()) {
    if (!seen.has(uuid)) inputRows.delete(uuid);
  }
  list.replaceChildren(...rows);
}

let toastTimer;
function showToast(msg) {
  const toast = $("toast");
  toast.textContent = msg;
  toast.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => (toast.hidden = true), 4000);
}

$("logout").addEventListener("click", async () => {
  if (events) events.close();
  try {
    await fetch("/logout", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: "{}",
    });
  } finally {
    location.href = "/login";
  }
});

connectEvents();

"use strict";

const $ = (id) => document.getElementById(id);
const form = $("obs-form");

let settings = null; // a legutóbb betöltött beállítások
let liveState = null; // az élő állapot (jelenetek, audio források)
let hiddenDirty = false; // az elrejtés jelölőit a felhasználó módosította

function checkAuth(res) {
  if (res.status === 401) {
    location.href = "/login";
    return false;
  }
  return true;
}

async function saveSettings(payload) {
  const res = await fetch("/api/settings", {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });
  if (!checkAuth(res)) return null;
  const body = await res.json();
  if (!res.ok) throw new Error(body.error || "A mentés sikertelen.");
  return body;
}

function applySettings(next) {
  settings = next;
  form.obsAddress.value = next.obsAddress;
  form.obsPassword.value = "";
  $("password-hint").textContent = next.obsPasswordSet
    ? "Van mentett jelszó. Hagyd üresen, ha nem akarod megváltoztatni."
    : "Nincs mentett jelszó. Ha az OBS-ben ki van kapcsolva a hitelesítés, hagyd üresen.";

  const server = $("server-form");
  server.port.value = next.port;
  server.tlsCertFile.value = next.tlsCertFile;
  server.tlsKeyFile.value = next.tlsKeyFile;
  updatePortWarning();
  $("restart").hidden = !next.restartRequired;

  hiddenDirty = false;
  renderHidden();
}

async function loadSettings() {
  const res = await fetch("/api/settings", { cache: "no-store" });
  if (!checkAuth(res)) return;
  applySettings(await res.json());
}

function showMessage(el, msg, isError) {
  el.textContent = msg;
  el.className = "form-message" + (isError ? " error" : "");
  el.hidden = false;
}

// submitForm egységesen kezeli a gomb tiltását és a hibaüzenetet.
function submitForm(formEl, messageEl, action) {
  formEl.addEventListener("submit", async (event) => {
    event.preventDefault();
    const button = formEl.querySelector("button[type=submit]");
    button.disabled = true;
    try {
      const msg = await action();
      if (msg) showMessage(messageEl, msg, false);
    } catch (err) {
      showMessage(messageEl, err instanceof TypeError ? "A bridge nem érhető el." : err.message, true);
    } finally {
      button.disabled = false;
    }
  });
}

// --- OBS kapcsolat ---

submitForm(form, $("form-message"), async () => {
  const body = await saveSettings({
    obsAddress: form.obsAddress.value.trim(),
    obsPassword: form.obsPassword.value,
  });
  if (!body) return null;
  applySettings(body);
  return "Mentve. Csatlakozás az OBS-hez…";
});

// --- Elrejtés ---

const hiddenForm = $("hidden-form");

// A lista az OBS aktuális jeneteit és forrásait mutatja, valamint a mentett,
// de jelenleg nem létező UUID-kat (hogy azok se vesszenek el mentéskor).
function checkboxList(container, items, hiddenList) {
  // Ha a felhasználó már bejelölt valamit, azt nem írjuk felül.
  const checked = new Set(
    hiddenDirty
      ? [...container.querySelectorAll("input:checked")].map((c) => c.value)
      : hiddenList,
  );
  const known = new Set(items.map((i) => i.uuid));
  const rows = items.map((item) => [item.uuid, item.name]);
  for (const uuid of hiddenList) {
    if (!known.has(uuid)) rows.push([uuid, "(nem található az OBS-ben)"]);
  }
  container.replaceChildren(
    ...rows.map(([uuid, name]) => {
      const label = document.createElement("label");
      const box = document.createElement("input");
      box.type = "checkbox";
      box.value = uuid;
      box.checked = checked.has(uuid);
      box.addEventListener("change", () => (hiddenDirty = true));
      label.append(box, document.createTextNode(name));
      return label;
    }),
  );
}

function renderHidden() {
  if (!settings) return;
  const connected = liveState && liveState.connected;
  $("hidden-offline").hidden = !!connected;
  checkboxList($("hidden-scenes"), connected ? liveState.scenes : [], settings.hiddenScenes);
  checkboxList($("hidden-inputs"), connected ? liveState.inputs || [] : [], settings.hiddenInputs);
}

const checkedValues = (id) => [...$(id).querySelectorAll("input:checked")].map((c) => c.value);

submitForm(hiddenForm, hiddenForm.querySelector("[data-role=message]"), async () => {
  const body = await saveSettings({
    hiddenScenes: checkedValues("hidden-scenes"),
    hiddenInputs: checkedValues("hidden-inputs"),
  });
  if (!body) return null;
  applySettings(body);
  return "Mentve.";
});

// --- Jelszócsere ---

const passwordForm = $("password-form");
submitForm(passwordForm, passwordForm.querySelector("[data-role=message]"), async () => {
  if (passwordForm.newPassword.value !== passwordForm.newPassword2.value) {
    throw new Error("A két új jelszó nem egyezik.");
  }
  const res = await fetch("/api/settings/password", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({
      currentPassword: passwordForm.currentPassword.value,
      newPassword: passwordForm.newPassword.value,
    }),
  });
  if (!checkAuth(res)) return null;
  const body = await res.json();
  if (!res.ok) throw new Error(body.error || "A jelszócsere sikertelen.");
  passwordForm.reset();
  return "A jelszó megváltozott. A többi eszköz kijelentkezett.";
});

// --- Port és tanúsítvány ---

const serverForm = $("server-form");

function updatePortWarning() {
  const port = Number(serverForm.port.value);
  $("port-warning").hidden = !settings || port === settings.runningPort;
}
serverForm.port.addEventListener("input", updatePortWarning);

submitForm(serverForm, serverForm.querySelector("[data-role=message]"), async () => {
  const body = await saveSettings({
    port: Number(serverForm.port.value),
    tlsCertFile: serverForm.tlsCertFile.value.trim(),
    tlsKeyFile: serverForm.tlsKeyFile.value.trim(),
  });
  if (!body) return null;
  applySettings(body);
  return body.restartRequired ? "Mentve. Indítsd újra a bridge-et." : "Mentve.";
});

// --- Élő állapot: kapcsolat, jelenetek és források ---

function renderConnection(state) {
  liveState = state;
  const conn = $("conn");
  conn.textContent = state.connected ? "OBS kapcsolódva" : "Nincs OBS kapcsolat";
  conn.className = "conn " + (state.connected ? "ok" : "down");
  const banner = $("banner");
  banner.hidden = state.connected;
  banner.textContent = state.connected ? "" : state.error || "Nincs kapcsolat az OBS-hez.";
  $("restart").hidden = !state.restartRequired;
  renderHidden();
}

function connectEvents() {
  const events = new EventSource("/api/events");
  events.addEventListener("state", (e) => renderConnection(JSON.parse(e.data)));
  events.addEventListener("error", async () => {
    if (events.readyState !== EventSource.CLOSED) return;
    try {
      const res = await fetch("/api/state", { cache: "no-store" });
      if (!checkAuth(res)) return;
    } catch {
      // a bridge nem érhető el; később újrapróbáljuk
    }
    setTimeout(connectEvents, 3000);
  });
}

loadSettings();
connectEvents();

// The window of Retyc Desktop. It renders the View the agent sends (every
// text comes from Go, internal/ui/view.go) and sends back the actions.
import { Call, Events } from "/wails/runtime.js";
import { createSettings } from "./settings.js";
import { createTransfer } from "./transfer.js";
import { createSent } from "./sent.js";
import { createReceived } from "./received.js";

const bridge = "github.com/retyc/retyc-desktop/internal/ui.Bridge";
const call = (method, ...args) => Call.ByName(`${bridge}.${method}`, ...args);

const $ = (id) => document.getElementById(id);
const card = $("card");
const settingsCard = $("settings");
const passphrase = $("passphrase");
const settings = createSettings(call);
const transferCard = $("transfer");
const transfer = createTransfer(call);
const sentCard = $("sent");
const sent = createSent(call);
const receivedCard = $("received");
const received = createReceived(call, renderButtons);
let current = null;

function render(view) {
  if (!view) return;
  // An older view (the answer to the first request, overtaken by an event)
  // is dropped.
  if (current && view.seq < current.seq) return;
  const screenChanged = !current || current.screen !== view.screen || current.title !== view.title;
  current = view;
  document.documentElement.lang = view.lang;
  transfer.follow(view.draft);

  // The settings screen keeps what is being typed: it is drawn once, when
  // it opens.
  const inSettings = view.screen === "settings";
  const inTransfer = view.screen === "transfer";
  settingsCard.hidden = !inSettings;
  const inSent = view.screen === "sent";
  transferCard.hidden = !inTransfer;
  sentCard.hidden = !inSent;
  const inReceived = view.screen === "received";
  receivedCard.hidden = !inReceived;
  if (!inSent) sent.forget();
  if (!inReceived) received.forget();
  document.body.classList.toggle("scroll", inSettings || inTransfer || inSent || inReceived);
  if (inSettings) {
    card.hidden = true;
    transfer.forget();
    if (screenChanged) settings.open();
    return;
  }

  if (inTransfer) {
    card.hidden = true;
    renderButtons($("t-buttons"), view.buttons);
    transfer.render(view); // it names the button that sends
    renderButtons($("t-footer"), view.footer);
    return;
  }
  transfer.forget();
  if (inSent) {
    card.hidden = true;
    sent.render(view);
    renderButtons($("s-buttons"), view.buttons);
    renderButtons($("s-footer"), view.footer);
    return;
  }
  if (inReceived) {
    card.hidden = true;
    received.render(view);
    renderButtons($("r-buttons"), view.buttons);
    renderButtons($("r-footer"), view.footer);
    return;
  }

  card.dataset.screen = view.screen;
  card.hidden = false;
  $("title").textContent = view.title || "";
  $("message").textContent = view.message || "";
  $("message").hidden = !view.message;
  $("account").textContent = view.account || "";
  $("account").hidden = !view.account;

  $("spinner").hidden = !view.spinner;
  const badge = $("badge");
  badge.className = "badge " + (view.tone || "");
  badge.hidden = view.spinner || !view.tone;

  $("code").hidden = !view.code;
  $("code").textContent = view.code || "";

  const form = $("unlock");
  form.hidden = !view.passphrase;
  $("error").hidden = !view.error;
  $("error").textContent = view.error || "";
  passphrase.classList.toggle("invalid", !!view.error);
  $("reveal").setAttribute("aria-label", view.reveal || "");
  if (view.passphrase) {
    passphrase.disabled = false;
    if (view.error) passphrase.select();
    if (screenChanged || view.error) passphrase.focus();
  } else {
    passphrase.value = "";
  }

  const buttons = $("buttons");
  renderButtons(buttons, view.buttons);
  if (!view.passphrase && screenChanged) {
    const primary = buttons.querySelector("button.primary");
    if (primary) primary.focus();
  }

  $("hint").hidden = !view.hint;
  $("hint").textContent = view.hint || "";

  const gear = $("gear");
  gear.hidden = !view.gear;
  gear.title = view.gear ? view.gear.label : "";
  gear.setAttribute("aria-label", gear.title);
  renderButtons($("footer"), view.footer);
  $("version").hidden = !view.version;
  $("version").textContent = view.version || "";
}

// The buttons are drawn again only when they change: a view that comes during
// a click (the progress of a send) must not replace the button clicked.
function renderButtons(container, list) {
  const key = JSON.stringify(list || []);
  if (container.dataset.key === key) return;
  container.dataset.key = key;
  container.replaceChildren(...(list || []).map((b) => {
    const el = document.createElement("button");
    el.type = "button";
    el.dataset.id = b.id;
    el.textContent = b.label;
    if (b.primary) el.className = "primary";
    el.addEventListener("click", () => act(b.id, el));
    return el;
  }));
}

async function act(id, el) {
  if (id === "unlock") return unlock();
  if (id === "transfer-send") return transfer.send();
  if (el) el.disabled = true;
  try {
    await call("Action", id);
  } finally {
    if (el) el.disabled = false;
  }
}

async function unlock() {
  const value = passphrase.value;
  if (!value) {
    passphrase.focus();
    return;
  }
  // The field is emptied at once: the passphrase only crosses to Go.
  passphrase.value = "";
  passphrase.disabled = true;
  try {
    await call("Unlock", value);
  } finally {
    passphrase.disabled = false;
  }
}

$("gear").addEventListener("click", () => {
  if (current && current.gear) act(current.gear.id, $("gear"));
});

$("unlock").addEventListener("submit", (e) => {
  e.preventDefault();
  unlock();
});

passphrase.addEventListener("keydown", (e) => {
  if (e.key === "Enter") {
    e.preventDefault();
    unlock();
  }
});

$("reveal").addEventListener("mousedown", () => { passphrase.type = "text"; });
for (const ev of ["mouseup", "mouseleave"]) {
  $("reveal").addEventListener(ev, () => { passphrase.type = "password"; });
}

document.addEventListener("keydown", (e) => {
  // An Escape that ends the composition of a character is not for the window.
  if (e.key !== "Escape" || e.isComposing) return;
  const asked = current && current.sent && current.sent.rows.find((r) => r.question);
  if (current && current.screen === "settings") call("CloseSettings");
  else if (current && current.screen === "transfer" && transfer.escape()) return;
  else if (asked) call("SentAction", "sent-disable-cancel", asked.id);
  else call("Action", "close");
});
document.addEventListener("contextmenu", (e) => e.preventDefault());

Events.On("retyc:view", (ev) => render(ev.data));
call("View").then(render);

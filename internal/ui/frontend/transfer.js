// The transfer screen: the draft, the progress of the send, the outcome. Its
// texts and its state come from Go (internal/ui/transferview.go); this file
// keeps what is being typed. Names and links are only ever set as text.
const $ = (id) => document.getElementById(id);

const node = (tag, className, text) => {
  const el = document.createElement(tag);
  if (className) el.className = className;
  if (text) el.textContent = text;
  return el;
};

const show = (el, text) => {
  el.hidden = !text;
  el.textContent = text || "";
};

export function createTransfer(call) {
  const root = $("transfer");
  const fields = {
    recipients: $("t-recipients"), title: $("t-title"), message: $("t-message"), expiration: $("t-expiration"),
  };
  let draft = null; // the number of the draft the form is about
  let reported = ""; // the error already scrolled to
  let secret = ""; // the passphrase of the transfer sent
  let revealed = false; // whether it is shown: never before the user asks for it
  let drawn = ""; // what the list shows: it is drawn again only when it changes

  function render(view) {
    const t = view.transfer;
    const L = t.labels;
    root.dataset.step = t.step;
    // Files dropped on the window are only taken while preparing a transfer.
    root.toggleAttribute("data-file-drop-target", t.step === "form");
    $("t-heading").textContent = view.title;
    show($("t-text"), view.message);
    show($("t-waiting"), t.waiting);
    show($("t-hint"), view.hint);
    $("t-spinner").hidden = !view.spinner;
    $("t-badge").hidden = view.tone !== "success";

    $("t-form").hidden = t.step !== "form";
    $("t-sending").hidden = t.step !== "sending" || view.spinner;
    $("t-sent").hidden = t.step !== "sent";
    if (draft !== t.draft) {
      draft = t.draft;
      for (const f of ["recipients", "title", "message"]) fields[f].value = "";
      fields.expiration.replaceChildren();
    }
    if (t.step === "form") renderForm(t, L);
    else reported = "";
    if (t.step === "sending") {
      $("t-bar").value = t.percent;
      $("t-progress").textContent = t.progress || "";
    }
    renderSent(t, L);
  }

  function renderForm(t, L) {
    for (const [id, text] of [["t-drop", L.drop], ["t-files", L.addFiles], ["t-folders", L.addFolders],
      ["t-recipients-label", L.recipients], ["t-recipients-hint", L.recipientsHint], ["t-title-label", L.title],
      ["t-title-hint", L.titleHint],
      ["t-message-label", L.message], ["t-expiration-label", L.expiration]]) {
      $(id).textContent = text;
    }
    renderItems(t, L);
    show($("t-summary"), t.adding ? L.adding : t.summary);

    const skipped = $("t-skipped");
    skipped.hidden = t.skipped.length === 0;
    skipped.replaceChildren(node("p", "", L.skipped), ...t.skipped.map((s) => node("p", "t-skipped-item", s)));

    renderExpirations(t);
    for (const [name, input] of Object.entries(fields)) {
      const mine = !!t.error && t.errorField === name;
      input.classList.toggle("invalid", mine);
      const error = $(`t-${name}-error`);
      if (error) show(error, mine ? t.error : "");
    }
    show($("t-error"), t.errorField ? "" : t.error);
    reveal(t);
  }

  // The page is back at its top after a send, and the form is longer than the
  // window: a new error is brought on screen, once.
  function reveal(t) {
    const error = t.error || "";
    if (error === reported) return;
    reported = error;
    if (!error) return;
    const target = (t.errorField && $(`t-${t.errorField}-error`)) || fields[t.errorField] || $("t-error");
    requestAnimationFrame(() => target.scrollIntoView({ block: "center" }));
  }

  function renderItems(t, L) {
    const key = JSON.stringify(t.items);
    if (key === drawn) return;
    drawn = key;
    $("t-items").replaceChildren(...t.items.map((item) => {
      const row = node("li", "t-item");
      const name = node("span", "t-name", item.name);
      name.title = item.name;
      const remove = node("button", "icon", "×");
      remove.type = "button";
      remove.title = L.remove;
      remove.setAttribute("aria-label", `${L.remove} ${item.name}`);
      remove.addEventListener("click", () => call("RemoveTransferItem", item.id));
      row.append(name, node("span", "t-detail", item.detail), remove);
      return row;
    }));
  }

  // The choices change once the limits of the account are known: the choice
  // made stays when it is still there.
  function renderExpirations(t) {
    const select = fields.expiration;
    const known = [...select.options].map((o) => o.value).join();
    const wanted = t.expirations.map((o) => String(o.value));
    if (known === wanted.join()) return;
    const chosen = select.value;
    select.replaceChildren(...t.expirations.map((o) => {
      const option = node("option", "", o.label);
      option.value = o.value;
      return option;
    }));
    select.value = wanted.includes(chosen) ? chosen : String(t.expiration);
  }

  function renderSent(t, L) {
    $("t-link-label").textContent = L.link;
    $("t-passphrase-label").textContent = L.passphrase;
    $("t-link").textContent = t.link || "";
    $("t-link-block").hidden = !t.link;
    $("t-passphrase-block").hidden = !t.passphrase;
    if (secret !== (t.passphrase || "")) {
      secret = t.passphrase || "";
      revealed = false;
    }
    renderPassphrase(L);
    show($("t-advice"), t.advice);
  }

  // Hidden, the page shows as many dots for any passphrase: they do not tell its
  // length.
  function renderPassphrase(L) {
    const text = $("t-passphrase");
    text.textContent = revealed ? secret : secret && "•".repeat(16);
    text.classList.toggle("hidden-secret", !revealed);
    const button = $("t-reveal");
    button.setAttribute("aria-pressed", String(revealed));
    if (L) button.title = L.reveal;
    if (L) button.setAttribute("aria-label", L.reveal);
  }

  function toggle(shown) {
    revealed = shown;
    renderPassphrase();
  }

  // Nothing of an outcome stays in the page once it is left.
  function forget() {
    $("t-link").textContent = "";
    secret = "";
    toggle(false);
  }

  function send() {
    reported = "";
    return call("SendTransfer", {
      recipients: fields.recipients.value, title: fields.title.value, message: fields.message.value,
      expiration: Number(fields.expiration.value),
    });
  }

  $("t-reveal").addEventListener("click", () => toggle(!revealed));
  // A window closed or minimised comes back with the passphrase hidden.
  document.addEventListener("visibilitychange", () => { if (document.hidden) toggle(false); });
  $("t-files").addEventListener("click", () => call("PickFiles"));
  $("t-folders").addEventListener("click", () => call("PickFolders"));
  $("t-form").addEventListener("submit", (e) => { e.preventDefault(); send(); });

  return { render, forget, send };
}

// The transfer screen: the draft, the progress of the send, the outcome. Its
// texts and its state come from Go (internal/ui/transferview.go); this file
// keeps what is being typed. Names and links are only ever set as text.
import { $, node, show } from "./dom.js";
import { createRecipients } from "./recipients.js";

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
  let current = null; // the last view
  let listed = false; // whether the list of the files is unfolded
  let choosing = false; // whether the buttons that add files are
  const recipients = createRecipients(call, layout);

  function render(view) {
    const t = view.transfer;
    const L = t.labels;
    current = view;
    root.dataset.step = t.step;
    // Files dropped on the window are only taken while preparing a transfer.
    root.toggleAttribute("data-file-drop-target", t.step === "form");
    show($("t-text"), view.message);
    show($("t-hint"), view.hint);
    $("t-spinner").hidden = !view.spinner;
    $("t-badge").hidden = view.tone !== "success";

    $("t-sending").hidden = t.step !== "sending" || view.spinner;
    $("t-sent").hidden = t.step !== "sent";
    recipients.render(t);
    if (t.step === "form") {
      renderForm(t, L);
    } else {
      reported = "";
      recipients.leave();
    }
    layout();
    if (t.step === "sending") {
      $("t-bar").value = t.percent;
      $("t-progress").textContent = t.progress || "";
    }
    renderSent(t, L);
  }

  // follow empties the form for another draft, the screen being shown or not:
  // what was typed is not for the next user.
  function follow(number) {
    if (draft === number) return;
    draft = number;
    fields.title.value = fields.message.value = "";
    recipients.reset();
    listed = choosing = false;
    fields.expiration.replaceChildren();
  }

  // layout shows the form or the picker of members over it, and names the button
  // that sends after the recipients.
  function layout() {
    if (!current) return;
    const t = current.transfer;
    const picking = t.step === "form" && recipients.picking();
    $("t-heading").textContent = picking ? t.labels.members.heading : current.title;
    $("t-form").hidden = t.step !== "form" || picking;
    $("t-picker").hidden = !picking;
    $("t-bottom").hidden = picking;
    show($("t-waiting"), picking ? "" : t.waiting);
    const button = $("t-buttons").querySelector("[data-id='transfer-send']");
    if (button) {
      button.textContent = recipients.sendLabel();
      button.disabled = recipients.blocked();
    }
  }

  // Without files, there is nothing else to fill in. What was typed stays.
  function renderFiles(t, L) {
    const empty = !t.items.length && !t.adding;
    if (empty) listed = choosing = false;
    $("t-files-box").classList.toggle("empty", empty);
    $("t-compose").hidden = empty;
    $("t-files-line").hidden = empty;
    $("t-first").textContent = t.items.length ? t.items[0].name : "";
    $("t-first").parentElement.title = $("t-first").textContent;
    $("t-others").textContent = t.others || "";
    $("t-summary").textContent = t.adding ? L.adding : t.summary;
    $("t-see").hidden = !t.items.length;
    $("t-see").textContent = listed ? L.hide : L.show;
    $("t-see").setAttribute("aria-expanded", String(listed));
    $("t-add").setAttribute("aria-expanded", String(choosing));
    $("t-items").hidden = !listed;
    $("t-drop").hidden = $("t-add-buttons").hidden = !empty && !choosing;
    $("t-files").classList.toggle("primary", empty);
  }

  function renderForm(t, L) {
    for (const [id, text] of [["t-drop", L.drop], ["t-files", L.addFiles], ["t-folders", L.addFolders],
      ["t-add", L.add], ["t-title-label", L.title], ["t-title-side", L.titleSide],
      ["t-expiration-label", L.expiration]]) {
      $(id).textContent = text;
    }
    fields.title.placeholder = L.optional;
    $("t-title-side").title = L.titleHint;
    fields.message.placeholder = L.message;
    fields.message.setAttribute("aria-label", L.message);
    renderItems(t, L);
    renderFiles(t, L);

    const skipped = $("t-skipped");
    skipped.hidden = t.skipped.length === 0;
    skipped.replaceChildren(node("p", "", L.skipped), ...t.skipped.map((s) => node("p", "t-skipped-item", s)));

    renderExpirations(t);
    for (const [name, input] of Object.entries(fields)) {
      const mine = !!t.error && t.errorField === name;
      input.classList.toggle("invalid", mine);
      input.setAttribute("aria-invalid", String(mine));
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

  // What is still in the field of the recipients is read first. Nothing is sent
  // when it is not what the button said: the user reads it, and clicks again.
  async function send() {
    const mine = draft;
    const announced = recipients.sendLabel();
    const ready = await recipients.settle();
    if (mine !== draft || current.transfer.step !== "form") return;
    if (!ready || recipients.sendLabel() !== announced) {
      $("t-outcome").scrollIntoView({ block: "center" });
      return;
    }
    reported = "";
    await call("SendTransfer", {
      recipients: recipients.value(), title: fields.title.value, message: fields.message.value,
      expiration: Number(fields.expiration.value),
    });
  }

  $("t-reveal").addEventListener("click", () => toggle(!revealed));
  // A window closed or minimised comes back with the passphrase hidden.
  document.addEventListener("visibilitychange", () => { if (document.hidden) toggle(false); });
  const unfold = (change) => () => {
    change();
    renderFiles(current.transfer, current.transfer.labels);
  };
  $("t-see").addEventListener("click", unfold(() => { listed = !listed; }));
  $("t-add").addEventListener("click", unfold(() => { choosing = !choosing; }));
  for (const [id, method] of [["t-files", "PickFiles"], ["t-folders", "PickFolders"]]) {
    $(id).addEventListener("click", unfold(() => { choosing = false; call(method); }));
  }
  // The focus stays where it is while a button is clicked: leaving the recipients
  // adds chips, which would move the button from under the pointer.
  for (const id of ["t-form", "t-bottom"]) {
    $(id).addEventListener("mousedown", (e) => { if (e.target.closest("button")) e.preventDefault(); });
  }
  $("t-form").addEventListener("submit", (e) => { e.preventDefault(); send(); });

  return { render, follow, forget, send, escape: recipients.escape };
}

// The received transfers: the list, or the one opened, and the download. Texts
// and state come from Go (internal/ui/receivedview.go). What the senders wrote
// (titles, messages, names) is only ever set as text.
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

export function createReceived(call, renderButtons) {
  const items = $("r-items");
  let drawn = ""; // what the list shows: it is drawn again only when it changes

  function row(r) {
    const li = node("li", "s-item");
    const head = node("div", "s-head");
    const title = node("span", "t-name", r.title);
    title.title = r.title;
    head.append(title);
    if (r.open) {
      const el = node("button", "", r.open);
      el.type = "button";
      el.dataset.key = r.id;
      el.setAttribute("aria-label", `${r.open} ${r.title}`);
      el.addEventListener("click", () => {
        el.disabled = true; // until the next view: no double click
        call("OpenReceived", r.id);
      });
      head.append(el);
    }
    li.append(head, node("p", "r-meta", r.sender));
    if (r.senderName) li.append(node("p", "r-meta", r.senderName));
    li.append(node("p", "r-meta", r.dates));
    return li;
  }

  function file(f) {
    const li = node("li", "r-file");
    const head = node("div", "s-head");
    // Cut in the middle: the end, with the extension, always shows.
    const tail = f.tail || "";
    const name = node("span", "r-name");
    name.title = f.name;
    name.append(node("span", "r-name-start", f.name.slice(0, f.name.length - tail.length)), node("span", "", tail));
    head.append(name, node("span", "t-detail", f.size));
    li.append(head);
    if (f.folder) li.append(node("p", "r-meta", f.folder));
    return li;
  }

  function draw(r) {
    const key = JSON.stringify(r.detail ? r.detail.files : r.rows);
    if (key === drawn) {
      for (const el of items.querySelectorAll("button")) el.disabled = false;
      return;
    }
    drawn = key;
    const focused = items.contains(document.activeElement) ? document.activeElement.dataset.key : "";
    items.replaceChildren(...(r.detail ? r.detail.files.map(file) : r.rows.map(row)));
    const next = focused && [...items.querySelectorAll("button")].find((el) => el.dataset.key === focused);
    if (next) next.focus({ preventScroll: true });
  }

  function download(d) {
    const box = $("r-download");
    box.hidden = !d;
    if (!d) return;
    box.className = `notice ${d.tone}`;
    $("r-download-text").textContent = d.text;
    $("r-bar").hidden = !d.bar;
    $("r-bar").value = d.percent;
    show($("r-progress"), d.progress);
    renderButtons($("r-download-buttons"), d.buttons);
  }

  function render(view) {
    const r = view.received;
    const d = r.detail || {};
    $("r-heading").textContent = view.title;
    show($("r-sender"), d.sender);
    show($("r-sender-name"), d.senderName);
    show($("r-dates"), d.dates);
    $("r-spinner").hidden = !view.spinner;
    show($("r-text"), view.message);
    $("r-message-block").hidden = !d.message;
    $("r-message-label").textContent = d.messageLabel || "";
    $("r-message").textContent = d.message || "";
    show($("r-warning"), d.warning);
    show($("r-summary"), d.summary);
    show($("r-more"), d.more);
    show($("r-error"), r.error);
    show($("r-hint"), view.hint);
    download(r.download);
    draw(r);
  }

  // Nothing of a transfer stays in the page once the screen is left.
  function forget() {
    if (!drawn) return;
    drawn = "";
    items.replaceChildren();
    for (const id of ["r-heading", "r-sender", "r-sender-name", "r-dates", "r-text", "r-message", "r-download-text",
      "r-progress", "r-warning", "r-summary", "r-more", "r-error", "r-hint"]) {
      $(id).textContent = "";
    }
  }

  return { render, forget };
}

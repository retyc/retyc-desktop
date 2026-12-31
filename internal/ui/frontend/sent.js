// The list of the sent transfers. Its texts, its state and the actions of each
// row come from Go (internal/ui/sentview.go). Titles are only ever set as text.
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

export function createSent(call) {
  const rows = $("s-items");
  let drawn = ""; // what the list shows: it is drawn again only when it changes

  function buttons(row, list) {
    const box = node("div", "row-buttons");
    for (const b of list) {
      const el = node("button", b.primary ? "primary" : "", b.label);
      el.type = "button";
      el.dataset.key = `${row.id} ${b.id}`;
      el.disabled = row.busy;
      el.addEventListener("click", () => {
        el.disabled = true; // until the next view: no double click
        call("SentAction", b.id, row.id);
      });
      box.append(el);
    }
    return box;
  }

  function draw(row) {
    const li = node("li", "s-item");
    const head = node("div", "s-head");
    const title = node("span", "t-name", row.title);
    title.title = row.title;
    head.append(title, node("span", `s-status ${row.tone}`, row.status));
    li.append(head, node("p", "s-dates", row.dates));
    if (row.question) {
      const box = node("div", "notice warning");
      box.append(node("p", "", row.question), buttons(row, row.actions));
      li.append(box);
    } else if (row.actions.length) {
      li.append(buttons(row, row.actions));
    }
    if (row.result) {
      const result = node("p", `s-result ${row.failed ? "error" : ""}`, row.result);
      result.setAttribute("role", "status");
      li.append(result);
    }
    return li;
  }

  function render(view) {
    const s = view.sent;
    $("s-heading").textContent = view.title;
    $("s-spinner").hidden = !view.spinner;
    show($("s-text"), view.message);
    show($("s-error"), s.error);
    const key = JSON.stringify(s.rows);
    if (key === drawn) {
      // The same rows: a click that changed nothing gives its button back.
      for (const el of rows.querySelectorAll("button")) {
        el.disabled = s.rows.some((r) => r.busy && el.dataset.key.startsWith(`${r.id} `));
      }
      return;
    }
    drawn = key;
    // The keyboard stays where it was, or goes to the question just asked.
    const focused = rows.contains(document.activeElement) ? document.activeElement.dataset.key : "";
    rows.replaceChildren(...s.rows.map(draw));
    const all = [...rows.querySelectorAll("button")];
    const next = all.find((el) => el.dataset.key === focused) || (focused && rows.querySelector(".notice button"));
    if (next) next.focus({ preventScroll: true });
    const question = rows.querySelector(".notice");
    if (question) question.scrollIntoView({ block: "nearest" });
  }

  // No title stays in the page once the list is left.
  function forget() {
    drawn = "";
    rows.replaceChildren();
  }

  return { render, forget };
}

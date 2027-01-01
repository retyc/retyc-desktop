// The choice of members of the organization, over the transfer being prepared. It
// is a state of the page: Go only searches (Bridge.SearchMembers). Names are
// chosen by other people: they are only ever set as text.
import { $, node, show } from "./dom.js";
import { createSearch, fill, person } from "./members.js";

// createPicker returns the picker. taken() returns the addresses already
// there, add(members), and changed(), called when it opens or closes.
export function createPicker(call, { taken, add, changed }) {
  const search = $("t-search");
  const people = $("t-people");
  let L = null; // its texts
  let max = 0;
  let opened = false;
  let chosen = new Map(); // the members chosen, by address, whatever the search shows
  let rows = []; // the rows on screen
  const searching = createSearch(call);

  function render(labels, limit) {
    L = labels;
    max = limit;
    search.placeholder = L.search;
    search.setAttribute("aria-label", L.search);
    people.setAttribute("aria-label", L.suggestions);
    $("t-people-retry").textContent = L.retry;
    $("t-picker-cancel").textContent = L.cancel;
    update();
  }

  // update follows the choice, and the chips that come or go meanwhile, without
  // drawing the rows again: the focus stays.
  function update() {
    if (!opened) return;
    const there = taken();
    for (const address of there) chosen.delete(address);
    const count = there.length + chosen.size;
    for (const { member, box, row, note } of rows) {
      const added = there.includes(member.address);
      show(note, added ? L.added : member.noKey && L.noKey);
      note.classList.toggle("muted", added);
      box.checked = added || chosen.has(member.address);
      box.disabled = added || (!box.checked && count >= max);
      row.classList.toggle("off", box.disabled);
    }
    $("t-count").textContent = fill(L.count, { n: count });
    const button = $("t-picker-add");
    button.textContent = chosen.size ? fill(L.addSome, { n: chosen.size }) : L.add;
    button.disabled = !chosen.size || count > max;
  }

  function draw(members) {
    rows = members.map((member) => {
      const li = node("li");
      const row = node("label", "t-person");
      const box = node("input");
      box.type = "checkbox";
      box.addEventListener("change", () => {
        if (box.checked) chosen.set(member.address, member);
        else chosen.delete(member.address);
        update();
      });
      const note = node("span", "t-pill");
      row.append(box);
      person(row, member);
      row.append(note);
      li.append(row);
      return { member, box, row, note, li };
    });
    people.replaceChildren(...rows.map((r) => r.li));
    people.hidden = !rows.length;
    update();
  }

  function find(now) {
    if (!rows.length) tell(L.loading);
    searching.run(search.value, (found) => {
      const failed = !found || !!found.error;
      const members = found ? found.members : [];
      draw(members);
      $("t-people-retry").hidden = !failed;
      tell(failed ? (found ? found.error : L.failed) : (found.more && L.more) || (!members.length && L.none), failed);
    }, now);
  }

  function tell(text, failed) {
    const status = $("t-people-status");
    show(status, text);
    status.classList.toggle("error", !!failed);
  }

  function open() {
    opened = true;
    chosen = new Map();
    rows = [];
    people.replaceChildren();
    people.hidden = true;
    $("t-people-retry").hidden = true;
    search.value = "";
    changed();
    update();
    search.focus();
    find(true);
  }

  function close() {
    if (!opened) return false;
    opened = false;
    searching.reset();
    chosen = new Map();
    rows = [];
    people.replaceChildren();
    changed();
    return true;
  }

  search.addEventListener("input", () => find());
  // The arrows go from the search to the members, and along them.
  $("t-picker").addEventListener("keydown", (e) => {
    const step = { ArrowDown: 1, ArrowUp: -1 }[e.key];
    if (!step || e.isComposing) return;
    const boxes = rows.map((r) => r.box).filter((b) => !b.disabled);
    const at = boxes.indexOf(document.activeElement);
    if (at < 0 && (e.target !== search || step < 0)) return;
    e.preventDefault();
    (boxes[at + step] || (step < 0 ? search : boxes[at]))?.focus();
  });
  $("t-people-retry").addEventListener("click", () => {
    search.focus(); // the button goes away
    $("t-people-retry").hidden = true;
    find(true);
  });
  $("t-picker-cancel").addEventListener("click", close);
  $("t-picker-add").addEventListener("click", () => {
    add([...chosen.values()]);
    close();
  });

  return { render, open, close, update, isOpen: () => opened };
}

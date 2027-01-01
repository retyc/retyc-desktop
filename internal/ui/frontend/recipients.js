// The recipients of the transfer being prepared: the chips, what is being typed,
// and the members suggested meanwhile. What is an address is decided in Go
// (Bridge.CheckRecipients), which answers later: what is typed leaves the field at
// once, so that leaving it, pasting and sending never read it twice, and the
// answers are waited for one after the other, which keeps their order.
import { $, node } from "./dom.js";
import { createSearch, fill, person } from "./members.js";
import { createPicker } from "./picker.js";

const SUGGESTED = 5;
// Over this, what is typed is no name to search for.
const LONGEST_NAME = 200;

// Two names that look the same: whatever their case, accents, blanks and what is
// invisible.
const fold = (name) => name.normalize("NFKD").replace(/[\p{M}\p{DI}\s]/gu, "").toLowerCase();

// createRecipients returns the field. changed() is called when what the button
// that sends must say changes, and when the picker opens or closes.
export function createRecipients(call, changed) {
  const field = $("t-recipients");
  const menu = $("t-suggestions");
  let t = null; // the last view
  let L = null;
  let chips = [];
  let draft = 0; // numbers the drafts: an answer about a former one is dropped
  let checks = Promise.resolve(); // the checks asked, in order
  // What is not a chip yet, as Go reads it: the addresses being typed, and the
  // ones that left the field for a check. The button counts them already.
  let typed = [];
  let leaving = [];
  let trouble = ""; // why the last text was not read
  const searching = createSearch(call);
  let options = []; // the members suggested
  let suggested = ""; // what they were searched with
  let active = -1;

  const picker = createPicker(call, {
    taken: () => chips.map((c) => c.address),
    add: (members) => add(members.map((m) => ({ ...m, valid: true, member: true }))),
    changed: () => {
      changed();
      if (!picker.isOpen()) field.focus();
    },
  });

  function render(view) {
    t = view;
    L = t.labels;
    $("t-recipients-label").textContent = L.recipients;
    menu.setAttribute("aria-label", L.members.suggestions);
    const button = $("t-members");
    button.textContent = L.members.open;
    button.hidden = !t.members;
    picker.render(L.members, t.maxRecipients);
    draw();
  }

  // draw tells what the chips mean. The chips themselves are only added and
  // removed: the focus stays on theirs.
  function draw() {
    const names = chips.map((c) => fold(c.name || ""));
    for (const chip of chips) {
      // A name is chosen by its owner: it does not hide an address when it may be
      // taken for another person.
      const name = fold(chip.name || "");
      const clear = name && !name.includes("@") && names.filter((n) => n === name).length === 1;
      chip.text.textContent = clear ? chip.name : chip.address;
    }
    field.placeholder = chips.length ? "" : L.recipientsHint;
    const bad = chips.find((c) => !c.valid);
    const excess = chips.length - t.maxRecipients;
    const outcome = $("t-outcome");
    outcome.classList.toggle("error", !!trouble || !!bad || excess > 0);
    const text = trouble || (bad ? fill(L.notAddress, { name: bad.address })
      : excess > 0 ? fill(L.tooMany, { n: excess }) : promise());
    // Written only when it changes: it is read aloud each time.
    if (outcome.textContent !== text) outcome.textContent = text;
  }

  function update() {
    draw();
    picker.update();
    changed();
  }

  // The user is skipped by the server: only the others count.
  function others() {
    const all = new Map();
    for (const r of [...chips, ...leaving.flat(), ...typed]) if (!all.has(r.address)) all.set(r.address, r);
    return [...all.values()].filter((r) => !r.self);
  }

  function promise() {
    const to = others();
    if (!to.length) return L.outcomeLink;
    const texts = to.some((c) => c.noKey) ? L.outcomePassphrase
      : to.every((c) => c.member) ? L.outcomeKeys : L.outcomeUnknown;
    return to.length === 1 ? texts.one : texts.many;
  }

  const sendLabel = () => {
    const n = others().length;
    return n ? fill(n === 1 ? L.send.one : L.send.many, { n }) : L.sendLink;
  };

  const blocked = () => chips.length > t.maxRecipients || chips.some((c) => !c.valid);

  function add(found) {
    for (const r of found) {
      if (chips.some((c) => c.address === r.address)) continue;
      const chip = { ...r };
      chip.el = chipOf(chip);
      chips.push(chip);
      field.before(chip.el);
    }
    update();
  }

  function remove(chip) {
    if (!chips.includes(chip)) return;
    chips = chips.filter((c) => c !== chip);
    chip.el.remove();
    trouble = "";
    update();
  }

  function chipOf(chip) {
    const el = node("span", chip.valid ? "t-chip" : "t-chip bad");
    el.title = chip.address;
    const text = node(chip.valid ? "span" : "button", "t-chip-text");
    chip.text = text;
    if (!chip.valid) {
      text.type = "button";
      text.setAttribute("aria-label", `${L.correct} ${chip.address}`);
      text.addEventListener("click", () => {
        commit(); // what is being typed makes room for it
        remove(chip);
        field.value = chip.address;
        read();
        field.focus();
      });
    }
    const button = node("button", "t-chip-remove", "×");
    button.type = "button";
    button.setAttribute("aria-label", `${L.remove} ${chip.address}`);
    button.addEventListener("click", () => {
      remove(chip);
      field.focus();
    });
    el.append(text, button);
    return el;
  }

  // check turns text into chips. expected is what it is known to hold. kept: the
  // text was typed, and goes back to the field when it cannot be read.
  function check(text, expected, kept) {
    if (!text.trim()) return;
    const mine = draft;
    trouble = "";
    leaving.push(expected);
    checks = checks.then(async () => {
      let answer = null;
      try {
        answer = await call("CheckRecipients", text);
      } catch { /* told below */ }
      if (mine !== draft) return;
      leaving = leaving.filter((l) => l !== expected);
      const problem = answer ? answer.error : L.checkFailed;
      if (problem) trouble = problem;
      if (!answer || problem && kept) {
        // A field drops the line breaks, which separate addresses.
        field.value = [text.replace(/[\r\n]+/g, "; "), field.value].filter(Boolean).join(" ");
        typed = [...expected, ...typed];
      }
      add(answer ? answer.recipients : []);
    });
  }

  // read asks what is being typed, for the button to tell it.
  async function read() {
    const text = field.value;
    const mine = draft;
    let found = [];
    if (text.includes("@")) {
      try {
        found = (await call("CheckRecipients", text)).recipients;
      } catch {
        return; // told once the text leaves the field
      }
      if (mine !== draft || field.value !== text) return;
    }
    typed = found;
    update();
  }

  // commit turns what is typed into chips.
  function commit() {
    const text = field.value;
    const expected = typed;
    field.value = "";
    typed = [];
    hide();
    check(text, expected, true);
  }

  // settle does so for a send, and reports whether the recipients allow it.
  async function settle() {
    commit();
    for (let last = null; last !== checks;) {
      last = checks;
      await last;
    }
    return !field.value.trim() && !blocked();
  }

  function hide() {
    searching.cancel();
    options = [];
    drawMenu();
    activate(-1);
  }

  function drawMenu() {
    menu.replaceChildren(...options.map((member, i) => {
      const li = node("li", "t-person");
      li.id = `t-suggestion-${i}`;
      li.setAttribute("role", "option");
      person(li, member);
      if (member.noKey) li.append(node("span", "t-pill", L.members.noKey));
      li.addEventListener("click", () => take(member));
      return li;
    }));
    menu.hidden = !options.length;
    field.setAttribute("aria-expanded", String(!menu.hidden));
  }

  // activate chooses the suggestion that Enter takes, -1 for what is typed.
  function activate(i) {
    active = i;
    [...menu.children].forEach((li, at) => li.setAttribute("aria-selected", String(at === i)));
    if (i >= 0) field.setAttribute("aria-activedescendant", `t-suggestion-${i}`);
    else field.removeAttribute("aria-activedescendant");
  }

  function suggest() {
    const text = field.value.trim();
    // A search with a request takes a while: the former members would be taken
    // for the ones of what is typed now.
    if (!searching.whole() || !text) hide();
    searching.cancel();
    if (!t.members || text.length < (searching.whole() ? 1 : 2) || text.length > LONGEST_NAME) return;
    searching.run(text, (found) => {
      // On a failure, addresses can still be typed.
      const members = found ? found.members : [];
      options = members.filter((m) => !chips.some((c) => c.address === m.address)).slice(0, SUGGESTED);
      drawMenu();
      suggested = text;
      activate(options.length && !found.address ? 0 : -1);
    });
  }

  function take(member) {
    field.value = "";
    typed = [];
    trouble = "";
    hide();
    add([{ ...member, valid: true, member: true }]);
    field.focus();
  }

  function onKey(e) {
    // 229: the key that ends a composition, for WebKit.
    if (e.isComposing || e.keyCode === 229) return;
    if (e.key !== "Enter" && (e.ctrlKey || e.metaKey || e.altKey)) return;
    const blank = !field.value.trim();
    switch (e.key) {
      case "ArrowDown":
      case "ArrowUp":
        e.preventDefault();
        if (!options.length) suggest();
        else if (e.key === "ArrowDown") activate((active + 1) % options.length);
        else activate(active > 0 ? active - 1 : options.length - 1);
        break;
      case "Tab":
        if (blank || e.shiftKey) return;
        // falls through
      case "Enter": // never sends the form
        e.preventDefault();
        if (active >= 0 && suggested === field.value.trim()) take(options[active]);
        else commit();
        break;
      case ",":
      case ";":
        e.preventDefault();
        commit();
        break;
      case " ":
        if (!field.value.includes("@")) return;
        e.preventDefault();
        commit();
        break;
      case "Backspace":
        // A key held to empty the field does not go on with the chips.
        if (!field.value && !e.repeat && chips.length) remove(chips[chips.length - 1]);
        break;
      default:
    }
  }

  // What holds no address, as a name to search for, is pasted as usual.
  function onPaste(e) {
    const text = e.clipboardData.getData("text");
    if (!/[^\s,;<]@/.test(text)) return;
    e.preventDefault();
    field.setRangeText("", field.selectionStart, field.selectionEnd, "end");
    hide();
    check(text, [], false);
    read(); // what is left of the field
  }

  field.addEventListener("keydown", onKey);
  field.addEventListener("paste", onPaste);
  field.addEventListener("input", () => {
    trouble = "";
    suggest();
    read();
  });
  field.addEventListener("blur", () => {
    // Still the active element when it is the window that loses the focus, for an
    // address to copy elsewhere. The picker leaves what is typed too.
    if (document.activeElement !== field && !picker.isOpen()) commit();
  });
  $("t-chips").addEventListener("click", (e) => { if (e.target === e.currentTarget) field.focus(); });
  // The field keeps the focus while a suggestion is clicked.
  menu.addEventListener("mousedown", (e) => e.preventDefault());
  $("t-members").addEventListener("click", () => {
    hide();
    picker.open();
  });

  return {
    render, settle, blocked, sendLabel,
    picking: () => picker.isOpen(),
    value: () => chips.map((c) => c.address).join(", "),
    // leave closes what is over the form once it is left.
    leave() {
      hide();
      picker.close();
    },
    reset() {
      draft++;
      for (const chip of chips) chip.el.remove();
      chips = [];
      typed = [];
      leaving = [];
      trouble = "";
      field.value = "";
      hide();
      searching.reset();
      picker.close();
    },
    // escape closes the suggestions, or ends their search, then the picker; false when there is neither.
    escape() {
      if (options.length || searching.pending()) {
        hide();
        return true;
      }
      return picker.close();
    },
  };
}

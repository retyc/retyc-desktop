// The settings screen. The fields, their texts and their checks come from Go
// (internal/ui/settingsform.go, texts in view.go); this file only draws them
// and collects the values.
const $ = (id) => document.getElementById(id);

const el = (tag, props = {}, ...children) => {
  const node = document.createElement(tag);
  for (const [k, v] of Object.entries(props)) {
    if (k === "class") node.className = v;
    else if (k === "text") node.textContent = v;
    else if (k.startsWith("on")) node.addEventListener(k.slice(2), v);
    else if (v !== undefined && v !== null && v !== false) node.setAttribute(k, v === true ? "" : v);
  }
  node.append(...children.filter(Boolean));
  return node;
};

export function createSettings(call) {
  let form = null;
  const inputs = new Map(); // key -> {get(), set(v), error}

  function field(spec, labels) {
    const error = el("p", { class: "field-error", role: "alert", hidden: true });
    const hint = spec.hint ? el("p", { class: "field-hint", text: spec.hint }) : null;
    const id = "f-" + spec.key.replaceAll(".", "-");
    let control, get, set;

    switch (spec.kind) {
      case "bool": {
        const box = el("input", { type: "checkbox", id });
        const warning = spec.warning ? el("p", { class: "field-warning", text: spec.warning, hidden: true }) : null;
        const sync = () => { if (warning) warning.hidden = !box.checked; };
        box.addEventListener("change", sync);
        get = () => String(box.checked);
        set = (v) => { box.checked = v === "true"; sync(); };
        const row = el("label", { class: "check", for: id }, box, el("span", { text: spec.label }));
        inputs.set(spec.key, { get, set, error });
        return el("div", { class: "field" }, row, hint, warning, error);
      }
      case "drive": {
        const select = el("select", { id });
        select.append(el("option", { value: "auto", text: labels.DriveAuto }));
        for (let c = 68; c <= 90; c++) {
          const l = String.fromCharCode(c) + ":";
          select.append(el("option", { value: l, text: l }));
        }
        control = select;
        get = () => select.value;
        set = (v) => { select.value = v || "auto"; };
        break;
      }
      case "list": {
        const rows = el("div", { class: "list" });
        const add = (value) => {
          const input = el("input", { type: "text", value, spellcheck: "false" });
          const row = el("div", { class: "list-row" }, input,
            el("button", { type: "button", class: "icon", title: labels.Remove, "aria-label": labels.Remove,
              text: "×", onclick: () => row.remove() }));
          rows.append(row);
          return input;
        };
        const addButton = el("button", { type: "button", class: "link", text: "+ " + labels.AddPattern,
          onclick: () => add("").focus() });
        control = el("div", {}, rows, addButton);
        get = () => [...rows.querySelectorAll("input")].map((i) => i.value.trim()).filter(Boolean).join("\n");
        set = (v) => { rows.replaceChildren(); for (const p of (v ? v.split("\n") : [])) add(p); };
        break;
      }
      case "path": {
        const input = el("input", { type: "text", id, placeholder: spec.placeholder, spellcheck: "false" });
        const browse = el("button", { type: "button", text: labels.Browse,
          onclick: async () => {
            const dir = await call("BrowseFolder", input.value || spec.placeholder || "");
            if (dir) input.value = dir;
          } });
        control = el("div", { class: "with-button" }, input, browse);
        get = () => input.value.trim();
        set = (v) => { input.value = v; };
        break;
      }
      default: {
        const number = spec.kind === "number";
        const input = el("input", {
          type: number ? "number" : "text", id, spellcheck: "false",
          min: number ? spec.min : undefined, max: number ? spec.max : undefined,
          class: spec.kind === "url" ? "wide" : "short",
        });
        control = input;
        get = () => input.value.trim();
        set = (v) => { input.value = v; };
      }
    }
    inputs.set(spec.key, { get, set, error });
    return el("div", { class: "field" },
      el("label", { class: "field-label", for: id, text: spec.label }), control, hint, error);
  }

  function render(f) {
    form = f;
    inputs.clear();
    const L = f.labels;
    $("settings-title").textContent = L.Title;
    $("settings-defaults").textContent = L.Defaults;
    $("settings-cancel").textContent = L.Cancel;
    $("settings-save").textContent = L.Save;
    $("settings-confirm-yes").textContent = L.ConfirmRelogin;
    $("settings-confirm-no").textContent = L.Cancel;
    const root = $("settings-form");
    root.replaceChildren();
    for (const section of f.sections) {
      const fields = f.fields.filter((x) => x.section === section.id).map((x) => field(x, L));
      if (section.id === "advanced") {
        fields.push(el("div", { class: "field" }, el("button", { type: "button", text: L.OpenLogs,
          onclick: () => call("Action", "open-logs") })));
      }
      root.append(el("details", { class: "section", open: !section.collapsed },
        el("summary", { text: section.title }), ...fields));
    }
    fill(f.values);
    hideMessages();
  }

  function fill(values) {
    for (const [key, input] of inputs) input.set(values[key] ?? "");
    showErrors({});
  }

  function values() {
    const out = {};
    for (const [key, input] of inputs) out[key] = input.get();
    return out;
  }

  function showErrors(errors) {
    let first = null;
    for (const [key, input] of inputs) {
      const msg = errors[key];
      input.error.hidden = !msg;
      input.error.textContent = msg || "";
      if (msg && !first) first = input.error;
    }
    if (first) {
      const details = first.closest("details");
      if (details) details.open = true;
      first.parentElement.scrollIntoView({ block: "center", behavior: "smooth" });
    }
  }

  function hideMessages() {
    $("settings-confirm").hidden = true;
    $("settings-notice").hidden = true;
  }

  function notice(text, tone, buttons) {
    $("settings-notice").className = "notice " + (tone || "");
    $("settings-notice-text").textContent = text;
    $("settings-notice-buttons").replaceChildren(...buttons);
    $("settings-notice").hidden = false;
  }

  async function save(confirm) {
    hideMessages();
    const button = $("settings-save");
    button.disabled = true;
    try {
      const res = await call("SaveSettings", values(), confirm);
      if (res.errors) return showErrors(res.errors);
      showErrors({});
      if (res.confirm) {
        $("settings-confirm-text").textContent = res.confirm;
        $("settings-confirm").hidden = false;
        return;
      }
      if (res.error) return notice(res.error, "error", []);
      if (!res.remount) return call("CloseSettings");
      const L = form.labels;
      notice(res.notice, "success", [
        el("button", { type: "button", class: "primary", text: L.Remount,
          onclick: () => call("Action", "remount") }),
        el("button", { type: "button", text: L.Later, onclick: () => call("CloseSettings") }),
      ]);
    } finally {
      button.disabled = false;
    }
  }

  $("settings-save").addEventListener("click", () => save(false));
  $("settings-cancel").addEventListener("click", () => call("CloseSettings"));
  $("settings-defaults").addEventListener("click", () => { if (form) { fill(form.defaults); hideMessages(); } });
  $("settings-confirm-yes").addEventListener("click", () => save(true));
  $("settings-confirm-no").addEventListener("click", hideMessages);

  return {
    async open() { render(await call("Settings")); },
  };
}

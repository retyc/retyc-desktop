// What the screens share to draw themselves. Everything is set as text, never as
// HTML: names, titles and links come from other people.
export const $ = (id) => document.getElementById(id);

export const node = (tag, className, text) => {
  const el = document.createElement(tag);
  if (className) el.className = className;
  if (text) el.textContent = text;
  return el;
};

export const show = (el, text) => {
  el.hidden = !text;
  el.textContent = text || "";
};

// The members of the organization, as the suggestions and the picker search and
// show them. Names are chosen by other people.
import { node } from "./dom.js";

// How long the typing must pause before a search that costs a request.
const PAUSE = 200;

// fill completes a text of Go.
export const fill = (text, values) => text.replace(/\{(\w+)\}/g, (_, key) => values[key]);

// person fills el with a member: the name, never without its address.
export function person(el, member) {
  const name = member.name || member.address;
  const avatar = node("span", "t-avatar", name.split(" ").filter(Boolean).slice(0, 2).map((w) => [...w][0]).join(""));
  avatar.setAttribute("aria-hidden", "true");
  const who = node("span", "t-who");
  who.append(node("span", "", name));
  if (member.name) who.append(node("small", "", member.address));
  who.title = member.address;
  el.append(avatar, who);
}

// createSearch searches one text at a time: the answer about a former one is
// dropped.
export function createSearch(call) {
  let asked = 0;
  let timer = 0;
  let pending = false;
  let whole = false; // a search costs no request

  function cancel() {
    asked++;
    clearTimeout(timer);
    pending = false;
  }

  // run gives answer() what Go finds, null when the call fails. now: no pause.
  function run(text, answer, now) {
    cancel();
    pending = true;
    const mine = asked;
    timer = setTimeout(async () => {
      let found = null;
      try {
        found = await call("SearchMembers", text);
      } catch { /* told by null */ }
      if (mine !== asked) return;
      pending = false;
      whole = !!found && found.whole;
      answer(found);
    }, now || whole ? 0 : PAUSE);
  }

  // reset forgets what is known of the organization, which may be another one.
  function reset() {
    cancel();
    whole = false;
  }

  return { run, cancel, reset, pending: () => pending, whole: () => whole };
}

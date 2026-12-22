// Adds the CSRF token to every request htmx makes, guards unsaved edits (a form the person has changed asks before the
// page is left, and Cancel, which discards the edits, does not ask), and keeps the page usable without a pointer: after
// each swap it moves focus to the new heading (or to the error summary), updates the title, and tells a screen reader
// what changed through the one live region that stays on the page.
document.body.addEventListener("htmx:configRequest", function (e) {
  let t = document.body.dataset.csrf;
  if (t) { e.detail.headers["X-CSRF-Token"] = t; }
});

(function () {
  let dirty = null; // the form with edits that are not saved, or null
  let suffix = " - kubectl deck settings";
  let after = null; // what to do once a save from the leave prompt has been accepted
  let focusId = "";
  let discarded = false; // the JSON editor was just reset: its next check says "Changes discarded", not its findings
  let rowFocus = null; // the row control used, so the focus can return to it or to the moved row after the swap

  // formOf is the editing form an element belongs to: the one that holds it, or the one named by its form attribute (the
  // Save and Discard buttons of a page whose bar sits below the cards that apply at once).
  function formOf(el) {
    let f = el && (el.form || (el.closest?.("form") ?? null));
    return f?.classList?.contains("edit") ? f : null;
  }
  function mark(e) {
    let f = formOf(e.target);
    if (f && !f.classList.contains("auto") && !e.target.closest("[data-nodirty]")) { dirty = f; }
  }
  document.addEventListener("input", mark);
  document.addEventListener("change", mark);

  // announce says what changed in the live region, which is outside the swapped content so it is never replaced.
  // Only an outcome (saved, discarded, refused) is also shown as a toast, and only for a few seconds; the name of the page
  // you arrived at is for a screen reader alone. The dialog speaks for itself, so its prompt is never announced here.
  let toastTimer = 0;
  function announce(text, toast) {
    let live = document.getElementById("live");
    if (!live) { return; }
    live.textContent = "";
    live.className = toast ? "toast" : "sr-only";
    globalThis.clearTimeout(toastTimer);
    globalThis.setTimeout(function () { live.textContent = text; }, 50);
    if (toast) { toastTimer = globalThis.setTimeout(function () { live.textContent = ""; }, 6000); }
  }
  globalThis.deckAnnounce = announce;
  let quiet = false; // the next content swap is a refresh the page asked for: it keeps the focus where it is

  // deckRefresh draws the current page again, when no form has edits, so something that changed behind the page (the
  // terminal allowed a change) shows; then it runs done. With edits in progress it only runs done.
  globalThis.deckRefresh = function (done) {
    if (dirty || !globalThis.htmx) { done(); return; }
    let here = globalThis.location.pathname + globalThis.location.search;
    let keepFocus = document.activeElement;
    quiet = true;
    let made = globalThis.htmx.ajax("get", here, { source: "#content", target: "#content", swap: "outerHTML", select: "#content" });
    let finish = function () { quiet = false; if (keepFocus?.id) { let again = document.getElementById(keepFocus.id); if (again) { again.focus(); } } done(); };
    if (made?.then) { made.then(finish, finish); } else { finish(); }
  };

  // The leave prompt: a request that would replace a form with unsaved edits asks first, in the page, with Save changes,
  // Discard changes and Stay. It is a modal dialog, so the keyboard stays inside it and Escape means Stay; closing it
  // returns the focus to where it was.
  // replayOf describes the request an element would make, so it can be made again after a save has replaced the page:
  // the element itself is gone by then, and so is its place in the navigation.
  // parseValues reads the JSON an hx-vals attribute holds; text that is not JSON is no values.
  function parseValues(text) {
    if (!text) { return {}; }
    try { return JSON.parse(text); } catch (err) { console.debug("deck: hx-vals is not JSON and was ignored", err); return {}; }
  }

  function replayOf(elt) {
    let verb = elt.hasAttribute("hx-post") ? "post" : "get";
    let path = elt.getAttribute("hx-" + verb);
    let vals = elt.getAttribute("hx-vals");
    let push = elt.getAttribute("hx-push-url") === "true";
    let question = elt.getAttribute("hx-confirm");
    return function () {
      if (!path || (question && !globalThis.confirm(question))) { return; }
      const values = parseValues(vals);
      let made = globalThis.htmx.ajax(verb, path, { source: "#content", target: "#content", swap: "outerHTML", select: "#content", values: values });
      if (push && made?.then) { made.then(function () { globalThis.history.pushState({}, "", path); }); }
    };
  }

  function ask(proceed, again) {
    let d = document.getElementById("leave");
    if (!d) {
      d = document.createElement("dialog");
      d.id = "leave";
      d.setAttribute("aria-labelledby", "leave-title");
      d.innerHTML = '<form method="dialog"><h3 id="leave-title" tabindex="-1" autofocus>You have unsaved changes</h3>' +
        '<p>Save them, discard them, or stay on this form?</p><div class="bar">' +
        '<button value="save" class="primary">Save changes</button><button value="discard">Discard changes</button>' +
        '<button value="stay">Stay</button></div></form>';
      document.body.appendChild(d);
    }
    let form = dirty;
    d.onclose = function () {
      let choice = d.returnValue;
      d.returnValue = "";
      if (choice === "discard") { dirty = null; proceed(); }
      else if (choice === "save" && form) { after = again; if (form.requestSubmit) { form.requestSubmit(); } }
      else { announce("Staying on the form", false); }
    };
    d.showModal();
  }

  document.body.addEventListener("htmx:confirm", function (e) {
    let elt = e.detail.elt;
    if (e.detail.target && /^(json-status|json-body|preview|page-preview)$/.test(e.detail.target.id || "")) { return; }
    let own = dirty && formOf(elt) === dirty;
    let leaves = dirty && !own && !("discard" in elt.dataset);
    if (leaves) {
      e.preventDefault();
      ask(function () { e.detail.issueRequest(false); }, replayOf(elt));
    }
    // Delete keeps its own confirmation: the one question that stays a native one.
  });

  // The control that last changed: after a stand-alone toggle is saved the focus goes back to it.
  let changedId = "";
  document.addEventListener("change", function (e) { changedId = e.target?.id || ""; }, true);
  let posted = false;
  document.body.addEventListener("htmx:beforeRequest", function (e) {
    // A preview that fills in by itself (it loads with the page) is not the person's request: it must not replace what the
    // request that drew the page was about.
    let into = e.detail.target?.id;
    if (into === "preview" || into === "page-preview") { return; }
    let a = document.activeElement;
    focusId = a?.id || "";
    let elt = e.detail.elt;
    if (elt?.classList?.contains("auto") && changedId) { focusId = changedId; }
    posted = !!(e.detail.requestConfig && e.detail.requestConfig.verb !== "get");
    rowFocus = rowOf(elt);
  });

  // rowOf describes the control of a list of rows (the groups of a page, the entries of a group) that makes the request,
  // so the focus can follow it: a move keeps the focus on the moved row, a removal on the next row.
  function rowOf(elt) {
    let li = elt?.closest?.("ol.rows > li") ?? null;
    if (!li) { return null; }
    let rows = li.parentElement;
    let kind = elt.dataset.dir || (elt.classList.contains("danger") ? "remove" : "");
    return { list: rows.id, index: Array.prototype.indexOf.call(rows.children, li), kind: kind };
  }

  // refocusRow puts the focus where rowFocus says; it answers true when it did. A control that was disabled by the move
  // (the first row has no Up) keeps the focus through aria-disabled, which leaves it focusable.
  const STEP = { up: -1, down: 1 };
  function refocusRow() {
    let r = rowFocus;
    rowFocus = null;
    let list = r?.list ? document.getElementById(r.list) : null;
    if (!list) { return false; }
    let rows = list.querySelectorAll(":scope > li:not(.note)");
    let at = r.index + (STEP[r.kind] || 0);
    at = Math.max(0, Math.min(at, rows.length - 1));
    let selector = r.kind === "remove" ? ".danger" : '[data-dir="' + r.kind + '"]';
    let target = rows[at]?.querySelector(selector) ?? null;
    if (!target && list.id === "pg-rows") { target = document.getElementById("pg-add-group"); }
    if (!target && list.id === "ge-rows") { target = document.getElementById("gadd-find"); }
    if (target) { target.focus(); }
    return !!target;
  }

  // An edit stays unsaved until the server accepts it: a refusal (422), a server error and a failed connection leave it
  // unsaved, so the page still asks before it is left.
  document.body.addEventListener("htmx:afterRequest", function (e) {
    let cfg = e.detail.requestConfig;
    if (!cfg || cfg.verb === "get") { return; }
    let side = e.detail.target?.id;
    if (side === "json-status" || side === "json-body" || side === "preview" || side === "page-preview") { return; }
    if (e.detail.successful) { dirty = null; }
    else { after = null; }
  });

  function discard(form) {
    form.reset();
    form.querySelectorAll(".err-summary, .err").forEach(function (n) { n.remove(); });
    form.querySelectorAll("[aria-invalid]").forEach(function (n) { n.removeAttribute("aria-invalid"); });
    let ed = form.querySelector("#json-text");
    if (ed && typeof globalThis.deckJSONSaved === "string") { ed.value = globalThis.deckJSONSaved; }
    form.querySelectorAll("textarea, select, input").forEach(function (n) {
      n.dispatchEvent(new Event("input", { bubbles: true }));
      if (n.tagName === "SELECT") { n.dispatchEvent(new Event("change", { bubbles: true })); }
    });
    form.querySelectorAll('input[name="showMode"]:checked').forEach(function (n) { n.dispatchEvent(new Event("change", { bubbles: true })); });
    dirty = null;
    // Putting the text back makes the editor check it again; that check must not announce its result over this.
    discarded = !!ed;
    announce("Changes discarded", true);
    let note = document.getElementById("message");
    if (note) { note.textContent = "Changes discarded"; }
  }
  document.addEventListener("click", function (e) {
    let b = e.target?.closest?.("[data-discard-form]") ?? null;
    if (b && formOf(b)) { e.preventDefault(); discard(formOf(b)); }
  });

  // Pasted art with the banner on "deck (default)" would be dropped without a word: choose the pasted art, and say so.
  document.addEventListener("input", function (e) {
    if (e.target?.id !== "art") { return; }
    let sel = document.getElementById("bannerMode");
    if (sel && e.target.value.trim() !== "" && sel.value !== "pasted" && sel.querySelector('option[value="pasted"]')) {
      sel.value = "pasted";
      announce("Banner set to Your pasted art");
      let n = document.getElementById("art-note");
      if (!n) {
        n = document.createElement("p"); n.id = "art-note"; n.className = "note";
        sel.parentNode.insertBefore(n, sel.nextSibling);
      }
      n.textContent = "Banner set to Your pasted art, because you pasted art.";
    }
  });

  // afterJSONSwap: the check and Format change the editor, not the page: repaint it, say what the check found, keep the
  // focus.
  function afterJSONSwap(side) {
    if (globalThis.deckPaintJSON) { globalThis.deckPaintJSON(); }
    if (side === "json-body") {
      const again = document.getElementById("json-text");
      dirty = again?.closest("form") ?? null;
      if (again) { again.focus(); }
    }
    const st = document.getElementById("json-status");
    if (discarded) { discarded = false; announce("Changes discarded", true); return; }
    announce(st ? st.dataset.summary : "", false);
  }

  // saidAfterSwap is what the live region says once a page has been swapped in: an outcome (the message the page words),
  // or the name of the page arrived at.
  function saidAfterSwap(message, heading) {
    if (message) { return message.textContent; }
    return heading ? heading.textContent : "";
  }

  // moveFocusAfterSwap puts the focus where the person was or on the new heading, and announces; it answers true when it
  // already did (the focus went to the row, or to the control that kept it).
  function moveFocusAfterSwap(failed, said, outcome, heading) {
    const keep = document.querySelector("[data-refocus]") || (focusId && !failed ? document.getElementById(focusId) : null);
    if (!failed && rowFocus && refocusRow()) { announce(said, outcome); return; }
    if (keep && !failed) {
      keep.focus();
      announce(said, outcome);
      return;
    }
    if (heading) { heading.focus(); }
    announce(said, outcome);
  }

  // isQuietSide is a swap that is not the page's own: a preview fills a small area on its own (it neither saves nor moves
  // the focus, and it is not an edit), and the navigation swaps beside the content with the content named as its target:
  // the content's own event is the one that counts.
  function isQuietSide(e, side) {
    return side === "preview" || side === "page-preview" || side === "nav" || e.detail.elt?.id === "nav";
  }

  document.body.addEventListener("htmx:afterSwap", function (e) {
    const side = e.detail.target?.id;
    if (side === "json-status" || side === "json-body") { afterJSONSwap(side); return; }
    if (isQuietSide(e, side)) { return; }
    if (globalThis.deckPaintJSON) { globalThis.deckPaintJSON(); }
    const failed = e.detail.xhr?.status === 422;
    dirty = failed ? document.querySelector("form.edit:not(.auto)") : null;
    const main = document.getElementById("content");
    if (!main) { return; }
    if (globalThis.deckCaptureJSON) { globalThis.deckCaptureJSON(); }
    const heading = document.getElementById("page-title");
    if (heading) { document.title = heading.textContent + suffix; }
    const message = document.getElementById("message");
    const summary = failed ? document.getElementById("error-summary") : null;
    if (summary) { summary.focus(); return; }
    if (!failed && after) { const go = after; after = null; go(); return; }
    // A message is an outcome: it is said once, as the page words it ("Saved"). Arriving on a page says its name.
    const said = saidAfterSwap(message, heading);
    const outcome = !!message && posted;
    if (quiet) { quiet = false; return; }
    moveFocusAfterSwap(failed, said, outcome, heading);
  });
})();

// Kind switching: the entry form shows only the fields of the chosen kind. A field of another kind is hidden and
// disabled, so it is not sent, and what was typed in it stays until the kind is chosen again. A required field shows its
// star and carries the required attribute only for the kinds that need it.
(function () {
  let fieldsOf = { forward: ["namespace", "target", "remotePort", "localPort", "path"], url: ["url"], command: ["command"] };
  let requiredOf = { forward: ["namespace", "target", "remotePort"], url: ["url"], command: ["command"] };

  function apply(kind) {
    document.querySelectorAll(".kindfield").forEach(function (box) {
      let f = box.dataset.field;
      let shown = (fieldsOf[kind] || []).includes(f);
      let needed = (requiredOf[kind] || []).includes(f);
      box.hidden = !shown;
      box.querySelectorAll("input, textarea").forEach(function (c) { c.disabled = !shown; c.required = needed; });
      let star = box.querySelector(".req");
      if (star) { star.hidden = !needed; }
    });
  }

  document.addEventListener("change", function (e) {
    if (e.target?.id === "f-kind") { apply(e.target.value); }
  });
})();

// Show in: the context boxes are off until "Only these contexts" is chosen.
(function () {
  document.addEventListener("change", function (e) {
    let r = e.target;
    if (r?.name !== "showMode") { return; }
    let box = r.closest("fieldset");
    if (!box) { return; }
    box.querySelectorAll('input[name="showIn"]').forEach(function (c) { c.disabled = r.value !== "only"; });
  });
})();

// (i) buttons open their short explanation in place; a second click closes it. A button with aria-disabled does nothing.
(function () {
  document.addEventListener("click", function (e) {
    let b = e.target?.closest?.("button.info, button.act[aria-disabled='true']") ?? null;
    if (!b) { return; }
    if (b.classList.contains("act")) { e.preventDefault(); e.stopPropagation(); return; }
    let open = b.getAttribute("aria-expanded") === "true";
    b.setAttribute("aria-expanded", open ? "false" : "true");
    let text = document.getElementById(b.getAttribute("aria-controls"));
    if (text) { text.hidden = open; }
  }, true);

  // The entries list of a page filters as you type.
  document.addEventListener("input", function (e) {
    let box = e.target;
    if (!box?.dataset?.filterList) { return; }
    let q = box.value.toLowerCase();
    document.querySelectorAll("#" + box.dataset.filterList + " label").forEach(function (l) {
      l.hidden = q !== "" && !l.textContent.toLowerCase().includes(q);
    });
  });
})();

// The JSON editor: a textarea over a highlighted copy of its text. Without this script the textarea is a plain one. The
// highlight is built from text nodes and spans, never from markup. Tab inserts two spaces; Escape then Tab leaves the
// editor (the keyboard must never be trapped), and Shift+Tab always leaves it.
(function () {
  // Where a token can start: a quote, a digit or minus, true, false, null or punctuation. The sticky patterns then read
  // the whole token at that place.
  const START = /["\d-]|true|false|null|[{}[\],:]/g;
  const STRING = /"(?:\\.|[^"\\\n])*"?/y;
  const KEY_TAIL = /\s*:/y;
  const NUMBER = /-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?/y;
  const MAX_HIGHLIGHT = 300000;
  let escaped = false;

  function span(cls, text) {
    const s = document.createElement("span");
    s.className = cls;
    s.textContent = text;
    return s;
  }

  function matchAt(re, text, at) {
    re.lastIndex = at;
    return re.exec(text);
  }

  // stringAt reads the string that starts at the position: a name when a colon follows it, text otherwise.
  function stringAt(text, at) {
    const str = matchAt(STRING, text, at)[0];
    const colon = matchAt(KEY_TAIL, text, at + str.length);
    return colon ? [["tk-key", str], ["tk-punct", colon[0]]] : [["tk-str", str]];
  }

  // tokenAt answers the colored pieces of the token that starts at the position, or null when nothing starts there (a
  // minus with no digit after it).
  function tokenAt(text, at, first) {
    if (first === '"') { return stringAt(text, at); }
    if (first === "-" || (first >= "0" && first <= "9")) {
      const n = matchAt(NUMBER, text, at);
      return n ? [["tk-num", n[0]]] : null;
    }
    return [[/^[tfn]/.test(first) ? "tk-lit" : "tk-punct", first]];
  }

  // tokens appends the text to the node, colored: names, text, numbers, true/false/null and punctuation.
  function tokens(text, into) {
    let last = 0, m;
    START.lastIndex = 0;
    while ((m = START.exec(text)) !== null) {
      const pieces = tokenAt(text, m.index, m[0]);
      if (!pieces) { continue; }
      if (m.index > last) { into.appendChild(document.createTextNode(text.slice(last, m.index))); }
      let end = m.index;
      for (const [cls, part] of pieces) { into.appendChild(span(cls, part)); end += part.length; }
      last = end;
      START.lastIndex = end;
    }
    if (last < text.length) { into.appendChild(document.createTextNode(text.slice(last))); }
  }

  function badLines() {
    let bad = {};
    document.querySelectorAll("#json-status [data-line]").forEach(function (a) { bad[a.dataset.line] = true; });
    return bad;
  }

  function paint(box) {
    let ta = box.querySelector("textarea");
    let code = box.querySelector(".hl code");
    let gutter = box.querySelector(".gutter");
    if (!ta || !code || !gutter) { return; }
    let text = ta.value;
    code.textContent = "";
    if (text.length <= MAX_HIGHLIGHT) { tokens(text, code); } else { code.textContent = text; }
    code.appendChild(document.createTextNode("\n"));
    numberLines(gutter, text.split("\n").length);
    box.classList.add("on");
    sync(box);
  }

  // numberLines fills the gutter with one number per line, the lines the check found problems in marked.
  function numberLines(gutter, count) {
    const bad = badLines();
    gutter.textContent = "";
    for (let i = 1; i <= count; i++) {
      gutter.appendChild(span(bad[String(i)] ? "ln bad" : "ln", String(i)));
      gutter.appendChild(document.createTextNode("\n"));
    }
  }

  function sync(box) {
    let ta = box.querySelector("textarea");
    let hl = box.querySelector(".hl");
    let gutter = box.querySelector(".gutter");
    hl.scrollTop = ta.scrollTop; hl.scrollLeft = ta.scrollLeft;
    gutter.scrollTop = ta.scrollTop;
  }

  function paintAll() {
    document.querySelectorAll(".jsoned").forEach(paint);
  }
  globalThis.deckPaintJSON = paintAll;

  // The text the file has now: what the editor held when the page was drawn. Discard changes puts it back.
  globalThis.deckCaptureJSON = function () {
    let ta = document.getElementById("json-text");
    globalThis.deckJSONSaved = ta ? ta.defaultValue : undefined;
  };

  // Format and the check swap the editor: keep the scroll position and the caret across the swap.
  let held = null;
  document.body.addEventListener("htmx:beforeRequest", function (e) {
    let ta = document.getElementById("json-text");
    let id = e.detail.target?.id;
    if (ta && (id === "json-body" || id === "json-status")) {
      held = { top: ta.scrollTop, left: ta.scrollLeft, start: ta.selectionStart, end: ta.selectionEnd };
    }
  });
  // htmx settles a swapped element by giving it back the attributes the server sent, which drops the class the painting
  // added: paint once more when the swap has settled, after Format, the check and Save alike.
  document.body.addEventListener("htmx:afterSettle", function () {
    let ta = document.getElementById("json-text");
    paintAll();
    if (held && ta) {
      ta.scrollTop = held.top; ta.scrollLeft = held.left;
      try { ta.setSelectionRange(Math.min(held.start, ta.value.length), Math.min(held.end, ta.value.length)); } catch (err) { console.debug("deck: the text cannot be selected", err); }
      sync(editorOf(ta));
    }
    held = null;
  });

  function editorOf(el) { return el?.closest?.(".jsoned") ?? null; }

  document.addEventListener("input", function (e) {
    let box = editorOf(e.target);
    if (box) { paint(box); }
  });
  document.addEventListener("scroll", function (e) {
    let box = editorOf(e.target);
    if (box && e.target.tagName === "TEXTAREA") { sync(box); }
  }, true);

  document.addEventListener("keydown", function (e) {
    let ta = e.target;
    if (ta?.id !== "json-text") { return; }
    if (e.key === "Escape") { escaped = true; return; }
    if (e.key === "Tab" && !e.shiftKey && !e.ctrlKey && !e.altKey && !e.metaKey) {
      if (escaped) { escaped = false; return; }
      e.preventDefault();
      ta.setRangeText("  ", ta.selectionStart, ta.selectionEnd, "end");
      ta.dispatchEvent(new Event("input", { bubbles: true }));
      return;
    }
    escaped = false;
  });
  document.addEventListener("focusout", function (e) {
    if (e.target?.id === "json-text") { escaped = false; }
  });

  // A problem in the list moves the cursor to its line.
  document.addEventListener("click", function (e) {
    let a = e.target?.closest?.("#json-status a[data-line]") ?? null;
    let ta = document.getElementById("json-text");
    if (!a || !ta) { return; }
    e.preventDefault();
    let line = Number.parseInt(a.dataset.line, 10), pos = 0;
    let lines = ta.value.split("\n");
    for (let i = 0; i < line - 1 && i < lines.length; i++) { pos += lines[i].length + 1; }
    let end = pos + (lines[line - 1] || "").length;
    ta.focus();
    ta.setSelectionRange(pos, end);
    let lh = Number.parseFloat(globalThis.getComputedStyle(ta).lineHeight) || 20;
    ta.scrollTop = Math.max(0, (line - 3) * lh);
    sync(editorOf(ta));
  });

  function ready() { paintAll(); globalThis.deckCaptureJSON(); }
  if (document.readyState === "loading") { document.addEventListener("DOMContentLoaded", ready); } else { ready(); }
})();

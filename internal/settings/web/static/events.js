// Holds one event stream open to the server for as long as the page is open, so deck knows the page is there. The
// browser reopens the stream by itself when the page reloads or the connection drops.
(function () {
  if (typeof EventSource !== "function") { return; }
  const stream = new EventSource("/" + globalThis.location.pathname.split("/")[1] + "/events");

  // The names of the changes the notice on this page lists as waiting.
  function heldNames() {
    const held = {};
    document.querySelectorAll("#pending-list li[data-name]").forEach(function (li) { held[li.dataset.name] = true; });
    return held;
  }

  // say puts the outcome of the terminal's answer where a save's message goes: one line at the top, and the toast.
  function say(text, good) {
    let p = document.getElementById("message");
    if (!p) {
      const note = document.querySelector("#content > p.note");
      if (!note) { return; }
      p = document.createElement("p");
      p.id = "message";
      note.after(p);
    }
    p.className = good ? "ok" : "err";
    p.textContent = text;
    if (globalThis.deckAnnounce) { globalThis.deckAnnounce(text, true); }
  }

  // The terminal answers a change that waits for it: the waiting notice and the waiting rows go, the top message tells the
  // outcome ("Allowed in the terminal and saved" or "Refused in the terminal; nothing was saved"), and a page with no
  // edits in progress draws its list again so an allowed entry appears. A form being typed in is left alone.
  stream.addEventListener("pending", function (e) {
    let rows;
    try { rows = JSON.parse(e.data); } catch (err) { console.debug("deck: an unreadable pending event was ignored", err); return; }
    const held = heldNames();
    const waiting = [], answered = [], latest = {};
    rows.forEach(function (r) { latest[r.name] = r; }); // the same change asked twice: the newest answer counts
    Object.keys(latest).forEach(function (name) {
      const r = latest[name];
      if (r.waiting) { waiting.push(r); } else if (held[r.name]) { answered.push(r); }
    });
    const list = document.getElementById("pending-list");
    if (list && waiting.length) {
      list.textContent = "";
      waiting.forEach(function (r) {
        const li = document.createElement("li");
        li.dataset.name = r.name;
        li.textContent = r.name + ": " + r.command + " (" + r.state + ")";
        list.appendChild(li);
      });
    }
    if (!answered.length) { return; }
    const note = document.getElementById("pending-note");
    if (note && !waiting.length) { note.remove(); }
    answered.forEach(function (r) {
      document.querySelectorAll("li.waiting").forEach(function (li) {
        const label = li.querySelector("span");
        if (label && r.name.split(", ").includes(label.textContent)) { li.remove(); }
      });
    });
    const good = answered.every(function (r) { return r.outcome.startsWith("Allowed in the terminal and saved"); });
    const text = answered.map(function (r) { return r.outcome; }).join(". ");
    if (good && globalThis.deckRefresh) { globalThis.deckRefresh(function () { say(text, true); }); } else { say(text, good); }
  });

  // Close the stream when the page goes, so the server learns at once and not when the connection times out.
  globalThis.addEventListener("pagehide", function () { stream.close(); });
})();

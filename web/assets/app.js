/* Admission intake — the local interface.
 *
 * Every rule lives in the Go package behind /api: completeness, scores, ties,
 * seat allotment, letters. This file sends what was typed and draws the
 * answers. It works nothing out itself, so there is no second copy of a rule
 * to drift from the tested one.
 *
 * Everything is built with createElement and textContent, never innerHTML: a
 * name is whatever was typed and goes into the page as text, not markup. */
(function () {
  "use strict";

  function el(tag, className, text) {
    var node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined && text !== null) node.textContent = String(text);
    return node;
  }
  function clear(node) { while (node.firstChild) node.removeChild(node.firstChild); }
  function byId(id) { return document.getElementById(id); }
  function option(value, label) { var o = el("option", null, label); o.value = value; return o; }
  function button(label, cls, onClick) {
    var b = el("button", cls || "btn ghost small", label);
    b.type = "button";
    b.addEventListener("click", onClick);
    return b;
  }
  function labelled(labelText, control) {
    var f = el("div", "field");
    var id = "x" + Math.random().toString(36).slice(2);
    control.id = id;
    var l = el("label", null, labelText);
    l.htmlFor = id;
    f.appendChild(l);
    f.appendChild(control);
    return f;
  }
  function input(type, value, placeholder) {
    var i = el("input");
    i.type = type;
    if (value !== undefined && value !== null) i.value = value;
    if (placeholder) i.placeholder = placeholder;
    return i;
  }

  function flash(message, level) {
    var box = byId("flash");
    box.textContent = message || "";
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !message;
  }

  function api(method, path, body) {
    var options = { method: method, headers: {} };
    if (body !== undefined) {
      options.headers["Content-Type"] = "application/json";
      options.body = JSON.stringify(body);
    }
    return fetch(path, options).then(function (response) {
      return response.json().then(function (payload) {
        if (!response.ok) {
          var err = new Error((payload && payload.error) || ("the tool answered " + response.status));
          err.payload = payload;
          err.status = response.status;
          throw err;
        }
        return payload;
      });
    });
  }
  function fail(err) { flash("Not saved: " + (err && err.message ? err.message : String(err)), "bad"); }

  var state = null;
  var draft = null;        // the set-up being edited
  var current = "";        // the application open in tab 2
  var lastPreview = null;

  function cfg() { return state.config; }
  function progName(id, c) {
    var list = (c || cfg()).programmes;
    for (var i = 0; i < list.length; i++) if (list[i].id === id) return list[i].name;
    return id + " (removed)";
  }
  function catName(id, c) {
    if (!id) return "open";
    var list = (c || cfg()).categories;
    for (var i = 0; i < list.length; i++) if (list[i].id === id) return list[i].name;
    return id + " (removed)";
  }
  function findApp(app) {
    for (var i = 0; i < state.applicants.length; i++) if (state.applicants[i].app === app) return state.applicants[i];
    return null;
  }

  function load() {
    return api("GET", "api/state").then(function (s) {
      state = s;
      byId("data-file").textContent = s.dataFile;
      var line = byId("intake-line");
      line.textContent = s.configured
        ? (s.config.institution || "Unnamed institution") + " · " + (s.config.intake || "intake not named") + " · " + s.applicants.length + " applications · " + s.rounds.length + " rounds run · today " + s.today
        : "Start with tab 1: set up the programmes, documents and merit criteria for this intake.";
      if (!draft) draft = JSON.parse(JSON.stringify(s.config));
      renderSetup();
      renderApps();
      renderCheck();
      renderOpenOffers();
      renderLetterPicker();
    }).catch(function (err) { flash("Could not reach the tool: " + err.message, "bad"); });
  }

  /* ---------- tabs ---------- */

  var tabLoaders = {
    merit: loadMerit, allot: loadRounds, register: loadRegister
  };
  document.querySelectorAll("[data-tab]").forEach(function (tab) {
    tab.addEventListener("click", function () {
      var name = tab.getAttribute("data-tab");
      document.querySelectorAll("[data-tab]").forEach(function (t) {
        t.setAttribute("aria-pressed", t === tab ? "true" : "false");
      });
      document.querySelectorAll(".panel").forEach(function (p) { p.hidden = p.id !== "panel-" + name; });
      if (tabLoaders[name]) tabLoaders[name]();
    });
  });

  /* ---------- 1 · set-up ---------- */

  function rowBox() { return el("div", "edit-row"); }
  function removeBtn(list, index) {
    return button("Remove", "btn ghost small danger", function () { list.splice(index, 1); renderSetup(); });
  }

  function renderSetup() {
    var c = draft;
    byId("c-inst").value = c.institution || "";
    byId("c-intake").value = c.intake || "";
    byId("c-extra").value = (c.extraFields || []).join("\n");
    byId("c-note").value = c.letterNote || "";

    var box = byId("c-programmes");
    clear(box);
    c.programmes.forEach(function (p, i) {
      var r = rowBox();
      var name = input("text", p.name, "e.g. Class 11 Science");
      name.addEventListener("input", function () { p.name = name.value; });
      r.appendChild(labelled("Programme", name));
      var open = input("number", p.openSeats, "0");
      open.min = "0"; open.step = "1";
      open.addEventListener("input", function () { p.openSeats = parseInt(open.value, 10) || 0; });
      r.appendChild(labelled("Open seats", open));
      c.categories.forEach(function (k) {
        if (!k.id) return;
        var n = input("number", (p.categorySeats || {})[k.id] || 0, "0");
        n.min = "0"; n.step = "1";
        n.addEventListener("input", function () {
          p.categorySeats = p.categorySeats || {};
          p.categorySeats[k.id] = parseInt(n.value, 10) || 0;
        });
        r.appendChild(labelled("Seats for " + (k.name || "category"), n));
      });
      var conv = input("checkbox");
      conv.checked = !!p.unfilledToOpen;
      conv.addEventListener("change", function () { p.unfilledToOpen = conv.checked; });
      var cl = el("label", "check");
      cl.appendChild(conv);
      cl.appendChild(document.createTextNode(" Offer set-aside seats nobody in the category wants on open merit"));
      r.appendChild(cl);
      r.appendChild(removeBtn(c.programmes, i));
      box.appendChild(r);
    });
    if (!c.programmes.length) box.appendChild(el("p", "empty", "No programmes yet."));

    box = byId("c-categories");
    clear(box);
    c.categories.forEach(function (k, i) {
      var r = rowBox();
      var name = input("text", k.name, "e.g. Sports quota");
      name.addEventListener("input", function () { k.name = name.value; });
      r.appendChild(labelled("Category", name));
      var cert = el("select");
      cert.appendChild(option("", "No certificate needed"));
      c.documents.forEach(function (d) { if (d.id) cert.appendChild(option(d.id, d.name)); });
      cert.value = k.certificateDoc || "";
      cert.addEventListener("change", function () { k.certificateDoc = cert.value; });
      r.appendChild(labelled("Certificate that proves it", cert));
      r.appendChild(removeBtn(c.categories, i));
      box.appendChild(r);
    });
    if (c.categories.some(function (k) { return !k.id; })) box.appendChild(el("p", "hint", "Save the set-up once to give a new category its seats and certificate choices."));

    box = byId("c-documents");
    clear(box);
    c.documents.forEach(function (d, i) {
      var r = rowBox();
      var name = input("text", d.name, "e.g. Birth certificate");
      name.addEventListener("input", function () { d.name = name.value; });
      r.appendChild(labelled("Document", name));
      var req = input("checkbox");
      req.checked = !!d.required;
      req.addEventListener("change", function () { d.required = req.checked; });
      var rl = el("label", "check");
      rl.appendChild(req);
      rl.appendChild(document.createTextNode(" Required for a complete application"));
      r.appendChild(rl);
      r.appendChild(removeBtn(c.documents, i));
      box.appendChild(r);
    });

    box = byId("c-criteria");
    clear(box);
    c.criteria.forEach(function (k, i) {
      var r = rowBox();
      var name = input("text", k.name, "e.g. Class 10 board marks");
      name.addEventListener("input", function () { k.name = name.value; });
      r.appendChild(labelled("Criterion", name));
      var w = input("number", k.weight, "e.g. 60");
      w.min = "1"; w.step = "1";
      w.addEventListener("input", function () { k.weight = parseInt(w.value, 10) || 0; });
      r.appendChild(labelled("Weight (points at full marks)", w));
      r.appendChild(removeBtn(c.criteria, i));
      box.appendChild(r);
    });
    var total = c.criteria.reduce(function (s, k) { return s + (k.weight || 0); }, 0);
    if (c.criteria.length) box.appendChild(el("p", "hint", "A perfect score is " + total + " points."));

    box = byId("c-ties");
    clear(box);
    c.tieBreakers.forEach(function (t, i) {
      var r = rowBox();
      var sel = el("select");
      sel.appendChild(option("older", "Older applicant first"));
      sel.appendChild(option("younger", "Younger applicant first"));
      sel.appendChild(option("earlier", "Application received earlier"));
      c.criteria.forEach(function (k) { if (k.id) sel.appendChild(option("criterion:" + k.id, "Higher " + k.name)); });
      sel.value = t.kind === "criterion" ? "criterion:" + t.criterion : t.kind;
      sel.addEventListener("change", function () {
        var v = sel.value.split(":");
        t.kind = v[0]; t.criterion = v[1] || "";
      });
      r.appendChild(labelled("Tie-breaker " + (i + 1), sel));
      r.appendChild(removeBtn(c.tieBreakers, i));
      box.appendChild(r);
    });
  }

  function readSetupFields() {
    draft.institution = byId("c-inst").value;
    draft.intake = byId("c-intake").value;
    draft.extraFields = byId("c-extra").value.split("\n");
    draft.letterNote = byId("c-note").value;
  }
  ["c-inst", "c-intake", "c-extra", "c-note"].forEach(function (id) { byId(id).addEventListener("input", readSetupFields); });

  byId("add-programme").addEventListener("click", function () { draft.programmes.push({ id: "", name: "", openSeats: 0, categorySeats: {}, unfilledToOpen: false }); renderSetup(); });
  byId("add-category").addEventListener("click", function () { draft.categories.push({ id: "", name: "", certificateDoc: "" }); renderSetup(); });
  byId("add-document").addEventListener("click", function () { draft.documents.push({ id: "", name: "", required: true }); renderSetup(); });
  byId("add-criterion").addEventListener("click", function () { draft.criteria.push({ id: "", name: "", weight: 100 }); renderSetup(); });
  byId("add-tie").addEventListener("click", function () { draft.tieBreakers.push({ kind: "earlier", criterion: "" }); renderSetup(); });

  function saveConfig(confirm) {
    readSetupFields();
    var box = byId("impact");
    api("PUT", "api/config", { config: draft, confirm: !!confirm }).then(function () {
      box.hidden = true;
      draft = null;
      flash("Set-up saved.", "ok");
      return load();
    }).catch(function (err) {
      var impact = err.payload && err.payload.impact;
      if (err.status === 409 && impact) {
        clear(box);
        box.hidden = false;
        box.className = "note impact";
        var blocking = impact.blocking || [], effects = impact.effects || [];
        box.appendChild(el("p", "what", blocking.length ? "This change cannot be saved:" : "Before saving, this is who the change affects:"));
        var ul = el("ul");
        blocking.concat(effects).forEach(function (t) { ul.appendChild(el("li", null, t)); });
        box.appendChild(ul);
        if (!blocking.length) box.appendChild(button("I have read this — save the set-up", "btn primary small", function () { saveConfig(true); }));
        flash(err.message, "bad");
        return;
      }
      fail(err);
    });
  }
  byId("save-config").addEventListener("click", function () { saveConfig(false); });

  /* ---------- shared table helper: rows stack with their labels on a phone ---------- */

  function fillTable(table, rows) {
    var heads = Array.prototype.map.call(table.querySelectorAll("thead th"), function (th) { return th.textContent; });
    var body = table.querySelector("tbody");
    clear(body);
    rows.forEach(function (cells) {
      var tr = el("tr");
      cells.forEach(function (cell, i) {
        var td = el("td", table.querySelectorAll("thead th")[i].className);
        td.setAttribute("data-label", heads[i]);
        if (cell instanceof Node) td.appendChild(cell); else td.textContent = cell === undefined || cell === null ? "" : String(cell);
        tr.appendChild(td);
      });
      body.appendChild(tr);
    });
  }
  function list(items, cls) {
    var ul = el("ul", cls || "plain");
    items.forEach(function (t) { ul.appendChild(t instanceof Node ? (function () { var li = el("li"); li.appendChild(t); return li; })() : el("li", null, t)); });
    return ul;
  }
  function plural(n, word) { return n + " " + word + (n === 1 ? "" : "s"); }
  function chip(text, tone) { return el("span", "chip " + (tone || ""), text); }
  function post(body, okMessage) {
    return api("POST", "api/event", body).then(function (saved) {
      flash(okMessage || "Saved.", "ok");
      return load().then(function () { return saved; });
    }).catch(function (err) { fail(err); throw err; });
  }
  function seatText(o, c) {
    if (o.converted) return "open (a " + catName(o.converted, c) + " seat nobody in that category wanted)";
    return o.pool ? catName(o.pool, c) + " seat" : "open seat";
  }

  /* ---------- 2 · applications ---------- */

  function renderApps() {
    var pick = byId("pick-app");
    clear(pick);
    pick.appendChild(option("", "— a new application —"));
    state.applicants.forEach(function (a) {
      pick.appendChild(option(a.app, a.app + " · " + a.details.name + (a.withdrawn ? " (withdrawn)" : "")));
    });
    if (current && !findApp(current)) current = "";
    pick.value = current;

    var catSel = byId("f-category");
    clear(catSel);
    catSel.appendChild(option("", "None claimed"));
    cfg().categories.forEach(function (k) { catSel.appendChild(option(k.id, k.name)); });

    var via = byId("f-via");
    clear(via);
    var viaLabels = { paper: "Paper form", whatsapp: "WhatsApp", email: "Email", "in-person": "In person", other: "Other" };
    state.via.forEach(function (v) { via.appendChild(option(v, viaLabels[v] || v)); });

    var prefs = byId("f-prefs");
    clear(prefs);
    var n = Math.min(cfg().programmes.length, 8);
    for (var i = 0; i < n; i++) {
      var sel = el("select", "pref");
      sel.appendChild(option("", i === 0 ? "— choose —" : "— no further choice —"));
      cfg().programmes.forEach(function (p) { sel.appendChild(option(p.id, p.name)); });
      prefs.appendChild(labelled("Choice " + (i + 1), sel));
    }
    if (!n) prefs.appendChild(el("p", "empty", "Set up at least one programme in tab 1 first."));

    var extra = byId("f-extra");
    clear(extra);
    cfg().extraFields.forEach(function (f) {
      var inp = input("text");
      inp.setAttribute("data-extra", f);
      extra.appendChild(labelled(f, inp));
    });
    fillForm(findApp(current));
  }

  function fillForm(a) {
    var d = a ? a.details : { name: "", dob: "", guardian: "", phone: "", email: "", category: "", preferences: [], receivedOn: "", via: "paper", extra: {} };
    byId("app-form-title").textContent = a ? "Correct " + a.app + (a.withdrawn ? " (withdrawn)" : "") : "New application · will be " + state.nextApp;
    byId("f-name").value = d.name;
    byId("f-dob").value = d.dob || "";
    byId("f-guardian").value = d.guardian || "";
    byId("f-phone").value = d.phone || "";
    byId("f-email").value = d.email || "";
    byId("f-category").value = d.category || "";
    byId("f-received").value = d.receivedOn || "";
    byId("f-via").value = d.via || "paper";
    document.querySelectorAll("#f-prefs select").forEach(function (sel, i) { sel.value = d.preferences[i] || ""; });
    document.querySelectorAll("[data-extra]").forEach(function (inp) { inp.value = (d.extra || {})[inp.getAttribute("data-extra")] || ""; });
    byId("f-reason-field").hidden = !a;
    byId("f-reason").value = "";
    byId("f-save").textContent = a ? "Save the correction" : "Take in application";
    renderDetail(a);
  }

  byId("pick-app").addEventListener("change", function () { current = byId("pick-app").value; fillForm(findApp(current)); });
  byId("f-new").addEventListener("click", function () { current = ""; byId("pick-app").value = ""; fillForm(null); });

  byId("app-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    var extra = {};
    document.querySelectorAll("[data-extra]").forEach(function (inp) { extra[inp.getAttribute("data-extra")] = inp.value; });
    var details = {
      name: byId("f-name").value, dob: byId("f-dob").value, guardian: byId("f-guardian").value,
      phone: byId("f-phone").value, email: byId("f-email").value, category: byId("f-category").value,
      preferences: Array.prototype.map.call(document.querySelectorAll("#f-prefs select"), function (s) { return s.value; }),
      receivedOn: byId("f-received").value, via: byId("f-via").value, extra: extra
    };
    var body = current ? { kind: "correct", app: current, details: details, note: byId("f-reason").value } : { kind: "register", details: details };
    post(body, current ? "Correction saved." : "Application taken in.").then(function (saved) {
      current = saved.app;
      renderApps();
      flash((body.kind === "register" ? "Application taken in as " : "Correction saved for ") + saved.app + ". Record its documents and marks below.", "ok");
    }).catch(function () {});
  });

  var statusWords = { "": "not received", received: "received, not verified", verified: "verified", rejected: "not accepted" };
  var statusTone = { "": "grey", received: "amber", verified: "green", rejected: "red" };

  function renderDetail(a) {
    var box = byId("app-detail");
    box.hidden = !a;
    if (!a) return;
    var docs = byId("d-docs");
    clear(docs);
    var certFor = {};
    cfg().categories.forEach(function (k) { if (k.certificateDoc) certFor[k.certificateDoc] = k.name; });
    cfg().documents.forEach(function (d) {
      var st = a.docs[d.id] || { status: "" };
      var r = el("div", "doc-row");
      var head = el("div", "doc-head");
      head.appendChild(el("span", "what", d.name));
      head.appendChild(el("span", "basis", d.required ? "required" : (certFor[d.id] ? "proves " + certFor[d.id] : "optional")));
      head.appendChild(chip(statusWords[st.status] || st.status, statusTone[st.status]));
      if (st.note) head.appendChild(el("span", "sub2", st.note));
      r.appendChild(head);
      var note = input("text", "", "note (needed if not accepted)");
      var ctl = el("div", "row-inline");
      ctl.appendChild(labelled("Note", note));
      [["received", "Received"], ["verified", "Verified against original"], ["rejected", "Not accepted"]].forEach(function (pair) {
        ctl.appendChild(button(pair[1], "btn ghost small", function () {
          post({ kind: "document", app: a.app, doc: d.id, status: pair[0], note: note.value }, d.name + ": " + statusWords[pair[0]] + ".").catch(function () {});
        }));
      });
      r.appendChild(ctl);
      docs.appendChild(r);
    });
    if (!cfg().documents.length) docs.appendChild(el("p", "empty", "No documents on the checklist."));

    var marks = byId("d-marks");
    clear(marks);
    cfg().criteria.forEach(function (k) {
      var m = a.marks[k.id];
      var r = el("div", "doc-row");
      var head = el("div", "doc-head");
      head.appendChild(el("span", "what", k.name));
      head.appendChild(m ? chip(fmtMark(m.obtained) + " out of " + fmtMark(m.outOf) + (m.revised ? " · corrected" : ""), "green") : chip("no mark yet", "amber"));
      r.appendChild(head);
      var ctl = el("div", "row-inline");
      var ob = input("text", "", "e.g. 456"); ob.inputMode = "decimal";
      var of = input("text", "", "e.g. 500"); of.inputMode = "decimal";
      var note = input("text", "", m ? "why is it being corrected?" : "optional");
      ctl.appendChild(labelled("Marks obtained", ob));
      ctl.appendChild(labelled("Out of (maximum marks)", of));
      ctl.appendChild(labelled(m ? "Reason for correction" : "Note", note));
      ctl.appendChild(button(m ? "Save the correction" : "Save mark", "btn ghost small", function () {
        post({ kind: "marks", app: a.app, criterion: k.id, obtained: ob.value, outOf: of.value, note: note.value }, k.name + " mark saved.").catch(function () {});
      }));
      r.appendChild(ctl);
      marks.appendChild(r);
    });
    if (!cfg().criteria.length) marks.appendChild(el("p", "empty", "No merit criteria set up."));
    byId("w-go").disabled = a.withdrawn;
  }
  function fmtMark(h) {
    var s = (h / 100).toFixed(2); // display only: h is an exact integer of hundredths
    return s.replace(/\.?0+$/, "");
  }

  byId("w-go").addEventListener("click", function () {
    if (!current) return;
    post({ kind: "withdraw", app: current, note: byId("w-note").value }, current + " withdrawn.").then(function () { byId("w-note").value = ""; }).catch(function () {});
  });

  /* ---------- 3 · checklist ---------- */

  function renderCheck() {
    var active = state.applicants.filter(function (a) { return !a.withdrawn; });
    var complete = active.filter(function (a) { return a.missing.length === 0; });
    var counts = byId("check-counts");
    clear(counts);
    [["Applications", state.applicants.length, ""], ["Complete", complete.length, "green"], ["Incomplete", active.length - complete.length, "amber"],
     ["Withdrawn", state.applicants.length - active.length, "grey"], ["Possible duplicates", state.duplicates.length, state.duplicates.length ? "red" : ""]].forEach(function (c) {
      var box = el("div", "c " + c[2]);
      box.appendChild(el("div", "n", c[1]));
      box.appendChild(el("div", "l", c[0]));
      counts.appendChild(box);
    });

    var dups = byId("dups");
    clear(dups);
    if (state.duplicates.length) {
      dups.appendChild(el("h3", "sub", "These may be one person who applied twice"));
      dups.appendChild(el("p", "hint", "No round can be run until each pair is settled: withdraw the copy in tab 2 (say which application it duplicates), or confirm they are different people."));
      state.duplicates.forEach(function (d) {
        var a = findApp(d.a), b = findApp(d.b);
        var r = el("div", "doc-row bad");
        r.appendChild(el("p", "what", d.a + " " + a.details.name + "  and  " + d.b + " " + b.details.name + " · " + d.why));
        var ctl = el("div", "row-inline");
        var note = input("text", "", "how do you know? e.g. twins, birth certificates checked");
        ctl.appendChild(labelled("Reason", note));
        ctl.appendChild(button("They are different people", "btn ghost small", function () {
          post({ kind: "not-dup", app: d.a, other: d.b, note: note.value }, "Recorded as different people.").catch(function () {});
        }));
        r.appendChild(ctl);
        dups.appendChild(r);
      });
    }

    var box = byId("check-list");
    clear(box);
    var incomplete = active.filter(function (a) { return a.missing.length > 0; });
    box.appendChild(el("h3", "sub", "Incomplete (" + incomplete.length + ")"));
    if (!incomplete.length) box.appendChild(el("p", "empty", active.length ? "None: every active application is complete against the current checklist." : "No applications yet."));
    incomplete.forEach(function (a) {
      var r = el("div", "doc-row");
      r.appendChild(el("p", "what", a.app + " · " + a.details.name));
      r.appendChild(list(a.missing));
      box.appendChild(r);
    });
    var notes = active.filter(function (a) { return a.categoryNote; });
    if (notes.length) {
      box.appendChild(el("h3", "sub", "Category claims not counted"));
      box.appendChild(list(notes.map(function (a) { return a.app + " · " + a.details.name + ": " + a.categoryNote; })));
    }
    box.appendChild(el("h3", "sub", "Complete (" + complete.length + ")"));
    box.appendChild(complete.length ? list(complete.map(function (a) { return a.app + " · " + a.details.name; })) : el("p", "empty", "None yet."));
  }

  /* ---------- 4 · merit ---------- */

  function loadMerit() {
    api("GET", "api/merit").then(function (m) {
      var c = cfg();
      var ties = c.tieBreakers.length ? c.tieBreakers.map(function (t, i) {
        if (t.kind === "criterion") { var k = c.criteria.filter(function (x) { return x.id === t.criterion; })[0]; return (i + 1) + ". higher " + (k ? k.name : "?"); }
        return (i + 1) + ". " + ({ older: "older first", younger: "younger first", earlier: "received earlier" })[t.kind];
      }).join(", ") : "none set";
      byId("merit-basis").textContent = "Score out of " + m.outOf + " = " + c.criteria.map(function (k) { return k.weight + " × " + k.name + " (marks ÷ maximum)"; }).join(" + ") +
        ". Shown to 3 decimals; ranked on the exact value. Tie-breakers: " + ties + "; then application number.";
      var probs = byId("merit-problems");
      clear(probs);
      m.problems.forEach(function (p) { probs.appendChild(el("p", "flash", p)).setAttribute("data-level", "bad"); });
      fillTable(byId("merit-table"), m.rows.map(function (r) {
        var how = el("div");
        if (r.unbroken) how.appendChild(chip("tie not settled by your rules", "red"));
        r.notes.forEach(function (n) { how.appendChild(el("span", "sub2", n)); });
        if (!r.notes.length) how.appendChild(el("span", "sub2", "by score"));
        var cat = el("div");
        cat.appendChild(document.createTextNode(r.counted ? catName(r.counted) : "open merit only"));
        if (r.categoryNote) cat.appendChild(el("span", "sub2", r.categoryNote));
        return [r.rank, r.app, r.name, r.score, cat, how];
      }));
      var empty = byId("merit-empty");
      empty.hidden = m.rows.length > 0;
      empty.textContent = "Nobody is on the merit list. " + m.notRanked.length + " active application(s) are not complete — see below. An empty list here never means there is nothing to do.";
      var nr = byId("not-ranked");
      clear(nr);
      if (!m.notRanked.length) nr.appendChild(el("p", "empty", "Every active application is on the list." + (m.withdrawn ? " " + m.withdrawn + " withdrawn." : "")));
      m.notRanked.forEach(function (n) {
        var r = el("div", "doc-row");
        r.appendChild(el("p", "what", n.app + " · " + n.name));
        r.appendChild(list(n.reasons));
        nr.appendChild(r);
      });
    }).catch(fail);
  }

  /* ---------- 5 · seats and offers ---------- */

  function renderOpenOffers() {
    var box = byId("open-offers");
    clear(box);
    var waiting = state.applicants.filter(function (a) { return a.offer && !a.withdrawn && !a.offer.response; });
    var accepted = state.applicants.filter(function (a) { return a.offer && !a.withdrawn && a.offer.response === "accepted"; });
    if (!waiting.length) box.appendChild(el("p", "empty", state.rounds.length ? "No offer is waiting for an answer." : "No round has been run yet."));
    waiting.forEach(function (a) {
      var r = el("div", "doc-row" + (a.overdue ? " bad" : ""));
      var head = el("div", "doc-head");
      head.appendChild(el("span", "what", a.app + " · " + a.details.name));
      head.appendChild(el("span", null, progName(a.offer.programme) + ", " + seatText(a.offer) + ", round " + a.offer.round));
      head.appendChild(a.overdue ? chip("past " + a.offer.respondBy + " with no answer", "red") : chip("answer by " + a.offer.respondBy, "amber"));
      r.appendChild(head);
      var ctl = el("div", "row-inline");
      var on = input("date");
      var note = input("text", "", "optional");
      ctl.appendChild(labelled("Answer came in on (blank = today)", on));
      ctl.appendChild(labelled("Note", note));
      var choices = [["accepted", "Accepted"], ["declined", "Declined"]];
      if (a.overdue) choices.push(["lapsed", "No answer: lapsed"]);
      choices.forEach(function (c) {
        ctl.appendChild(button(c[1], "btn ghost small", function () {
          post({ kind: "response", app: a.app, response: c[0], on: on.value, note: note.value }, a.app + ": " + c[0] + ".").catch(function () {});
        }));
      });
      r.appendChild(ctl);
      box.appendChild(r);
    });
    if (accepted.length) {
      box.appendChild(el("p", "hint", "Accepted (" + accepted.length + "): " + accepted.map(function (a) { return a.app + " " + progName(a.offer.programme); }).join(" · ") + ". If one of them leaves, withdraw the application in tab 2 and the seat goes back into the next round."));
    }
  }

  function renderRound(r, box, isPreview) {
    clear(box);
    var c = r.config;
    if (r.blocking && r.blocking.length) {
      box.appendChild(el("p", "what bad-text", "This round cannot be run yet:"));
      box.appendChild(list(r.blocking, "plain bad-list"));
    }
    if (r.warnings.length) {
      var w = el("div", "note");
      w.appendChild(el("p", "what", "Read before " + (isPreview ? "running" : "relying on") + " this round:"));
      w.appendChild(list(r.warnings));
      box.appendChild(w);
    }
    box.appendChild(el("h4", "sub3", (isPreview ? "Offers this round would make" : "Offers made") + " (" + r.offers.length + ")"));
    if (!r.offers.length) box.appendChild(el("p", "empty", "No offers: no free seat is wanted by anyone complete and waiting, or nobody is complete."));
    else {
      var t = el("table", "breakdown stack");
      var thead = el("thead"), tr = el("tr");
      ["Rank", "Application", "Name", "Programme", "Seat", "Choice", "Score"].forEach(function (h, i) { tr.appendChild(el("th", i === 6 ? "num" : "", h)); });
      thead.appendChild(tr); t.appendChild(thead); t.appendChild(el("tbody"));
      fillTable(t, r.offers.map(function (o) { return [o.rank, o.app, o.name, progName(o.programme, c), seatText(o, c), o.pref, o.score]; }));
      var wrap = el("div", "tablewrap"); wrap.tabIndex = 0; wrap.appendChild(t);
      box.appendChild(wrap);
    }
    box.appendChild(el("h4", "sub3", "Seats"));
    box.appendChild(list(r.seats.map(function (s) {
      var t = progName(s.programme, c) + " · " + catName(s.pool, c) + ": " + s.seats + " set up, " + s.held + " held from earlier rounds, " + s.offered + " offered now" +
        (s.converted ? ", " + s.converted + " given on open merit" : "") + ", " + s.vacant + " vacant";
      return s.note ? t + " — " + s.note : t;
    })));
    box.appendChild(el("h4", "sub3", "Waiting lists"));
    r.waitlists.forEach(function (wl) {
      var line = progName(wl.programme, c) + ": " + (wl.entries.length ? wl.entries.map(function (e) { return e.position + ". " + e.app + " " + e.name + " (rank " + e.rank + "; " + e.pools.join(" or ") + ")"; }).join(" · ") : "nobody waiting");
      box.appendChild(el("p", "waitline", line));
    });
  }

  byId("r-preview").addEventListener("click", function () {
    var by = byId("r-by").value;
    api("GET", "api/round/preview?respondBy=" + encodeURIComponent(by)).then(function (r) {
      lastPreview = r;
      renderRound(r, byId("round-preview"), true);
      byId("r-run").disabled = r.blocking.length > 0 || r.offers.length === 0;
      flash("Preview only: nothing is recorded until you run the round.", "");
    }).catch(fail);
  });
  byId("r-by").addEventListener("change", function () { byId("r-run").disabled = true; clear(byId("round-preview")); });

  byId("r-run").addEventListener("click", function () {
    byId("r-run").disabled = true;
    api("POST", "api/rounds", { respondBy: byId("r-by").value }).then(function (r) {
      flash("Round " + r.n + " run: " + plural(r.offers.length, "offer") + " issued. Print the letters in tab 6.", "ok");
      clear(byId("round-preview"));
      return load().then(loadRounds);
    }).catch(fail);
  });

  function loadRounds() {
    api("GET", "api/rounds").then(function (rounds) {
      var box = byId("rounds-done");
      clear(box);
      if (!rounds.length) box.appendChild(el("p", "empty", "None yet."));
      rounds.slice().reverse().forEach(function (r) {
        var d = el("details", "round");
        d.appendChild(el("summary", null, "Round " + r.n + " · run " + r.runOn + " · " + plural(r.offers.length, "offer") + " · answer by " + r.respondBy));
        var inner = el("div");
        renderRound(r, inner, false);
        d.appendChild(inner);
        box.appendChild(d);
      });
    }).catch(fail);
  }

  /* ---------- 6 · letters ---------- */

  function renderLetterPicker() {
    var sel = byId("l-app");
    var was = sel.value;
    clear(sel);
    var offered = state.applicants.filter(function (a) { return a.offer && !a.withdrawn; });
    if (!offered.length) sel.appendChild(option("", "Nobody has been offered a seat yet"));
    offered.forEach(function (a) { sel.appendChild(option(a.app, a.app + " · " + a.details.name + " · " + (a.offer.response || "no answer yet"))); });
    sel.value = was;
  }

  byId("l-show").addEventListener("click", function () {
    var app = byId("l-app").value;
    if (!app) { flash("Choose an application that has an offer.", "bad"); return; }
    api("GET", "api/letter?app=" + encodeURIComponent(app) + "&kind=" + encodeURIComponent(byId("l-kind").value)).then(function (l) {
      var art = byId("letter");
      clear(art);
      art.appendChild(el("p", "inst", l.institution || "Institution name not set"));
      art.appendChild(el("h3", null, l.title));
      art.appendChild(el("p", "dated", "Date: " + l.dated + " · Application " + l.app));
      art.appendChild(el("p", null, "To " + l.to));
      l.paragraphs.forEach(function (p) { art.appendChild(el("p", null, p)); });
      if (l.note) art.appendChild(el("p", "lnote", l.note));
      art.appendChild(el("p", "sign", "Signed for the institution: ______________________"));
      art.hidden = false;
      byId("l-print").disabled = false;
      flash("", "");
    }).catch(function (err) { byId("letter").hidden = true; byId("l-print").disabled = true; flash(err.message, "bad"); });
  });
  byId("l-app").addEventListener("change", function () { byId("letter").hidden = true; byId("l-print").disabled = true; });
  byId("l-kind").addEventListener("change", function () { byId("letter").hidden = true; byId("l-print").disabled = true; });
  byId("l-print").addEventListener("click", function () {
    document.body.classList.add("printing-letter");
    window.print();
    document.body.classList.remove("printing-letter");
  });

  /* ---------- 7 · register ---------- */

  function loadRegister() {
    fillTable(byId("reg-table"), state.applicants.map(function (a) {
      var offer = a.offer ? progName(a.offer.programme) + ", " + seatText(a.offer) + " (round " + a.offer.round + ")" : "";
      var answer = a.offer ? (a.offer.response ? a.offer.response + " " + a.offer.respondedOn : (a.overdue ? "overdue" : "waiting")) : "";
      return [a.app, a.details.name + (a.withdrawn ? " (withdrawn: " + a.withdrawNote + ")" : ""), a.details.receivedOn + " · " + a.details.via,
        a.missing.length ? "no: " + a.missing.join("; ") : "yes", offer, answer];
    }));
    api("GET", "api/log").then(function (lines) {
      fillTable(byId("log-table"), lines.map(function (l) {
        return [l.seq, l.recordedAt.replace("T", " ").slice(0, 16), l.app || "", l.text + (l.supersedes ? " (replaces #" + l.supersedes + ")" : "")];
      }));
    }).catch(fail);
  }

  load();
})();

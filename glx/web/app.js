// Copyright 2025 Oracynth, Inc.
// Licensed under the Apache License, Version 2.0.
//
// Single-page viewer for `glx serve` (issue #93): read-only by default, with
// person, relationship and event forms when the server runs with --edit
// (Phase 2).
// Vanilla JS, no build step, no external dependencies. Hash-based routing so
// the Go file server only ever serves the static shell; data comes from /api.

"use strict";

const SVG_NS = "http://www.w3.org/2000/svg";
const app = () => document.getElementById("app");

// ---------------------------------------------------------------------------
// Tiny DOM helpers (build with createElement so archive data is never injected
// as HTML — text always goes through textContent).
// ---------------------------------------------------------------------------

function h(tag, attrs, ...children) {
  const el = document.createElement(tag);
  if (attrs) {
    for (const [k, v] of Object.entries(attrs)) {
      if (v == null || v === false) continue;
      if (k === "class") el.className = v;
      else if (k.startsWith("on") && typeof v === "function") el.addEventListener(k.slice(2), v);
      else el.setAttribute(k, v);
    }
  }
  appendChildren(el, children);
  return el;
}

function appendChildren(el, children) {
  for (const child of children.flat(Infinity)) {
    if (child == null || child === false) continue;
    // Element.append() inserts strings/numbers as plain text (never parsed as
    // HTML) and appends DOM nodes as-is. No value passed here can become
    // markup, so user/URL/exception text reaching the DOM is always escaped.
    el.append(child);
  }
}

// safeHref returns url only if it uses a safe, non-script scheme. Archive data
// (e.g. imported from GEDCOM) can contain arbitrary URLs, so reject anything
// that isn't http(s)/mailto to avoid javascript: and data: URL injection.
function safeHref(url) {
  if (typeof url !== "string") return null;
  const trimmed = url.trim();
  // Return the trimmed value so imported data with surrounding whitespace still
  // produces a working link rather than one that validates but won't navigate.
  return /^(https?:|mailto:)/i.test(trimmed) ? trimmed : null;
}

// externalLink builds a new-tab anchor for an archive-supplied URL, or returns
// null when the URL is missing or uses an unsafe scheme.
function externalLink(url, label) {
  const href = safeHref(url);
  return href ? h("a", { href, target: "_blank", rel: "noopener noreferrer" }, label || href) : null;
}

// pendingNotice is a message for the next page shown: a save navigates away
// from its form, so there is nowhere on the form itself to put one.
let pendingNotice = "";

function render(node) {
  const root = app();
  root.replaceChildren(node);
  if (pendingNotice) {
    root.prepend(h("div", { class: "error", role: "alert" }, pendingNotice));
    pendingNotice = "";
  }
}

function showError(message) {
  render(h("div", { class: "error" }, message));
}

// navRow builds a table row that navigates to a hash route on click or on
// Enter/Space, and is keyboard-focusable (tabindex/role) so keyboard-only and
// assistive-tech users can use the list, not just mouse users.
function navRow(hash, cells) {
  return h("tr", {
    tabindex: "0",
    role: "link",
    onclick: () => navigate(hash),
    onkeydown: (e) => {
      if (e.key === "Enter" || e.key === " ") {
        e.preventDefault();
        navigate(hash);
      }
    },
  }, cells);
}

async function api(path) {
  const res = await fetch(path, { headers: { Accept: "application/json" } });
  if (!res.ok) {
    let detail = res.statusText;
    try {
      const body = await res.json();
      if (body && body.error) detail = body.error;
    } catch (_) { /* keep statusText */ }
    throw new Error(detail);
  }
  return res.json();
}

// apiSend makes a write request. The server accepts only same-origin JSON, so
// the Content-Type here is required, not decorative.
async function apiSend(method, path, body) {
  const res = await fetch(path, {
    method,
    headers: { Accept: "application/json", "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  let data = null;
  try { data = await res.json(); } catch (_) { /* empty body */ }
  if (!res.ok) throw new Error((data && data.error) || res.statusText);
  if (data && data.historyError) {
    pendingNotice = `Your change is saved, but it was not added to the history: ${data.historyError}`;
  }
  return data;
}

// isEditable reports whether the server was started with --edit. Asked once
// per page load; the answer cannot change while the server runs.
let editablePromise = null;
function isEditable() {
  if (!editablePromise) {
    editablePromise = api("/api/overview").then((o) => {
      if (o.editable) {
        document.querySelector(".footer .muted").textContent = "Editing enabled · glx serve --edit";
      }
      return Boolean(o.editable);
    }).catch(() => false);
  }
  return editablePromise;
}

let editOptionsPromise = null;
function editOptions() {
  if (!editOptionsPromise) editOptionsPromise = api("/api/edit/options");
  return editOptionsPromise;
}

// ---------------------------------------------------------------------------
// Formatting helpers
// ---------------------------------------------------------------------------

// lifespan prefers the server's display string, which keeps date qualifiers
// and ranges ("c. 1765 – 1830", "1756/1774 – 1826/1830"), over the bare
// numeric years.
function lifespan(ref) {
  if (ref.lifespan) return ref.lifespan;
  const birth = ref.birthYear;
  const death = ref.deathYear;
  if (birth && death) return `${birth}–${death}`;
  if (birth) return `b. ${birth}`;
  if (death) return `d. ${death}`;
  return "";
}

function sexClass(sex) {
  if (sex === "male") return "sex-male";
  if (sex === "female") return "sex-female";
  return "sex-unknown";
}

function personLink(ref) {
  const span = h("a", { href: `#/person/${encodeURIComponent(ref.id)}` }, ref.name || ref.id);
  const years = lifespan(ref);
  if (!years && !ref.detail) return span;
  return h("span", null, span, " ",
    h("span", { class: "ref-detail" }, ref.detail ? ref.detail : `(${years})`));
}

function setActiveNav(name) {
  document.querySelectorAll(".nav a").forEach((a) => {
    a.classList.toggle("active", a.getAttribute("data-nav") === name);
  });
}

// ---------------------------------------------------------------------------
// Dashboard
// ---------------------------------------------------------------------------

const COUNT_LABELS = {
  persons: "People", events: "Events", relationships: "Relationships",
  places: "Places", sources: "Sources", citations: "Citations",
  repositories: "Repositories", assertions: "Assertions", media: "Media",
};

async function viewDashboard() {
  setActiveNav("dashboard");
  const data = await api("/api/overview");

  const cards = h("div", { class: "cards" },
    Object.keys(COUNT_LABELS).map((key) =>
      h("div", { class: "card" },
        h("div", { class: "num" }, data.counts[key] ?? 0),
        h("div", { class: "label" }, COUNT_LABELS[key]))));

  const sections = [
    h("h1", null, "Archive overview"),
    h("p", { class: "subtitle" }, data.archivePath),
    cards,
  ];

  if (data.confidence && data.confidence.length) {
    sections.push(h("h2", null, "Assertion confidence"));
    sections.push(h("div", { class: "panel" },
      data.confidence.map((row) => barRow(row.level, row.count, row.percent))));
  }

  if (data.coverage && data.coverage.length) {
    sections.push(h("h2", null, "Evidence coverage"));
    sections.push(h("p", { class: "muted" },
      "Percentages measure assertion reachability, including unsourced or disproven assertions and place ancestors as gazetteer scaffolding. They do not measure sourcing or proof."));
    sections.push(h("div", { class: "panel" },
      data.coverage.map((row) =>
        barRow(row.label, `${row.covered}/${row.total}`, row.percent))));
  }

  render(h("div", null, sections));
}

function barRow(label, value, percent) {
  return h("div", { class: "bar-row" },
    h("div", null, label),
    h("div", { class: "bar-track" },
      h("div", { class: "bar-fill", style: `width:${Math.max(0, Math.min(100, percent)).toFixed(1)}%` })),
    h("div", { class: "bar-num" }, `${value} · ${percent.toFixed(0)}%`));
}

// ---------------------------------------------------------------------------
// People list
// ---------------------------------------------------------------------------

async function viewPersons() {
  setActiveNav("persons");
  const data = await api("/api/persons");
  const persons = data.persons || [];

  const tbody = h("tbody");
  const rows = persons.map((p) => {
    const tr = navRow(`#/person/${encodeURIComponent(p.id)}`, [
      h("td", null, p.name),
      h("td", { class: "years" }, lifespan(p)),
      h("td", { class: "muted" }, p.sex || ""),
    ]);
    tr.dataset.name = (p.name || "").toLowerCase();
    return tr;
  });
  appendChildren(tbody, rows);

  const search = h("input", {
    class: "search",
    type: "search",
    placeholder: `Filter ${persons.length} people…`,
    oninput: (e) => {
      const q = e.target.value.toLowerCase();
      rows.forEach((tr) => {
        tr.style.display = tr.dataset.name.includes(q) ? "" : "none";
      });
    },
  });

  const table = h("table", null,
    h("thead", null, h("tr", null,
      h("th", null, "Name"), h("th", null, "Lifespan"), h("th", null, "Sex"))),
    tbody);

  const editable = await isEditable();

  render(h("div", null,
    h("h1", null, "People"),
    editable ? h("div", { class: "toolbar" },
      h("a", { class: "btn", href: "#/new-person" }, "+ Add person")) : null,
    persons.length ? search : null,
    persons.length ? table : h("p", { class: "muted" }, "No people in this archive.")));
}

// ---------------------------------------------------------------------------
// Person detail
// ---------------------------------------------------------------------------

async function viewPerson(id) {
  setActiveNav("persons");
  const [p, editable] = await Promise.all([
    api(`/api/persons/${encodeURIComponent(id)}`),
    isEditable(),
  ]);

  const badges = h("div", { class: "badges" });
  if (p.sex) badges.appendChild(h("span", { class: `badge ${sexClass(p.sex)}` }, p.sex));
  if (p.gender && p.gender !== p.sex) badges.appendChild(h("span", { class: "badge" }, p.gender));
  if (p.living) badges.appendChild(h("span", { class: "badge living" }, "living"));

  const altNames = (p.names || []).slice(1);

  const sections = [
    h("div", { class: "crumbs" }, h("a", { href: "#/persons" }, "People"), " / ", p.names[0] || id),
    h("h1", null, p.names[0] || id),
    altNames.length ? h("p", { class: "subtitle" }, "Also: " + altNames.join(" · ")) : null,
    badges,
    h("div", { class: "toolbar" },
      h("a", { class: "btn", href: `#/tree/${encodeURIComponent(id)}` }, "🌳 View family tree"),
      editable ? h("a", { class: "btn", href: `#/edit/${encodeURIComponent(id)}` }, "✎ Edit") : null,
      editable ? h("a", { class: "btn", href: `#/new-event/${encodeURIComponent(id)}` }, "+ Add event") : null),
  ];

  if (p.vitals && p.vitals.length) {
    sections.push(h("h2", null, "Vital events"));
    sections.push(h("div", { class: "panel" }, h("ul", { class: "timeline" }, p.vitals.map((ev) => eventRow(ev, editable && id)))));
  }

  if (p.facts && p.facts.length) {
    sections.push(h("h2", null, "Occupation and residence"));
    sections.push(h("div", { class: "panel" }, h("ul", { class: "timeline" }, p.facts.map((fact) => h("li", null,
      h("span", { class: "date" }, fact.date || "—"),
      h("span", null, h("span", { class: "etype" }, fact.label), ` — ${fact.value}`))))));
  }

  sections.push(familySection(p.family));
  if (editable) sections.push(...await Promise.all([relationshipsSection(id), addRelativeSection(id)]));

  if (p.events && p.events.length) {
    sections.push(h("h2", null, `Timeline (${p.events.length})`));
    sections.push(h("div", { class: "panel" }, h("ul", { class: "timeline" }, p.events.map((ev) => eventRow(ev, editable && id)))));
  }

  if (p.assertions && p.assertions.length) {
    sections.push(h("h2", null, `Assertions (${p.assertions.length})`));
    sections.push(h("div", { class: "panel" }, p.assertions.map(assertionRow)));
  }

  if (p.notes && p.notes.length) {
    sections.push(h("h2", null, "Notes"));
    sections.push(h("div", { class: "panel" }, p.notes.map((n) => h("p", null, n))));
  }

  render(h("div", null, sections));
}

// eventRow is one line of a timeline. editFrom is the person whose page it is
// on when events can be edited, and false otherwise.
function eventRow(ev, editFrom) {
  const place = ev.place ? ` — ${ev.place}` : "";
  return h("li", null,
    h("span", { class: "date" }, ev.date || "—"),
    h("span", null,
      h("span", { class: "etype" }, ev.typeLabel || ev.type),
      place,
      ev.role && ev.role !== "principal" && ev.role !== "subject"
        ? h("span", { class: "role" }, ` (${ev.role})`) : null,
      editFrom ? h("a", {
        class: "edit-link",
        href: `#/edit-event/${encodeURIComponent(ev.id)}/${encodeURIComponent(editFrom)}`,
        "aria-label": `Edit ${ev.typeLabel || ev.type}${ev.date ? `, ${ev.date}` : ""}`,
      }, "✎ Edit") : null));
}

function familySection(family) {
  if (!family) return null;
  const cols = [
    familyColumn("Parents", family.parents),
    familyColumn("Spouses", family.spouses),
    familyColumn("Children", family.children),
    familyColumn("Siblings", family.siblings),
  ].filter(Boolean);
  if (!cols.length) return null;
  return h("div", null,
    h("h2", null, "Family"),
    h("div", { class: "panel" }, h("div", { class: "family-grid" }, cols)));
}

function familyColumn(title, refs) {
  if (!refs || !refs.length) return null;
  return h("div", { class: "family-col" },
    h("h3", null, `${title} (${refs.length})`),
    h("ul", null, refs.map((r) => h("li", null, personLink(r)))));
}

function assertionRow(a) {
  const claim = a.property
    ? `${prettyProperty(a.property)}: ${a.value || "—"}`
    : (a.value || "(claim)");
  const head = h("div", { class: "claim" }, claim);
  if (a.confidence) {
    head.appendChild(h("span", { class: `conf conf-${a.confidence}` }, a.confidence));
  }
  const parts = [head];
  if (a.date) parts.push(h("div", { class: "meta" }, a.date));
  if (a.evidence && a.evidence.length) {
    parts.push(h("ul", { class: "evidence" }, a.evidence.map(evidenceRow)));
  } else {
    parts.push(h("div", { class: "meta" }, "⚠ no evidence cited"));
  }
  return h("div", { class: "assertion" }, parts);
}

function evidenceRow(ev) {
  const label = ev.sourceTitle || ev.sourceId || ev.citationId || "source";
  const text = ev.locator ? `${label} — ${ev.locator}` : label;
  const link = ev.sourceId
    ? h("a", { href: `#/source/${encodeURIComponent(ev.sourceId)}` }, text)
    : document.createTextNode(text);
  const li = h("li", null, link);
  const url = safeHref(ev.url);
  if (url) {
    li.appendChild(document.createTextNode(" "));
    li.appendChild(h("a", { href: url, target: "_blank", rel: "noopener noreferrer" }, "↗"));
  }
  return li;
}

function prettyProperty(p) {
  return p.replace(/_/g, " ").replace(/\b\w/g, (c) => c.toUpperCase());
}

// ---------------------------------------------------------------------------
// Editing (glx serve --edit)
// ---------------------------------------------------------------------------

// NAME_FIELDS are the structured name parts, in display order, keyed as the
// /api person form keys them.
const NAME_FIELDS = [
  ["prefix", "Prefix"], ["given", "Given name"], ["nickname", "Nickname"],
  ["surnamePrefix", "Surname prefix"], ["surname", "Surname"], ["suffix", "Suffix"],
];

// Relationship types the "add relative" form offers for each relation; only
// those the archive's vocabulary defines are shown.
const RELATION_TYPES = {
  parent: ["biological_parent_child", "parent_child", "adoptive_parent_child", "foster_parent_child", "step_parent", "guardian", "godparent"],
  child: ["biological_parent_child", "parent_child", "adoptive_parent_child", "foster_parent_child", "step_parent", "guardian", "godparent"],
  spouse: ["marriage", "civil_union", "common_law_marriage", "partner"],
};

function field(label, input) {
  return h("label", { class: "field" }, h("span", null, label), input);
}

function vocabSelect(name, options, value, disabled) {
  const known = options.some((o) => o.key === value);
  return h("select", { name, disabled: disabled ? "disabled" : null },
    h("option", { value: "" }, "(not set)"),
    !known && value ? h("option", { value, selected: "selected" }, value) : null,
    options.map((o) => h("option", { value: o.key, selected: o.key === value ? "selected" : null }, o.label)));
}

function formError(form) {
  let box = form.querySelector(":scope > .error");
  if (!box) {
    box = h("div", { class: "error", role: "alert" });
    form.prepend(box);
  }
  return box;
}

// datedValueRows edits a property that can change over time: rows of a value
// and a date. makeValue builds the control for a value, as placePicker does.
function datedValueRows(label, recorded, makeValue) {
  if (!recorded.editable) {
    return {
      box: h("p", { class: "muted" }, `${label} is stored in a way this form cannot edit. Edit it in a text editor; the other fields can still be changed here.`),
      addButton: null,
      values: () => null,
    };
  }
  const rows = [];
  const box = h("div");
  function addRow(value, index) {
    const what = makeValue(value.value);
    const date = h("input", { type: "text", value: value.date, placeholder: "1870 or FROM 1860 TO 1880" });
    const row = { value: () => ({ index, value: what.value(), date: date.value }) };
    const el = h("div", null,
      h("div", { class: "field-grid" },
        field(label, what.input), what.list,
        field(`${label} date`, date),
        h("div", { class: "field-action" }, what.openButton,
          h("button", {
            class: "btn", type: "button", "aria-label": `Remove this ${label.toLowerCase()}`,
            onclick: () => {
              rows.splice(rows.indexOf(row), 1);
              el.remove();
            },
          }, "Remove"))),
      what.panel);
    rows.push(row);
    box.append(el);
    return what.input;
  }
  recorded.values.forEach(addRow);
  return {
    box,
    addButton: h("button", {
      class: "btn", type: "button", onclick: () => addRow({ value: "", date: "" }).focus(),
    }, `+ ${label}`),
    values: () => rows.map((row) => row.value()),
  };
}

function textValue(value) {
  const input = h("input", { type: "text", value });
  return { input, value: () => input.value };
}

// personDetailFields are the fields only the "edit" form has.
function personDetailFields(state, options, places) {
  const occupation = datedValueRows("Occupation", state.occupation, textValue);
  const residence = datedValueRows("Residence", state.residence, (id) => placePicker(places, options.placeTypes, id));
  const notes = noteBoxes(state.notes);
  return {
    contents: [occupation.box, residence.box, noteFields(notes)],
    buttons: [occupation.addButton, residence.addButton],
    body: () => ({
      occupation: occupation.values(), residence: residence.values(), notes: notes.map((box) => box.value),
    }),
  };
}

// personForm renders the name/sex/gender form shared by "add" and "edit".
// details are the fields only "edit" has.
// state is the server's form state (or blank for a new person).
function personForm(state, options, submitLabel, onSubmit, details) {
  const nameInputs = NAME_FIELDS.map(([key, label]) =>
    field(label, h("input", {
      name: key, type: "text", value: (state.name && state.name[key]) || "",
      disabled: state.nameEditable === false ? "disabled" : null,
    })));

  let nameNote = null;
  if (state.nameEditable === false) {
    nameNote = "This person has more than one name. Edit names in a text editor; the other fields can still be changed here.";
  } else if (state.nameValue && !state.nameStructured) {
    nameNote = `The name is stored as “${state.nameValue}” without separate parts. Leave the parts empty to keep it; filling them in replaces it.`;
  }

  const form = h("form", { class: "panel edit-form" },
    assertionsNote(state.assertions, "person"),
    nameNote ? h("p", { class: "muted" }, nameNote) : null,
    h("div", { class: "field-grid" }, nameInputs),
    h("div", { class: "field-grid" },
      field("Sex", vocabSelect("sex", options.sex, state.sex || "", state.sexEditable === false)),
      field("Gender", vocabSelect("gender", options.gender, state.gender || "", state.genderEditable === false))),
    details ? details.contents : null,
    h("div", { class: "toolbar" }, h("button", { class: "btn primary", type: "submit" }, submitLabel), details ? details.buttons : null));

  form.addEventListener("submit", async (e) => {
    e.preventDefault();
    const button = form.querySelector("button[type=submit]");
    button.disabled = true;
    const name = {};
    for (const [key] of NAME_FIELDS) name[key] = form.elements[key].value;
    try {
      await onSubmit({ name, sex: form.elements.sex.value, gender: form.elements.gender.value, ...(details ? details.body() : {}) });
    } catch (err) {
      formError(form).textContent = err.message || String(err);
      button.disabled = false;
    }
  });
  return form;
}

async function viewNewPerson() {
  setActiveNav("persons");
  const options = await editOptions();
  render(h("div", null,
    h("div", { class: "crumbs" }, h("a", { href: "#/persons" }, "People"), " / New person"),
    h("h1", null, "Add person"),
    personForm({}, options, "Add person", async (body) => {
      const created = await apiSend("POST", "/api/persons", body);
      navigate(`#/person/${encodeURIComponent(created.id)}`);
    })));
}

async function viewEditPerson(id) {
  setActiveNav("persons");
  const [state, options, placeList] = await Promise.all([
    api(`/api/persons/${encodeURIComponent(id)}/edit`),
    editOptions(),
    api("/api/edit/places"),
  ]);
  const back = `#/person/${encodeURIComponent(id)}`;
  render(h("div", null,
    h("div", { class: "crumbs" }, h("a", { href: back }, id), " / Edit"),
    h("h1", null, "Edit person"),
    h("p", { class: "subtitle" }, `Saves to persons/${id.toLowerCase()}.glx`),
    personForm(state, options, "Save", async (body) => {
      await apiSend("PUT", `/api/persons/${encodeURIComponent(id)}`, { version: state.version, ...body });
      navigate(back);
    }, personDetailFields(state, options, placeList.places || []))));
}

let pickerCount = 0;

// picker is a text box that suggests matches as the user types, for lists too
// long for a <select>. items are {id, name, label}; selectedId is the one chosen
// at first. The box holds text, so value() maps it back to an ID with pickedID.
function picker(what, items, required, selectedId) {
  const listId = `picker-${++pickerCount}`;
  // A chosen item missing from the list is still shown, so that saving does not
  // silently clear it.
  if (selectedId && !items.some((item) => item.id === selectedId)) {
    items = [...items, { id: selectedId, name: selectedId, label: selectedId }];
  }
  const selected = items.find((item) => item.id === selectedId);
  const input = h("input", {
    type: "text", value: selected ? suggestion(selected) : null, list: listId, autocomplete: "off", required: required ? "required" : null,
    placeholder: `Type to search ${items.length}…`,
  });
  const list = h("datalist", { id: listId }, items.map((item) => h("option", { value: suggestion(item) })));
  return {
    input,
    list,
    value: () => pickedID(what, items, input.value),
    // choose adds an item made since the picker was built and selects it.
    choose(item) {
      items = [...items, item];
      list.append(h("option", { value: suggestion(item) }));
      input.value = suggestion(item);
    },
  };
}

function suggestion(item) {
  return `${item.label} · ${item.id}`;
}

// pickedID returns the ID the text in a picker stands for: a suggestion, or a
// name typed in full when only one item has it. Anything else throws, because
// a half-typed or shared name must not be saved as "not set" or as a guess.
function pickedID(what, items, value) {
  const text = value.trim();
  if (!text) return "";
  const chosen = items.find((item) => suggestion(item) === text);
  if (chosen) return chosen.id;

  const typed = text.toLowerCase();
  const named = items.filter((item) => [item.name, item.label].some((s) => s && s.toLowerCase() === typed));
  if (named.length === 1) return named[0].id;
  throw new Error(named.length
    ? `“${text}” matches more than one ${what}. Choose one from the suggestions.`
    : `“${text}” does not match any ${what} you can choose here. Choose one from the suggestions.`);
}

function personItems(persons) {
  return persons.map((p) => {
    const years = lifespan(p);
    return { id: p.id, name: p.name, label: years ? `${p.name} (${years})` : p.name };
  });
}

// choice is a <select>, required unless told otherwise. A recorded value the
// options leave out is kept as a choice of its own.
function choice(opts, selected, required = true) {
  return h("select", { required: required ? "required" : null },
    h("option", { value: "" }, required ? "(choose)" : "(not set)"),
    selected && !opts.some((o) => o.key === selected)
      ? h("option", { value: selected, selected: "selected" }, selected) : null,
    opts.map((o) => h("option", { value: o.key, selected: o.key === selected ? "selected" : null }, o.label)));
}

function noteBoxes(texts) {
  return (texts && texts.length ? texts : [""]).map((text) => {
    const box = h("textarea", { rows: "3" });
    box.value = text;
    return box;
  });
}

function noteFields(boxes) {
  return boxes.map((box, i) => field(boxes.length > 1 ? `Note ${i + 1}` : "Notes", box));
}

// participantRows is the list of people in an event or relationship form.
// recorded says the participants are ones the archive already has: their
// person is fixed, because an age or a note recorded for one person must not
// pass to another. what names the record in the removal question.
function participantRows(participants, { roles, persons, recorded, what, labels }) {
  const rows = [];
  const box = h("div");
  function addRow(el, row) {
    rows.push(row);
    box.append(el);
  }
  function removeButton(row, question) {
    return h("div", { class: "field-action" },
      h("button", {
        class: "btn", type: "button",
        onclick: (e) => {
          if (question && !window.confirm(question)) return;
          rows.splice(rows.indexOf(row), 1);
          e.target.closest(".field-grid").remove();
        },
      }, "Remove"));
  }

  participants.forEach((p, index) => {
    // A role is not required of a participant recorded without one.
    const role = choice(roles, p.role, Boolean(p.role) || !recorded);
    const row = {
      value: () => (recorded ? { index, role: role.value } : { personId: p.personId, role: role.value }),
    };
    addRow(h("div", { class: "field-grid" },
      field(labels.recorded, h("input", { type: "text", value: p.name, disabled: "disabled" })),
      field(`Role of ${p.name}`, role),
      recorded ? removeButton(row, p.hasDetails
        ? `More is recorded about ${p.name} in this ${what}, such as ${labels.detail}. Removing them removes that too. Remove?` : "") : null), row);
  });

  // A person added here gets no default role: nothing here can tell whether
  // they were a witness or a parent.
  const others = personItems(persons);
  function addPerson() {
    const who = picker("person", others, true);
    const role = choice(roles);
    const row = { value: () => ({ personId: who.value(), role: role.value }) };
    addRow(h("div", { class: "field-grid" },
      field(labels.added, who.input), who.list,
      field("Role", role),
      removeButton(row)), row);
    who.input.focus();
  }

  return {
    box,
    addButton: others.length ? h("button", { class: "btn", type: "button", onclick: addPerson }, "+ Another person") : null,
    values: () => rows.map((row) => row.value()),
  };
}

function assertionsNote(count, what) {
  if (!count) return null;
  return h("p", { class: "muted" },
    `The archive has ${count === 1 ? "an assertion" : `${count} assertions`} about this ${what}. Saving here does not change ${count === 1 ? "it" : "them"}.`);
}

// removeRecordButton removes the event or relationship whose edit form it is in.
function removeRecordButton(what, url, state, back) {
  return h("button", {
    class: "btn danger", type: "button",
    onclick: async (e) => {
      const button = e.currentTarget;
      if (!window.confirm(`Remove this ${what} from the archive? Everything recorded in it is removed, including anything this form does not show. The people stay.`)) return;
      button.disabled = true;
      try {
        await apiSend("DELETE", url, { version: state.version });
        navigate(back);
      } catch (err) {
        formError(button.form).textContent = err.message || String(err);
        button.disabled = false;
      }
    },
  }, `Remove ${what}`);
}

// recordForm wraps an event's or relationship's fields with its buttons. body
// builds the request; what it throws is shown in the form.
function recordForm(contents, submitLabel, extraButtons, back, body, onSubmit) {
  const submit = h("button", { class: "btn primary", type: "submit" }, submitLabel);
  const form = h("form", { class: "panel edit-form" },
    contents,
    h("div", { class: "toolbar" }, submit, h("a", { class: "btn", href: back }, "Cancel"), extraButtons));
  form.addEventListener("submit", async (e) => {
    e.preventDefault();
    submit.disabled = true;
    try {
      await onSubmit(body());
      navigate(back);
    } catch (err) {
      formError(form).textContent = err.message || String(err);
      submit.disabled = false;
    }
  });
  return form;
}

// placePicker is a picker with a button to record a place the archive does not
// have yet. It saves the place by itself, so the form around it keeps what was
// typed there. panel holds the new place's fields while they are open.
function placePicker(places, placeTypes, selectedId) {
  const place = picker("place", places, false, selectedId);
  const panel = h("div");
  const openButton = h("button", { class: "btn", type: "button", onclick: open }, "+ New place");
  let started = () => false;

  function close() {
    panel.replaceChildren();
    started = () => false;
    openButton.disabled = false;
    place.input.focus();
  }

  function open() {
    // Text that matches no place is most likely the name of the missing one.
    let typed = "";
    try { place.value(); } catch (_) { typed = place.input.value.trim(); }
    const name = h("input", { type: "text", value: typed });
    const type = choice(placeTypes, "", false);
    const parent = picker("place", places, false);
    const add = h("button", { class: "btn", type: "button", onclick: save }, "Add place");
    const box = h("div", {
      class: "panel new-place", role: "group", "aria-label": "New place",
      // Enter here must not submit the event form around it.
      onkeydown: (e) => {
        if (e.key !== "Enter" || e.target.tagName !== "INPUT") return;
        e.preventDefault();
        if (e.target === name) add.click();
      },
    },
      h("div", { class: "field-grid" },
        field("Name of the new place", name),
        field("Type of place", type),
        field("Within (place)", parent.input), parent.list),
      h("p", { class: "muted" }, "The place is saved as soon as you add it, even if you then leave this form without saving."),
      h("div", { class: "toolbar" }, add, h("button", { class: "btn", type: "button", onclick: close }, "Cancel new place")));

    async function save() {
      add.disabled = true;
      try {
        const body = { name: name.value.trim(), type: type.value, parentId: parent.value() };
        const saved = await apiSend("POST", "/api/places", body);
        const within = places.find((p) => p.id === body.parentId);
        const item = { id: saved.id, name: body.name, label: within ? `${body.name}, ${within.label}` : body.name };
        place.choose(item);
        places.push(item); // for every other picker built from this list
        close();
      } catch (err) {
        formError(box).textContent = err.message || String(err);
        add.disabled = false;
      }
    }

    started = () => Boolean(name.value.trim() || type.value || parent.input.value.trim());
    openButton.disabled = true;
    panel.replaceChildren(box);
    name.focus();
  }

  return {
    input: place.input,
    list: place.list,
    openButton,
    panel,
    value() {
      if (started()) throw new Error("The new place is not added yet. Add it or cancel it first.");
      return place.value();
    },
  };
}

// eventForm renders the event form shared by "add" and "edit". state is the
// server's form state, or for a new event just the participant whose page it
// was opened from.
function eventForm(state, { options, persons, places }, submitLabel, back, onSubmit, removeButton) {
  const editing = state.id !== undefined;
  const title = editing ? h("input", { type: "text", value: state.title }) : null;
  const type = choice(options.eventTypes, state.type);
  const date = h("input", { type: "text", value: state.date || "", placeholder: "1850-03-15 or ABT 1850" });
  const place = placePicker(places, options.placeTypes, state.placeId);
  const notes = noteBoxes(state.notes);
  // Someone already taking part can be chosen again only on a recorded event,
  // where they may hold a second role.
  const opener = editing ? "" : state.participants[0].personId;
  const people = participantRows(state.participants, {
    roles: options.eventRoles, persons: persons.filter((p) => p.id !== opener), recorded: editing, what: "event",
    labels: { recorded: "Taking part", added: "Also taking part", detail: "an age or a note" },
  });

  return recordForm([
    assertionsNote(state.assertions, "event"),
    h("div", { class: "field-grid" },
      title ? field("Title", title) : null,
      field("Event type", type),
      field("Date", date),
      field("Place", place.input), place.list,
      h("div", { class: "field-action" }, place.openButton)),
    place.panel,
    people.box,
    noteFields(notes),
  ], submitLabel, [people.addButton, removeButton], back, () => {
    const body = { type: type.value, date: date.value, placeId: place.value(), participants: people.values() };
    const texts = notes.map((box) => box.value);
    return editing ? { ...body, title: title.value, notes: texts } : { ...body, notes: texts[0] };
  }, onSubmit);
}

async function eventFormChoices() {
  const [options, people, places] = await Promise.all([
    editOptions(), api("/api/persons"), api("/api/edit/places"),
  ]);
  return { options, persons: people.persons || [], places: places.places || [] };
}

// viewNewEvent is the "add event" form for a person: what happened, when,
// where, and who else took part.
async function viewNewEvent(id) {
  setActiveNav("persons");
  const choices = await eventFormChoices();
  const person = choices.persons.find((p) => p.id === id);
  if (!person) throw new Error(`person not found: ${id}`);
  const back = `#/person/${encodeURIComponent(id)}`;
  const state = { participants: [{ personId: id, name: person.name, role: "principal" }] };
  render(h("div", null,
    h("div", { class: "crumbs" }, h("a", { href: back }, person.name), " / New event"),
    h("h1", null, "Add event"),
    eventForm(state, choices, "Add event", back, (body) => apiSend("POST", "/api/events", body))));
}

// viewEditEvent edits a recorded event. personId is whose page it was opened
// from, which saving returns to.
async function viewEditEvent(id, personId) {
  setActiveNav("persons");
  const url = `/api/events/${encodeURIComponent(id)}`;
  const [state, choices] = await Promise.all([api(`${url}/edit`), eventFormChoices()]);
  const person = choices.persons.find((p) => p.id === personId);
  const back = person ? `#/person/${encodeURIComponent(personId)}` : "#/persons";
  render(h("div", null,
    h("div", { class: "crumbs" }, h("a", { href: back }, person ? person.name : "People"), " / Edit event"),
    h("h1", null, "Edit event"),
    h("p", { class: "subtitle" }, `Saves to ${state.file}`),
    eventForm(state, choices, "Save", back, (body) => apiSend("PUT", url, { version: state.version, ...body }),
      removeRecordButton("event", url, state, back))));
}

// viewEditRelationship edits a recorded relationship. personId is whose page it
// was opened from, which saving returns to.
async function viewEditRelationship(id, personId) {
  setActiveNav("persons");
  const url = `/api/relationships/${encodeURIComponent(id)}`;
  const [state, options, people, eventList] = await Promise.all([
    api(`${url}/edit`), editOptions(), api("/api/persons"), api("/api/edit/events"),
  ]);
  const persons = people.persons || [];
  const events = eventList.events || [];
  const person = persons.find((p) => p.id === personId);
  const back = person ? `#/person/${encodeURIComponent(personId)}` : "#/persons";

  const type = choice(options.relationshipTypes, state.type);
  const start = picker("event", events, false, state.startEventId);
  const end = picker("event", events, false, state.endEventId);
  const notes = noteBoxes(state.notes);
  const present = new Set(state.participants.map((p) => p.personId));
  const rows = participantRows(state.participants, {
    roles: options.relationshipRoles, persons: persons.filter((p) => !present.has(p.id)), recorded: true, what: "relationship",
    labels: { recorded: "Person", added: "Person", detail: "a note or their name as written in the source" },
  });

  render(h("div", null,
    h("div", { class: "crumbs" }, h("a", { href: back }, person ? person.name : "People"), " / Edit relationship"),
    h("h1", null, "Edit relationship"),
    h("p", { class: "subtitle" }, `Saves to ${state.file}`),
    recordForm([
      assertionsNote(state.assertions, "relationship"),
      h("div", { class: "field-grid" },
        field("Relationship type", type),
        field("Started with (event)", start.input), start.list,
        field("Ended with (event)", end.input), end.list),
      rows.box,
      noteFields(notes),
    ], "Save", [rows.addButton, removeRecordButton("relationship", url, state, back)], back, () => ({
      version: state.version,
      type: type.value,
      startEventId: start.value(),
      endEventId: end.value(),
      participants: rows.values(),
      notes: notes.map((box) => box.value),
    }), (body) => apiSend("PUT", url, body))));
}

// relationshipsSection lists the relationship records a person is in, each with
// a link to edit it. The family section above it names the relatives, whichever
// records they come from.
async function relationshipsSection(id) {
  const { relationships } = await api(`/api/persons/${encodeURIComponent(id)}/relationships`);
  if (!relationships.length) return null;
  return h("div", null,
    h("h2", null, `Relationships (${relationships.length})`),
    h("div", { class: "panel" }, h("ul", { class: "timeline relationships" }, relationships.map((rel) => {
      const people = rel.participants.map((p) => (p.role ? `${p.name} (${p.role})` : p.name)).join(", ");
      return h("li", null, h("span", null,
        h("span", { class: "etype" }, rel.typeLabel), ` — ${people}`,
        h("a", {
          class: "edit-link",
          href: `#/edit-relationship/${encodeURIComponent(rel.id)}/${encodeURIComponent(id)}`,
          "aria-label": `Edit ${rel.typeLabel}: ${people}`,
        }, "✎ Edit")));
    }))));
}

// addRelativeSection is the person page's "add parent / child / spouse" form,
// linking the person to someone already in the archive.
async function addRelativeSection(id) {
  const [options, people] = await Promise.all([editOptions(), api("/api/persons")]);
  const others = (people.persons || []).filter((p) => p.id !== id);
  const vocab = new Map(options.relationshipTypes.map((o) => [o.key, o.label]));

  const typeSelect = h("select", { name: "type" });
  const relationSelect = h("select", {
    name: "relation",
    onchange: () => fillTypes(),
  }, ["parent", "child", "spouse"].map((r) => h("option", { value: r }, r)));
  function fillTypes() {
    const keys = RELATION_TYPES[relationSelect.value].filter((k) => vocab.has(k));
    typeSelect.replaceChildren(...keys.map((k) => h("option", { value: k }, vocab.get(k))));
  }
  fillTypes();

  const relative = picker("person", personItems(others), true);

  const form = h("form", { class: "panel edit-form" },
    h("div", { class: "field-grid" },
      field("Add a", relationSelect),
      field("Who", relative.input), relative.list,
      field("Relationship type", typeSelect)),
    h("div", { class: "toolbar" },
      h("button", { class: "btn primary", type: "submit", disabled: others.length ? null : "disabled" }, "Add relationship"),
      h("a", { class: "btn", href: "#/new-person" }, "+ New person first")));

  form.addEventListener("submit", async (e) => {
    e.preventDefault();
    try {
      await apiSend("POST", "/api/relationships", {
        type: typeSelect.value,
        personId: id,
        relativeId: relative.value(),
        relation: relationSelect.value,
      });
      route();
    } catch (err) {
      formError(form).textContent = err.message || String(err);
    }
  });

  return h("div", null, h("h2", null, "Add relative"), form);
}

// ---------------------------------------------------------------------------
// Family tree (SVG pedigree / descendancy)
// ---------------------------------------------------------------------------

const TREE_DIR_KEY = "glx.tree.dir";
const TREE_GEN_KEY = "glx.tree.gen";

async function viewTree(id) {
  setActiveNav("persons");
  const dir = sessionStorage.getItem(TREE_DIR_KEY) || "ancestors";
  const gen = parseInt(sessionStorage.getItem(TREE_GEN_KEY) || "4", 10);
  const data = await api(`/api/persons/${encodeURIComponent(id)}/tree?dir=${dir}&gen=${gen}`);

  const dirButton = (value, label) =>
    h("button", {
      class: "btn" + (dir === value ? " active" : ""),
      onclick: () => { sessionStorage.setItem(TREE_DIR_KEY, value); viewTree(id).catch((e) => showError(e.message)); },
    }, label);

  const genSelect = h("select", {
    onchange: (e) => { sessionStorage.setItem(TREE_GEN_KEY, e.target.value); viewTree(id).catch((err) => showError(err.message)); },
  }, [2, 3, 4, 5, 6, 8, 10].map((n) =>
    h("option", { value: n, selected: n === gen ? "selected" : null }, `${n} generations`)));

  const toolbar = h("div", { class: "toolbar" },
    h("a", { class: "btn", href: `#/person/${encodeURIComponent(id)}` }, "← Profile"),
    dirButton("ancestors", "Ancestors"),
    dirButton("descendants", "Descendants"),
    genSelect);

  render(h("div", null,
    h("h1", null, data.root.name || id),
    h("p", { class: "subtitle" }, dir === "ancestors" ? "Pedigree chart" : "Descendancy chart"),
    toolbar,
    h("div", { class: "tree-wrap" }, buildTreeSVG(data.root))));
}

// buildTreeSVG lays out a nested tree left-to-right: depth → x column, and each
// node centered on its children. Leaves stack vertically.
function buildTreeSVG(root) {
  const COL_W = 200, ROW_H = 64, BOX_W = 168, BOX_H = 46, PAD = 16;

  let leaf = 0;
  let maxDepth = 0;
  (function layout(node, depth) {
    node._x = depth * COL_W + PAD;
    maxDepth = Math.max(maxDepth, depth);
    if (node.children && node.children.length) {
      node.children.forEach((c) => layout(c, depth + 1));
      const first = node.children[0]._y;
      const last = node.children[node.children.length - 1]._y;
      node._y = (first + last) / 2;
    } else {
      node._y = leaf * ROW_H + PAD;
      leaf += 1;
    }
  })(root, 0);

  const width = (maxDepth + 1) * COL_W + PAD;
  const height = Math.max(leaf, 1) * ROW_H + PAD;

  const svg = document.createElementNS(SVG_NS, "svg");
  svg.setAttribute("width", width);
  svg.setAttribute("height", height);
  svg.setAttribute("viewBox", `0 0 ${width} ${height}`);

  const edges = document.createElementNS(SVG_NS, "g");
  const nodes = document.createElementNS(SVG_NS, "g");
  svg.appendChild(edges);
  svg.appendChild(nodes);

  (function draw(node) {
    if (node.children) {
      for (const child of node.children) {
        edges.appendChild(elbow(
          node._x + BOX_W, node._y + BOX_H / 2,
          child._x, child._y + BOX_H / 2));
        draw(child);
      }
    }
    nodes.appendChild(treeNode(node, BOX_W, BOX_H));
  })(root);

  return svg;
}

function elbow(x1, y1, x2, y2) {
  const midX = (x1 + x2) / 2;
  const path = document.createElementNS(SVG_NS, "path");
  path.setAttribute("class", "tree-edge");
  path.setAttribute("d", `M${x1},${y1} H${midX} V${y2} H${x2}`);
  return path;
}

function treeNode(node, w, hh) {
  const g = document.createElementNS(SVG_NS, "g");
  g.setAttribute("class", `tree-node ${sexClass(node.sex)}`);
  g.setAttribute("transform", `translate(${node._x},${node._y})`);
  g.addEventListener("click", () => navigate(`#/person/${encodeURIComponent(node.id)}`));

  const rect = document.createElementNS(SVG_NS, "rect");
  rect.setAttribute("width", w);
  rect.setAttribute("height", hh);
  rect.setAttribute("rx", "6");
  g.appendChild(rect);

  const bar = document.createElementNS(SVG_NS, "line");
  bar.setAttribute("class", `tn-bar tn-bar-${node.sex || "unknown"}`);
  bar.setAttribute("x1", "2"); bar.setAttribute("y1", "4");
  bar.setAttribute("x2", "2"); bar.setAttribute("y2", String(hh - 4));
  g.appendChild(bar);

  g.appendChild(svgText(node.name || node.id, 12, 19, "tn-name", w - 20));
  const years = lifespan(node);
  if (years) g.appendChild(svgText(years, 12, 35, "tn-years", w - 20));

  const title = document.createElementNS(SVG_NS, "title");
  title.textContent = [node.name || node.id, years].filter(Boolean).join("\n");
  g.appendChild(title);

  return g;
}

function svgText(text, x, y, cls, maxWidth) {
  const t = document.createElementNS(SVG_NS, "text");
  t.setAttribute("x", x);
  t.setAttribute("y", y);
  t.setAttribute("class", cls);
  // Rough truncation so long names don't overflow the box.
  const max = Math.floor(maxWidth / 7);
  t.textContent = text.length > max ? text.slice(0, max - 1) + "…" : text;
  return t;
}

// ---------------------------------------------------------------------------
// Sources
// ---------------------------------------------------------------------------

async function viewSources() {
  setActiveNav("sources");
  const data = await api("/api/sources");
  const sources = data.sources || [];

  const tbody = h("tbody");
  appendChildren(tbody, sources.map((s) =>
    navRow(`#/source/${encodeURIComponent(s.id)}`, [
      h("td", null, s.title),
      h("td", { class: "muted" }, s.type || ""),
      h("td", { class: "years" }, s.date || ""),
      h("td", { class: "years" }, String(s.citationCount)),
    ])));

  const table = h("table", null,
    h("thead", null, h("tr", null,
      h("th", null, "Title"), h("th", null, "Type"),
      h("th", null, "Date"), h("th", null, "Citations"))),
    tbody);

  render(h("div", null,
    h("h1", null, `Sources (${sources.length})`),
    sources.length ? table : h("p", { class: "muted" }, "No sources in this archive.")));
}

async function viewSource(id) {
  setActiveNav("sources");
  const s = await api(`/api/sources/${encodeURIComponent(id)}`);

  const meta = [];
  if (s.type) meta.push(`Type: ${s.type}`);
  if (s.authors && s.authors.length) meta.push(`By ${s.authors.join(", ")}`);
  if (s.date) meta.push(s.date);
  if (s.repository) meta.push(`Repository: ${s.repository}`);

  const sections = [
    h("div", { class: "crumbs" }, h("a", { href: "#/sources" }, "Sources"), " / ", s.title),
    h("h1", null, s.title),
    meta.length ? h("p", { class: "subtitle" }, meta.join(" · ")) : null,
    safeHref(s.url) ? h("p", null, externalLink(s.url, s.url)) : null,
  ];

  if (s.notes && s.notes.length) {
    sections.push(h("div", { class: "panel" }, s.notes.map((n) => h("p", null, n))));
  }

  sections.push(h("h2", null, `Citations (${s.citations.length})`));
  if (s.citations.length) {
    sections.push(h("div", { class: "panel" }, s.citations.map(citationRow)));
  } else {
    sections.push(h("p", { class: "muted" }, "No citations reference this source."));
  }

  render(h("div", null, sections));
}

function citationRow(c) {
  const parts = [];
  if (c.locator) parts.push(h("div", { class: "claim" }, c.locator));
  if (c.text) parts.push(h("div", null, "“", c.text, "”"));
  const sub = [];
  if (c.accessed) sub.push(`accessed ${c.accessed}`);
  if (sub.length) parts.push(h("div", { class: "meta" }, sub.join(" · ")));
  const cUrl = externalLink(c.url, c.url);
  if (cUrl) parts.push(h("div", null, cUrl));
  if (!parts.length) parts.push(h("div", { class: "meta" }, c.id));
  return h("div", { class: "assertion" }, parts);
}

// ---------------------------------------------------------------------------
// Router
// ---------------------------------------------------------------------------

function navigate(hash) {
  if (location.hash === hash) route();
  else location.hash = hash;
}

function route() {
  const hash = location.hash || "#/";
  const parts = hash.slice(2).split("/"); // strip "#/"
  const [section, rawId, rawFrom] = parts;
  const id = rawId ? decodeURIComponent(rawId) : "";
  const from = rawFrom ? decodeURIComponent(rawFrom) : "";

  app().replaceChildren(h("p", { class: "muted" }, "Loading…"));

  let view;
  switch (section) {
    case "": view = viewDashboard(); break;
    case "persons": view = viewPersons(); break;
    case "person": view = viewPerson(id); break;
    case "new-person": view = viewNewPerson(); break;
    case "new-event": view = viewNewEvent(id); break;
    case "edit-event": view = viewEditEvent(id, from); break;
    case "edit-relationship": view = viewEditRelationship(id, from); break;
    case "edit": view = viewEditPerson(id); break;
    case "tree": view = viewTree(id); break;
    case "sources": view = viewSources(); break;
    case "source": view = viewSource(id); break;
    default: view = Promise.reject(new Error("Page not found: " + hash));
  }
  view.catch((err) => showError(err.message || String(err)));
  window.scrollTo(0, 0);
}

window.addEventListener("hashchange", route);
window.addEventListener("DOMContentLoaded", () => {
  isEditable(); // sets the footer, whichever page is opened first
  route();
});

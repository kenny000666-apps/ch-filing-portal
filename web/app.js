"use strict";

const state = {
  filing: null,
  preview: "",
};

const $ = (id) => document.getElementById(id);
let uid = 0;

function el(tag, props = {}, ...children) {
  const node = document.createElement(tag);
  for (const [key, value] of Object.entries(props)) {
    if (value === undefined || value === null) continue;
    if (key === "class") node.className = value;
    else if (key === "text") node.textContent = value;
    else if (key === "checked") node.checked = Boolean(value);
    else if (key === "value") node.value = value;
    else if (key === "type") node.type = value;
    else if (key.startsWith("on") && typeof value === "function") {
      node.addEventListener(key.slice(2), value);
    } else {
      node.setAttribute(key, value);
    }
  }
  for (const child of children) {
    if (child === null || child === undefined) continue;
    node.append(child);
  }
  return node;
}

function getPath(obj, path) {
  if (!path) return obj;
  return path.split(".").reduce((acc, key) => (acc == null ? acc : acc[key]), obj);
}

function setPath(obj, path, value) {
  const parts = path.split(".");
  let cur = obj;
  for (let i = 0; i < parts.length - 1; i += 1) {
    cur = cur[parts[i]];
  }
  cur[parts[parts.length - 1]] = value;
}

function setStatus(message, kind = "info") {
  const node = $("status");
  node.textContent = message;
  node.className = `status ${kind}`;
}

function setBusy(busy) {
  for (const id of ["preview-btn", "submit-btn", "reset-btn", "copy-btn", "download-btn"]) {
    const node = $(id);
    if (node) node.disabled = busy;
  }
  document.body.classList.toggle("busy", busy);
}

function field(spec, getValue, setValue) {
  const id = `field-${++uid}`;
  if (spec.type === "checkbox") {
    const box = el("input", { id, type: "checkbox" });
    box.checked = Boolean(getValue());
    box.addEventListener("change", () => setValue(box.checked));
    const wrap = el("div", { class: "field checkbox" },
      el("label", { for: id }, box, el("span", { text: spec.label })));
    if (spec.hint) wrap.append(el("p", { class: "hint", text: spec.hint }));
    return wrap;
  }

  const wrap = el("div", { class: spec.wide ? "field wide" : "field" });
  wrap.append(el("label", { for: id, text: spec.label }));
  let input;
  if (spec.type === "textarea") {
    input = el("textarea", { id, rows: spec.rows || 3 });
    input.value = getValue() ?? "";
    input.addEventListener("input", () => setValue(input.value));
  } else if (spec.type === "lines") {
    input = el("textarea", { id, rows: spec.rows || 4 });
    input.value = (getValue() || []).join("\n");
    input.addEventListener("input", () => {
      setValue(input.value.split("\n").map((line) => line.trim()).filter(Boolean));
    });
  } else {
    input = el("input", { id, type: spec.type || "text" });
    input.value = getValue() ?? "";
    input.addEventListener("input", () => setValue(input.value));
  }
  if (spec.placeholder) input.placeholder = spec.placeholder;
  if (spec.inputmode) input.inputMode = spec.inputmode;
  input.autocomplete = "off";
  wrap.append(input);
  if (spec.hint) wrap.append(el("p", { class: "hint", text: spec.hint }));
  return wrap;
}

function grid(specs, getRoot) {
  const node = el("div", { class: "grid" });
  for (const spec of specs) {
    node.append(field(
      spec,
      () => getPath(getRoot(), spec.path),
      (value) => setPath(getRoot(), spec.path, value),
    ));
  }
  return node;
}

function section(title, note, body) {
  const head = el("div", { class: "card-head" }, el("h2", { text: title }));
  if (note) head.append(el("p", { class: "card-note", text: note }));
  return el("section", { class: "card" }, head, body);
}

function listBlock(spec) {
  const container = el("div", { class: "list" });
  const list = getPath(state.filing, spec.path);

  function render() {
    container.replaceChildren();
    list.forEach((item, index) => {
      const itemBox = el("fieldset", { class: "item" });
      itemBox.append(el("legend", { text: `${spec.itemLabel} ${index + 1}` }));
      const itemGrid = el("div", { class: "grid" });
      for (const fieldSpec of spec.fields) {
        itemGrid.append(field(
          fieldSpec,
          () => (fieldSpec.path ? getPath(item, fieldSpec.path) : item),
          (value) => {
            if (fieldSpec.path) setPath(item, fieldSpec.path, value);
            else list[index] = value;
          },
        ));
      }
      itemBox.append(itemGrid);

      const remove = el("button", { type: "button", class: "btn btn-small btn-quiet", text: "Remove" });
      remove.addEventListener("click", () => {
        if (list.length <= spec.minItems) {
          setStatus(`At least ${spec.minItems} ${spec.itemLabel.toLowerCase()} entr${spec.minItems === 1 ? "y is" : "ies are"} required.`, "error");
          return;
        }
        list.splice(index, 1);
        render();
      });
      itemBox.append(el("div", { class: "item-actions" }, remove));
      container.append(itemBox);
    });

    const add = el("button", { type: "button", class: "btn btn-small", text: spec.addLabel });
    add.addEventListener("click", () => {
      list.push(spec.newItem());
      render();
    });
    container.append(add);
  }

  render();
  return container;
}

const companyFields = [
  { label: "Company name", path: "company.name", wide: true },
  { label: "Company number", path: "company.number", inputmode: "numeric" },
  { label: "Confirmation date", path: "company.confirmationDate", type: "date" },
  { label: "Registered email", path: "company.registeredEmail", type: "email", wide: true },
];

const officeFields = [
  { label: "Premise", path: "company.registeredOffice.premise" },
  { label: "Street", path: "company.registeredOffice.street" },
  { label: "Thoroughfare", path: "company.registeredOffice.thoroughfare" },
  { label: "Post town", path: "company.registeredOffice.postTown" },
  { label: "County", path: "company.registeredOffice.county" },
  { label: "Country", path: "company.registeredOffice.country" },
  { label: "Postcode", path: "company.registeredOffice.postcode" },
];

const capitalFields = [
  { label: "Currency", path: "statementOfCapital.currency" },
  { label: "Total amount unpaid", path: "statementOfCapital.totalAmountUnpaid", inputmode: "decimal" },
  { label: "Total issued shares", path: "statementOfCapital.totalNumberOfIssuedShares", inputmode: "decimal" },
  { label: "Total aggregate nominal value", path: "statementOfCapital.totalAggregateNominalValue", inputmode: "decimal" },
];

const shareFields = [
  { label: "Share class", path: "shareClass" },
  { label: "Prescribed particulars", path: "prescribedParticulars", type: "textarea", wide: true, rows: 4 },
  { label: "Number of shares", path: "numShares", inputmode: "decimal" },
  { label: "Aggregate nominal value", path: "aggregateNominalValue", inputmode: "decimal" },
  { label: "Nominal value per share", path: "nominalValuePerShare", inputmode: "decimal" },
  { label: "Paid per share", path: "amountPaidPerShare", inputmode: "decimal" },
  { label: "Unpaid per share", path: "amountUnpaidPerShare", inputmode: "decimal" },
];

const shareholderFields = [
  { label: "Share class", path: "shareClass" },
  { label: "Number held", path: "numberHeld", inputmode: "decimal" },
  { label: "Surname", path: "name.surname" },
  { label: "Forename(s)", path: "name.forename" },
];

const pscFields = [
  { label: "Name", path: "name", wide: true },
  { label: "Notified on", path: "notifiedOn", type: "date" },
  { label: "Natures of control (one per line)", path: "naturesOfControl", type: "lines", wide: true },
];

const directorFields = [
  { label: "Name", path: "name", wide: true },
  { label: "Appointed on", path: "appointedOn", type: "date" },
];

const declarationFields = [
  { label: "Shares were admitted to trading on a market during the period", path: "declarations.tradingOnMarket", type: "checkbox" },
  { label: "DTR5 applies", path: "declarations.dtr5Applies", type: "checkbox" },
  { label: "Accept lawful purpose statement (CS01 requires true)", path: "declarations.acceptLawfulPurposeStatement", type: "checkbox" },
  { label: "State confirmation (CS01 requires true)", path: "declarations.stateConfirmation", type: "checkbox" },
];

function render() {
  const form = $("filing-form");
  form.replaceChildren(
    section("Company", "Values used in the CS01 FormHeader and ReviewDate.", grid(companyFields, () => state.filing)),
    section("Registered office", "Review only. The CS01 schema does not carry a registered office address.", grid(officeFields, () => state.filing)),
    section("SIC codes", "The published CS01 schema permits between one and four 4–5 digit codes.", listBlock({
      path: "company.sicCodes",
      itemLabel: "SIC code",
      addLabel: "Add SIC code",
      minItems: 1,
      newItem: () => "",
      fields: [{ label: "Code", path: "", inputmode: "numeric" }],
    })),
    section("Statement of capital", "Submitted as StatementOfCapital/Capital/Shares.", el("div", {},
      grid(capitalFields, () => state.filing),
      el("h3", { text: "Share classes" }),
      listBlock({
        path: "statementOfCapital.shares",
        itemLabel: "Share class",
        addLabel: "Add share class",
        minItems: 1,
        newItem: () => ({
          shareClass: "", prescribedParticulars: "", numShares: "", aggregateNominalValue: "",
          nominalValuePerShare: "", amountPaidPerShare: "", amountUnpaidPerShare: "",
        }),
        fields: shareFields,
      }),
    )),
    section("Shareholders", "Submitted as Shareholdings. The CS01 schema allows up to 10 joint shareholders per holding.", listBlock({
      path: "shareholders",
      itemLabel: "Shareholder",
      addLabel: "Add shareholder",
      minItems: 1,
      newItem: () => ({ shareClass: "", numberHeld: "", name: { surname: "", forename: "" } }),
      fields: shareholderFields,
    })),
    section("People with significant control", "Review only. CS01 schema v1-3 does not carry PSC data; PSC changes use the separate PSC forms.", listBlock({
      path: "psc",
      itemLabel: "PSC",
      addLabel: "Add PSC",
      minItems: 0,
      newItem: () => ({ name: "", notifiedOn: "", naturesOfControl: [] }),
      fields: pscFields,
    })),
    section("Directors", "Review only. Appointments and changes use the separate officer forms.", listBlock({
      path: "directors",
      itemLabel: "Director",
      addLabel: "Add director",
      minItems: 0,
      newItem: () => ({ name: "", appointedOn: "" }),
      fields: directorFields,
    })),
    section("Declarations", "These are CS01 legal confirmations.", grid(declarationFields, () => state.filing)),
  );

  $("page-title").textContent = state.filing.company.name || "CS01 filing portal";
  $("page-subtitle").textContent = `Company ${state.filing.company.number} · confirmation date ${state.filing.company.confirmationDate}`;
}

async function loadConfig() {
  setBusy(true);
  setStatus("Loading the embedded configuration…");
  try {
    const res = await fetch("/api/cs01", { headers: { Accept: "application/json" } });
    if (!res.ok) throw new Error(`GET /api/cs01 failed (HTTP ${res.status})`);
    state.filing = await res.json();
    render();
    $("preview-panel").hidden = true;
    $("result-panel").hidden = true;
    setStatus("Loaded values from the embedded configuration file. All fields are editable.", "success");
  } catch (err) {
    setStatus(err.message, "error");
  } finally {
    setBusy(false);
  }
}

function errorMessage(text, status) {
  try {
    const data = JSON.parse(text);
    if (data && data.error) return data.error;
  } catch {
    // Not JSON.
  }
  return `Request failed (HTTP ${status})`;
}

async function preview() {
  setBusy(true);
  setStatus("Rendering the submission document…");
  try {
    const res = await fetch("/api/preview?redact=1", {
      method: "POST",
      headers: { "Content-Type": "application/json", Accept: "application/xml" },
      body: JSON.stringify(state.filing),
    });
    const text = await res.text();
    if (!res.ok) throw new Error(errorMessage(text, res.status));

    state.preview = text;
    $("preview-xml").textContent = text;
    const placeholders = res.headers.get("X-CH-Placeholders") || "";
    $("preview-meta").textContent = placeholders
      ? `Rendered with placeholders: ${placeholders}. Credential values are redacted in this browser view.`
      : "Rendered. Credential values are redacted in this browser view; the exact document is available from POST /api/preview.";
    $("preview-panel").hidden = false;
    $("preview-panel").scrollIntoView({ behavior: "smooth", block: "start" });
    setStatus("Preview rendered. Nothing was transmitted.", "success");
  } catch (err) {
    setStatus(err.message, "error");
  } finally {
    setBusy(false);
  }
}

async function submitFiling() {
  const ok = window.confirm(
    "Transmit this confirmation statement to Companies House?\n\n" +
    "This is a live submission. Only continue if you have reviewed the preview and are authorised to file."
  );
  if (!ok) return;

  setBusy(true);
  setStatus("Submitting to Companies House…");
  try {
    const res = await fetch("/api/submit", {
      method: "POST",
      headers: { "Content-Type": "application/json", Accept: "application/json" },
      body: JSON.stringify(state.filing),
    });
    const text = await res.text();
    let data;
    try {
      data = JSON.parse(text);
    } catch {
      data = { error: text };
    }
    if (!res.ok) {
      const missing = data.missing ? ` Missing environment variable: ${data.missing}.` : "";
      throw new Error(`${data.error || `Submit failed (HTTP ${res.status})`}${missing}`);
    }
    $("result-meta").textContent = `${data.message || data.outcome} (HTTP ${data.httpStatus}).`;
    $("result-body").textContent = data.gatewayResponse || "(empty gateway response)";
    $("result-panel").hidden = false;
    $("result-panel").scrollIntoView({ behavior: "smooth", block: "start" });
    setStatus("Submission accepted for processing. See the gateway response below.", "success");
  } catch (err) {
    setStatus(err.message, "error");
  } finally {
    setBusy(false);
  }
}

function copyPreview() {
  if (!state.preview) return;
  navigator.clipboard.writeText(state.preview).then(
    () => setStatus("Preview document copied to the clipboard.", "success"),
    () => setStatus("Could not copy the preview document.", "error"),
  );
}

function downloadPreview() {
  if (!state.preview) return;
  const blob = new Blob([state.preview], { type: "application/xml" });
  const url = URL.createObjectURL(blob);
  const link = el("a", { href: url, download: "cs01-preview.xml" });
  document.body.append(link);
  link.click();
  link.remove();
  URL.revokeObjectURL(url);
}

$("preview-btn").addEventListener("click", preview);
$("submit-btn").addEventListener("click", submitFiling);
$("reset-btn").addEventListener("click", () => {
  if (window.confirm("Discard edits and reload the embedded configuration?")) loadConfig();
});
$("copy-btn").addEventListener("click", copyPreview);
$("download-btn").addEventListener("click", downloadPreview);

loadConfig();

'use strict';

const state = {
  config: null,
  baseFiling: null,
  health: null,
  preview: null,
  loading: false,
  submitted: false,
};

const $ = (id) => document.getElementById(id);

const CREDENTIAL_LABELS = {
  CH_COMPANY_NUMBER: 'Company number',
  CH_AUTH_CODE: 'Company authentication code',
  CH_PRESENTER_ID: 'Presenter ID',
  CH_PRESENTER_AUTH_CODE: 'Presenter authentication code',
  CH_PACKAGE_REFERENCE: 'Software package reference',
};

function todayISO() {
  const d = new Date();
  const pad = (n) => String(n).padStart(2, '0');
  return `${d.getUTCFullYear()}-${pad(d.getUTCMonth() + 1)}-${pad(d.getUTCDate())}`;
}

async function fetchJSON(url, options = {}) {
  const headers = Object.assign({}, options.headers || {});
  if (options.body && !headers['Content-Type']) headers['Content-Type'] = 'application/json';
  const res = await fetch(url, Object.assign({}, options, { headers }));
  const text = await res.text();
  let data = null;
  if (text) {
    try {
      data = JSON.parse(text);
    } catch {
      data = { error: text };
    }
  }
  if (!res.ok) {
    const err = new Error((data && data.error) || `HTTP ${res.status}`);
    err.status = res.status;
    err.data = data;
    throw err;
  }
  return data;
}

function showBanner(message, kind = 'error') {
  const el = $('banner');
  el.textContent = message;
  el.className = `banner ${kind}`;
}

function clearBanner() {
  const el = $('banner');
  el.textContent = '';
  el.className = 'banner hidden';
}

function setBadge(id, text, cls) {
  const el = $(id);
  el.textContent = text;
  el.className = `badge ${cls || ''}`.trim();
}

function setValue(id, value) {
  const el = $(id);
  if (el) el.value = value == null ? '' : String(value);
}

function setChecked(id, value) {
  const el = $(id);
  if (el) el.checked = Boolean(value);
}

function value(id) {
  const el = $(id);
  return el ? el.value.trim() : '';
}

function checked(id) {
  const el = $(id);
  return el ? el.checked : false;
}

function fillForm(filing) {
  state.loading = true;
  try {
    setValue('companyName', filing.company?.name);
    setValue('companyNumber', filing.company?.number);
    setValue('registeredEmail', filing.company?.registeredEmail);
    setValue('sicCodes', (filing.company?.sicCodes || []).join(', '));

    const office = filing.company?.registeredOffice || {};
    setValue('officePremise', office.premise);
    setValue('officeStreet', office.street);
    setValue('officePostTown', office.postTown);
    setValue('officeCounty', office.county);
    setValue('officeCountry', office.country);
    setValue('officePostcode', office.postcode);

    const conf = filing.confirmation || {};
    setValue('reviewDate', conf.reviewDate);
    setValue('dateSigned', filing.dateSigned || todayISO());
    setChecked('tradingOnMarket', conf.tradingOnMarket);
    setChecked('dtr5Applies', conf.dtr5Applies);
    setChecked('pscExemptAsTradingOnRegulatedMarket', conf.pscExemptAsTradingOnRegulatedMarket);
    setChecked('pscExemptAsSharesAdmittedOnMarket', conf.pscExemptAsSharesAdmittedOnMarket);
    setChecked('pscExemptAsTradingOnUKRegulatedMarket', conf.pscExemptAsTradingOnUKRegulatedMarket);
    setChecked('acceptLawfulPurposeStatement', conf.acceptLawfulPurposeStatement);
    setChecked('stateConfirmation', conf.stateConfirmation);

    const cap = filing.statementOfCapital || {};
    setValue('capitalCurrency', cap.currency);
    setValue('capitalTotalUnpaid', cap.totalAmountUnpaid);
    setValue('capitalTotalShares', cap.totalNumberOfIssuedShares);
    setValue('capitalTotalNominal', cap.totalAggregateNominalValue);
    const share = (cap.shares || [])[0] || {};
    setValue('shareClass', share.class);
    setValue('shareNumber', share.number);
    setValue('shareAggregateNominal', share.aggregateNominalValue);
    setValue('shareNominalPerShare', share.nominalValuePerShare);
    setValue('sharePaidPerShare', share.amountPaidPerShare);
    setValue('shareUnpaidPerShare', share.amountUnpaidPerShare);
    setValue('sharePrescribed', share.prescribedParticulars);

    const holding = (filing.shareholdings || [])[0] || {};
    const holder = (holding.shareholders || [])[0] || {};
    setValue('holdingClass', holding.shareClass);
    setValue('holdingNumber', holding.numberHeld);
    setValue('holderSurname', holder.surname);
    setValue('holderForename', holder.forename);

    const ctx = filing.registerContext || {};
    const director = (ctx.directors || [])[0] || {};
    setValue('directorName', director.fullName);
    setValue('directorRole', director.role);
    setValue('directorAppointed', director.appointedOn);
    const psc = (ctx.pscs || [])[0] || {};
    setValue('pscName', psc.name);
    setValue('pscNatures', (psc.naturesOfControl || []).join('\n'));

    setValue('submissionNumber', filing.submissionNumber || '');
    setValue('transactionId', filing.transactionId || '');
    $('contextDisclaimer').textContent = ctx.disclaimer || 'Register context only; not transmitted by CS01 v1.3.';
  } finally {
    state.loading = false;
  }
}

function collectFiling() {
  const filing = state.baseFiling ? JSON.parse(JSON.stringify(state.baseFiling)) : {};
  const baseCap = filing.statementOfCapital || {};
  const baseShares = Array.isArray(baseCap.shares) ? baseCap.shares : [];
  const baseHoldings = Array.isArray(filing.shareholdings) ? filing.shareholdings : [];
  const baseCtx = filing.registerContext || {};
  const baseDirectors = Array.isArray(baseCtx.directors) ? baseCtx.directors : [];
  const basePscs = Array.isArray(baseCtx.pscs) ? baseCtx.pscs : [];

  const firstShare = Object.assign({}, baseShares[0] || {}, {
    class: value('shareClass'),
    prescribedParticulars: value('sharePrescribed'),
    number: value('shareNumber'),
    aggregateNominalValue: value('shareAggregateNominal'),
    nominalValuePerShare: value('shareNominalPerShare'),
    amountPaidPerShare: value('sharePaidPerShare'),
    amountUnpaidPerShare: value('shareUnpaidPerShare'),
  });
  const firstHolding = Object.assign({}, baseHoldings[0] || {}, {
    shareClass: value('holdingClass'),
    numberHeld: value('holdingNumber'),
    shareholders: [
      {
        surname: value('holderSurname'),
        forename: value('holderForename'),
      },
    ],
  });
  const firstDirector = Object.assign({}, baseDirectors[0] || {}, {
    fullName: value('directorName'),
    role: value('directorRole'),
    appointedOn: value('directorAppointed'),
  });
  const firstPsc = Object.assign({}, basePscs[0] || {}, {
    name: value('pscName'),
    naturesOfControl: value('pscNatures')
      .split(/\n+/)
      .map((s) => s.trim())
      .filter(Boolean),
  });

  filing.company = Object.assign({}, filing.company || {}, {
    name: value('companyName'),
    number: value('companyNumber'),
    registeredEmail: value('registeredEmail'),
    sicCodes: value('sicCodes')
      .split(/[\s,]+/)
      .map((s) => s.trim())
      .filter(Boolean),
    registeredOffice: {
      premise: value('officePremise'),
      street: value('officeStreet'),
      postTown: value('officePostTown'),
      county: value('officeCounty'),
      country: value('officeCountry'),
      postcode: value('officePostcode'),
    },
  });

  filing.confirmation = Object.assign({}, filing.confirmation || {}, {
    reviewDate: value('reviewDate'),
    tradingOnMarket: checked('tradingOnMarket'),
    dtr5Applies: checked('dtr5Applies'),
    pscExemptAsTradingOnRegulatedMarket: checked('pscExemptAsTradingOnRegulatedMarket'),
    pscExemptAsSharesAdmittedOnMarket: checked('pscExemptAsSharesAdmittedOnMarket'),
    pscExemptAsTradingOnUKRegulatedMarket: checked('pscExemptAsTradingOnUKRegulatedMarket'),
    acceptLawfulPurposeStatement: checked('acceptLawfulPurposeStatement'),
    stateConfirmation: checked('stateConfirmation'),
  });

  filing.statementOfCapital = Object.assign({}, baseCap, {
    currency: value('capitalCurrency'),
    totalAmountUnpaid: value('capitalTotalUnpaid'),
    totalNumberOfIssuedShares: value('capitalTotalShares'),
    totalAggregateNominalValue: value('capitalTotalNominal'),
    shares: [firstShare].concat(baseShares.slice(1)),
  });

  filing.shareholdings = [firstHolding].concat(baseHoldings.slice(1));
  filing.registerContext = Object.assign({}, baseCtx, {
    disclaimer: $('contextDisclaimer').textContent,
    directors: [firstDirector].concat(baseDirectors.slice(1)),
    pscs: [firstPsc].concat(basePscs.slice(1)),
  });
  filing.dateSigned = value('dateSigned');
  filing.submissionNumber = value('submissionNumber');
  filing.transactionId = value('transactionId');
  return filing;
}

function invalidatePreview() {
  if (state.loading) return;
  state.preview = null;
  state.submitted = false;
  $('submitButton').disabled = true;
  $('submissionPill').textContent = 'no preview yet';
  $('previewSummary').classList.add('hidden');
  $('envelopeXml').classList.add('hidden');
  $('formXml').classList.add('hidden');
  $('previewHint').textContent = 'The form changed. Preview again before submitting.';
  setValue('submissionNumber', '');
  setValue('transactionId', '');
}

function renderCredentials(data) {
  const list = $('credentialList');
  list.replaceChildren();
  const creds = data.credentials || {};
  for (const name of Object.keys(CREDENTIAL_LABELS)) {
    const present = Boolean(creds[name]);
    const chip = document.createElement('div');
    chip.className = `credential ${present ? 'present' : 'absent'}`;
    const label = document.createElement('span');
    label.textContent = CREDENTIAL_LABELS[name];
    const stateEl = document.createElement('strong');
    stateEl.textContent = present ? 'present' : 'missing';
    chip.append(label, stateEl);
    list.appendChild(chip);
  }

  const missing = $('missingList');
  missing.replaceChildren();
  const missingItems = data.missingForSubmit || [];
  if (missingItems.length === 0) {
    const ok = document.createElement('p');
    ok.className = 'ok-text';
    ok.textContent = 'All credentials/config values required to transmit are present on the server.';
    missing.appendChild(ok);
  } else {
    const title = document.createElement('p');
    title.className = 'warn-text';
    title.textContent = 'Transmission is blocked until these server-side values are supplied:';
    missing.appendChild(title);
    const ul = document.createElement('ul');
    for (const item of missingItems) {
      const li = document.createElement('li');
      const code = document.createElement('code');
      code.textContent = item.env || item.name;
      li.append(code, document.createTextNode(` — ${item.description || 'required'}`));
      ul.appendChild(li);
    }
    missing.appendChild(ul);
  }
}

function renderWarnings(warnings) {
  const el = $('warnings');
  el.replaceChildren();
  for (const text of warnings || []) {
    const div = document.createElement('div');
    div.className = 'warning';
    div.textContent = text;
    el.appendChild(div);
  }
}

function renderPreview(data) {
  const summary = $('previewSummary');
  summary.replaceChildren();
  summary.classList.remove('hidden');

  const rows = [
    ['OK', data.ok ? 'yes' : 'no'],
    ['Submission number', data.submissionNumber || '—'],
    ['Date signed', data.dateSigned || '—'],
    ['Transaction ID', data.transactionId || '—'],
    ['Form SHA-256', data.formSha256 || '—'],
    ['Envelope SHA-256', data.envelopeSha256 || '—'],
    ['Redacted fields', (data.redactedFields || []).join(', ') || '—'],
  ];
  for (const [k, v] of rows) {
    const row = document.createElement('div');
    const key = document.createElement('span');
    key.textContent = k;
    const val = document.createElement('code');
    val.textContent = v;
    row.append(key, val);
    summary.appendChild(row);
  }
  if ((data.errors || []).length) {
    const err = document.createElement('div');
    err.className = 'error-text';
    err.textContent = data.errors.join(' · ');
    summary.appendChild(err);
  }
  if ((data.warnings || []).length) {
    const warn = document.createElement('div');
    warn.className = 'warn-text';
    warn.textContent = data.warnings.join(' · ');
    summary.appendChild(warn);
  }

  $('envelopeXml').textContent = data.envelopeXml || '';
  $('formXml').textContent = data.formXml || '';
  $('envelopeXml').classList.remove('hidden');
  $('formXml').classList.add('hidden');
  document.querySelectorAll('.tab').forEach((t) => t.classList.toggle('active', t.dataset.target === 'envelopeXml'));
}

async function preview() {
  clearBanner();
  const button = $('previewButton');
  button.disabled = true;
  try {
    const filing = collectFiling();
    const data = await fetchJSON('/api/preview', {
      method: 'POST',
      body: JSON.stringify(filing),
    });
    state.preview = data;
    state.submitted = false;
    setValue('submissionNumber', data.submissionNumber || '');
    setValue('transactionId', data.transactionId || '');
    if (data.dateSigned) setValue('dateSigned', data.dateSigned);
    renderPreview(data);
    const canSubmit = data.ok && (data.missingForSubmit || []).length === 0;
    $('submitButton').disabled = !canSubmit;
    $('submissionPill').textContent = canSubmit ? 'preview ready' : 'preview blocked';
    $('previewHint').textContent = canSubmit
      ? 'Preview ready. The submission number shown here will be reused when you submit.'
      : 'Preview is not ready to transmit. Resolve the validation or credential problems listed above.';
    if (!data.ok) showBanner((data.errors || ['Preview failed']).join(' · '), 'error');
    renderCredentials(Object.assign({}, state.config || {}, { missingForSubmit: data.missingForSubmit || [] }));
  } catch (err) {
    state.preview = null;
    $('submitButton').disabled = true;
    showBanner(err.message, 'error');
    if (err.data && err.data.errors) {
      showBanner(`${err.message}: ${err.data.errors.join(' · ')}`, 'error');
    }
    if (err.data && err.data.details) {
      showBanner(`${err.message}: ${err.data.details.join(' · ')}`, 'error');
    }
  } finally {
    button.disabled = false;
  }
}

async function submit() {
  clearBanner();
  if (!state.preview || !state.preview.ok) {
    showBanner('Preview the filing successfully before submitting.', 'error');
    return;
  }
  const mode = state.config?.gateway?.gatewayTest ? 'TEST' : 'LIVE';
  const company = value('companyNumber');
  if (!window.confirm(`Submit confirmation statement CS01 for company ${company} to the Companies House ${mode} gateway?`)) {
    return;
  }
  const button = $('submitButton');
  button.disabled = true;
  try {
    const filing = collectFiling();
    const data = await fetchJSON('/api/submit', {
      method: 'POST',
      body: JSON.stringify(filing),
    });
    state.submitted = true;
    $('submissionPill').textContent = data.outcome || 'submitted';
    $('previewHint').textContent = 'Submission transmitted. Poll the status below; Companies House processing is asynchronous.';
    setValue('statusSubmissionNumber', data.submissionNumber || '');
    const box = $('statusResult');
    box.replaceChildren();
    box.classList.remove('hidden');
    appendKV(box, 'Outcome', data.outcome || '—');
    appendKV(box, 'Submission number', data.submissionNumber || '—');
    appendKV(box, 'Transaction ID', data.transactionId || '—');
    appendKV(box, 'Gateway HTTP status', data.httpStatus == null ? '—' : String(data.httpStatus));
    appendKV(box, 'Gateway timestamp', data.gatewayTimestamp || '—');
    appendKV(box, 'Payload SHA-256', data.payloadSha256 || '—');
    appendKV(box, 'Audit event', data.auditId || '—');
    if (data.error) appendText(box, data.error, 'error-text');
    if (data.gatewayErrors && data.gatewayErrors.length) {
      appendText(box, data.gatewayErrors.map((e) => formatGatewayError(e)).join(' · '), 'error-text');
    }
    await Promise.allSettled([loadHealth(), loadAudit()]);
  } catch (err) {
    showBanner(err.message, 'error');
    if (err.data && err.data.details) showBanner(`${err.message}: ${err.data.details.join(' · ')}`, 'error');
    if (err.data && err.data.errors) showBanner(`${err.message}: ${err.data.errors.join(' · ')}`, 'error');
    if (err.data && err.data.missingCredentials) {
      showBanner(`${err.message}: ${err.data.missingCredentials.map((m) => m.env || m.name).join(', ')}`, 'error');
    }
    if (err.data && err.data.gatewayErrors) {
      showBanner(`${err.message}: ${err.data.gatewayErrors.map((e) => formatGatewayError(e)).join(' · ')}`, 'error');
    }
    $('submitButton').disabled = false;
  }
}

function formatGatewayError(e) {
  const parts = [];
  if (e.raisedBy) parts.push(e.raisedBy);
  if (e.number) parts.push(`#${e.number}`);
  if (e.type) parts.push(e.type);
  if (e.text && e.text.length) parts.push(e.text.join(' '));
  return parts.join(' ') || JSON.stringify(e);
}

function appendKV(parent, key, val) {
  const row = document.createElement('div');
  row.className = 'summary-row';
  const k = document.createElement('span');
  k.textContent = key;
  const v = document.createElement('code');
  v.textContent = val;
  row.append(k, v);
  parent.appendChild(row);
}

function appendText(parent, text, cls) {
  const p = document.createElement('p');
  if (cls) p.className = cls;
  p.textContent = text;
  parent.appendChild(p);
}

async function pollStatus() {
  clearBanner();
  const q = value('statusSubmissionNumber') || value('submissionNumber');
  if (!q) {
    showBanner('Enter the 6-character submission number or 8-digit company number to poll.', 'error');
    return;
  }
  const button = $('statusButton');
  button.disabled = true;
  try {
    const data = await fetchJSON(`/api/status?submissionNumber=${encodeURIComponent(q)}`);
    renderStatus(data);
    await loadAudit();
  } catch (err) {
    showBanner(err.message, 'error');
    if (err.data && err.data.details) showBanner(`${err.message}: ${err.data.details.join(' · ')}`, 'error');
  } finally {
    button.disabled = false;
  }
}

function renderStatus(data) {
  const box = $('statusResult');
  box.replaceChildren();
  box.classList.remove('hidden');
  appendKV(box, 'Gateway HTTP status', data.httpStatus == null ? '—' : String(data.httpStatus));
  appendKV(box, 'Gateway timestamp', data.gatewayTimestamp || '—');
  appendKV(box, 'Transaction ID', data.transactionId || '—');
  if (data.error) appendText(box, data.error, 'error-text');
  if (data.missingCredentials && data.missingCredentials.length) {
    appendText(box, `Missing credentials: ${data.missingCredentials.map((m) => m.env || m.name).join(', ')}`, 'warn-text');
  }
  if (data.gatewayErrors && data.gatewayErrors.length) {
    appendText(box, data.gatewayErrors.map((e) => formatGatewayError(e)).join(' · '), 'error-text');
  }
  const statuses = data.submissionStatuses || [];
  if (!statuses.length) {
    appendText(box, 'No status entries returned.', 'muted');
  }
  for (const s of statuses) {
    const card = document.createElement('div');
    card.className = 'status-card';
    const head = document.createElement('div');
    head.className = 'status-head';
    const code = document.createElement('span');
    code.className = `status-code ${(s.statusCode || '').toLowerCase()}`;
    code.textContent = s.statusCode || 'UNKNOWN';
    const num = document.createElement('strong');
    num.textContent = s.submissionNumber || '—';
    head.append(code, num);
    card.appendChild(head);
    appendKV(card, 'Company number', s.companyNumber || '—');
    for (const r of s.rejections || []) {
      appendText(card, `Reject ${r.code}: ${r.description}`, 'error-text');
    }
    if (s.examiner && (s.examiner.comment || s.examiner.telephone)) {
      appendText(card, `Examiner: ${s.examiner.comment || ''} ${s.examiner.telephone || ''}`.trim(), 'muted');
    }
    box.appendChild(card);
  }
  if (data.rawXml) {
    const details = document.createElement('details');
    const summary = document.createElement('summary');
    summary.textContent = 'Raw status XML';
    const pre = document.createElement('pre');
    pre.className = 'xml';
    pre.textContent = data.rawXml;
    details.append(summary, pre);
    box.appendChild(details);
  }
}

async function loadHealth() {
  try {
    const res = await fetch('/healthz', { headers: { Accept: 'application/json' } });
    const data = await res.json();
    state.health = data;
    const ok = data.status === 'ok';
    setBadge('healthBadge', `health: ${data.status}`, ok ? 'ok' : 'warn');
    setBadge('modeBadge', data.gateway?.gatewayTest ? 'gateway: TEST' : 'gateway: LIVE', data.gateway?.gatewayTest ? 'test' : 'live');
    setBadge('versionBadge', data.version || 'dev', '');
  } catch (err) {
    setBadge('healthBadge', 'health: unreachable', 'bad');
  }
}

async function loadAudit() {
  try {
    const data = await fetchJSON('/api/audit?limit=100');
    const tbody = $('auditRows');
    tbody.replaceChildren();
    const events = (data.events || []).slice().reverse();
    if (!events.length) {
      const tr = document.createElement('tr');
      const td = document.createElement('td');
      td.colSpan = 5;
      td.className = 'muted';
      td.textContent = 'No audit events yet.';
      tr.appendChild(td);
      tbody.appendChild(tr);
      return;
    }
    for (const ev of events) {
      const tr = document.createElement('tr');
      const cells = [
        ev.time ? new Date(ev.time).toISOString().replace('T', ' ').replace('.000Z', 'Z') : '—',
        ev.action || '—',
        ev.outcome || '—',
        ev.submissionNumber || '—',
        ev.reason || '',
      ];
      for (const c of cells) {
        const td = document.createElement('td');
        td.textContent = c;
        tr.appendChild(td);
      }
      tbody.appendChild(tr);
    }
  } catch (err) {
    showBanner(`Audit refresh failed: ${err.message}`, 'error');
  }
}

async function loadConfig() {
  clearBanner();
  try {
    const data = await fetchJSON('/api/config');
    state.config = data;
    state.baseFiling = data.filing;
    fillForm(data.filing);
    renderCredentials(data);
    renderWarnings(data.warnings);
    $('companySubtitle').textContent = `${data.filing.company.name} · company ${data.filing.company.number}`;
    if ((data.validation || []).length) {
      showBanner(data.validation.join(' · '), 'error');
    }
    $('dateSigned').min = data.filing.confirmation.reviewDate || '';
    $('dateSigned').max = todayISO();
    await Promise.allSettled([loadHealth(), loadAudit()]);
  } catch (err) {
    showBanner(`Could not load configuration: ${err.message}`, 'error');
  }
}

function wireEvents() {
  $('filingForm').addEventListener('submit', (e) => e.preventDefault());
  $('filingForm').addEventListener('input', invalidatePreview);
  $('filingForm').addEventListener('change', invalidatePreview);
  $('previewButton').addEventListener('click', preview);
  $('submitButton').addEventListener('click', submit);
  $('statusButton').addEventListener('click', pollStatus);
  $('auditButton').addEventListener('click', loadAudit);
  $('refreshButton').addEventListener('click', async () => {
    await loadHealth();
    try {
      const data = await fetchJSON('/api/config');
      state.config = data;
      state.baseFiling = data.filing;
      renderCredentials(data);
      renderWarnings(data.warnings);
    } catch (err) {
      showBanner(`Refresh failed: ${err.message}`, 'error');
    }
  });
  document.querySelectorAll('.tab').forEach((tab) => {
    tab.addEventListener('click', () => {
      document.querySelectorAll('.tab').forEach((t) => t.classList.remove('active'));
      tab.classList.add('active');
      for (const id of ['envelopeXml', 'formXml']) {
        $(id).classList.toggle('hidden', id !== tab.dataset.target);
      }
    });
  });
}

document.addEventListener('DOMContentLoaded', () => {
  wireEvents();
  loadConfig();
});

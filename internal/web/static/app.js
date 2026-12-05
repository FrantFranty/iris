// app.js — frontend logic: fires /api/search and /api/ai in parallel,
// renders results immediately and fills the AI report when ready (§30).
"use strict";

const $ = (id) => document.getElementById(id);
const form = $("search-form");
const q = $("q");
let lastQuery = null;

const escapeHTML = (s) => s.replace(/[&<>\"']/g, (c) => ({
  "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;"
}[c]));

form.addEventListener("submit", (e) => {
  e.preventDefault();
  const query = q.value.trim();
  if (!query) return;
  runSearch(query);
});

async function runSearch(query) {
  lastQuery = query;

  // Leave the DuckDuckGo-style home screen, switch to the compact
  // results header.
  document.body.classList.remove("home");

  // Reset UI into loading state (§35). Note: #ai-box content is
  // replaced wholesale (skeleton now, report later) — never assume its
  // static children still exist here.
  $("ai-section").classList.remove("hidden");
  $("results-section").classList.remove("hidden");
  $("no-results").classList.add("hidden");
  $("results").innerHTML = "";
  $("engine-status").innerHTML = `<span class="chip">Ищу…</span>`;
  $("ai-state").textContent = "· генерирую…";
  $("ai-box").innerHTML = `<div class="ai-skeleton">Читаю источники и формирую ИИ-сводку…</div>`;
  $("timing").textContent = "";
  history.replaceState(null, "", "/?q=" + encodeURIComponent(query));

  const searchP = fetch("/api/search?q=" + encodeURIComponent(query))
    .then((r) => r.json());
  const aiP = fetch("/api/ai?q=" + encodeURIComponent(query))
    .then((r) => r.json())
    .catch(() => null);

  const s = await searchP;
  if (lastQuery !== query) return;
  renderStatuses(s.sources || []);
  renderResults(s.results || []);
  $("timing").textContent = s.timing ? `поиск ${s.timing.search_ms} мс` : "";

  const ai = await aiP;
  if (lastQuery !== query) return;
  if (!ai) {
    $("ai-state").textContent = "· недоступна";
    return;
  }
  renderAI(query, ai);
}

function renderStatuses(statuses) {
  const box = $("engine-status");
  box.innerHTML = "";
  for (const st of statuses) {
    const chip = document.createElement("span");
    chip.className = "chip " + (st.status || "");
    chip.textContent = `${st.status === "ok" ? "✓" : st.status === "error" ? "✗" : st.status === "disabled" ? "–" : "∅"} ${st.name}` +
      (st.error ? ` (${st.error})` : st.count ? ` (${st.count})` : "");
    chip.title = st.error || `${st.count || 0} results in ${st.ms || 0} ms`;
    box.appendChild(chip);
  }
}

function renderResults(results) {
  const ol = $("results");
  ol.innerHTML = "";
  if (!results.length) {
    $("no-results").classList.remove("hidden");
    return;
  }
  results.forEach((r, i) => {
    const li = document.createElement("li");
    li.className = "result";
    const engines = (r.sources || []).join(" · ");
    li.innerHTML =
      `<div><span class="num">${i + 1}.</span>` +
      `<a class="title" href="${escapeHTML(r.url)}" target="_blank" rel="noopener noreferrer">${escapeHTML(r.title)}</a>` +
      `<span class="domain">${escapeHTML(r.domain)}</span></div>` +
      (r.snippet ? `<div class="snippet">${escapeHTML(r.snippet)}</div>` : "") +
      (engines ? `<div class="engines">нашло: <b>${escapeHTML(engines)}</b></div>` : "");
    ol.appendChild(li);
  });
}

// renderAI draws the report, converting [S1] citations into clickable
// chips that scroll/flash the matching source (§34).
function renderAI(query, ai) {
  const state = $("ai-state");
  const box = $("ai-box");

  if (ai.error || (!ai.report && !ai.text)) {
    state.textContent = "· недоступна";
    box.innerHTML = `<div class="ai-error">${escapeHTML(ai.text || "ИИ-сводка недоступна.")}</div>`;
    return;
  }
  if (!ai.report) {
    state.textContent = "";
    box.innerHTML = `<div>${escapeHTML(ai.text)}</div>`;
    return;
  }
  state.textContent = "";

  const refs = ai.source_refs || [];
  const refIndex = new Map(refs.map((r, i) => [r.id, { ...r, n: i + 1 }]));

  const citeHTML = (ids) => (ids || []).map((id) => {
    const ref = refIndex.get(id);
    if (!ref) return "";
    return `<a class="cite" href="${escapeHTML(ref.url)}" target="_blank" rel="noopener noreferrer" title="${escapeHTML(ref.title)}">[${ref.n}]</a>`;
  }).join("");

  const summary = escapeHTML(ai.report.summary || "")
    .replace(/\[(S\d+)\]/g, (m, id) => {
      const ref = refIndex.get(id);
      return ref ? `<a class="cite" href="${escapeHTML(ref.url)}" target="_blank" rel="noopener noreferrer" title="${escapeHTML(ref.title)}">[${ref.n}]</a>` : "";
    });

  const points = (ai.report.key_points || []).map((p) =>
    `<li>${escapeHTML(p.text).replace(/\[(S\d+)\]/g, (m, id) => {
      const ref = refIndex.get(id);
      return ref ? `<a class="cite" href="${escapeHTML(ref.url)}" target="_blank" rel="noopener noreferrer">[${ref.n}]</a>` : "";
    })}</li>`).join("");

  const conflicts = (ai.report.conflicts || []);
  const conflictsHTML = conflicts.length
    ? `<b>⚠ Противоречивая информация:</b><ul>` + conflicts.map((c) =>
        `<li>${escapeHTML(c.text)} ${citeHTML(c.sources)}</li>`).join("") + `</ul>`
    : "";

  const sourcesHTML = refs.length
    ? `<div class="ai-sources">` + refs.map((r, i) =>
        `<a href="${escapeHTML(r.url)}" target="_blank" rel="noopener noreferrer"><span class="num">[${i + 1}]</span>${escapeHTML(r.title)} — ${escapeHTML(r.domain)}</a>`).join("") + `</div>`
    : "";

  box.innerHTML =
    `<div class="ai-summary">${summary}</div>` +
    (points ? `<ul class="ai-points">${points}</ul>` : "") +
    `<div class="ai-conflicts">${conflictsHTML}</div>` +
    sourcesHTML;
}

// Startup: run the search from the URL so the app works as a browser
// search engine: GET /?q=… (OpenSearch template). Legacy #hash is
// still supported.
window.addEventListener("DOMContentLoaded", () => {
  const params = new URLSearchParams(location.search);
  const query = params.get("q") || decodeURIComponent(location.hash.slice(1) || "");
  if (query) {
    q.value = query;
    runSearch(query);
  }
});

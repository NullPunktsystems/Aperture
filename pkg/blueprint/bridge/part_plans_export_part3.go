package bridge

import (
	"bytes"
	"encoding/json"
	"html/template"
	"strings"
)

func safeInlineJSON(v any) (template.JS, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	// encoding/json escapes '<', '>', and '&' to \u003c/\u003e/\u0026 by default;
	// only rewrite if any raw HTML-sensitive byte is somehow present.
	if bytes.IndexAny(raw, "<>&") < 0 {
		return template.JS(raw), nil
	}
	s := string(raw)
	s = strings.ReplaceAll(s, "<", `\u003c`)
	s = strings.ReplaceAll(s, ">", `\u003e`)
	s = strings.ReplaceAll(s, "&", `\u0026`)
	return template.JS(s), nil
}

var interactiveHTMLTmpl = template.Must(template.New("interactive_blueprints").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="UTF-8">
<meta name="viewport" content="width=device-width, initial-scale=1.0">
<title>{{.AircraftName}} — Engineering Review &amp; ISO Blueprint Portal</title>
<style>
*{box-sizing:border-box;margin:0;padding:0}
:root{--bg:#15181C;--hdr:#1B1F25;--panel:#1E2228;--card:#242931;--input:#2A303A;--bdr:#333A45;--bdr2:#475161;--txt:#E6EDF3;--muted:#8B949E;--accent:#2F74D0;--ok:#3FB950;--warn:#D29922;--bad:#F85149;--paper:#FFFFFF}
body{font-family:ui-monospace,SFMono-Regular,Menlo,Monaco,Consolas,monospace;background:var(--bg);color:var(--txt);height:100vh;display:flex;flex-direction:column;overflow:hidden;font-size:12px;font-variant-numeric:tabular-nums}
header{height:38px;background:var(--hdr);border-bottom:1px solid var(--bdr);display:flex;align-items:center;gap:6px;padding:0 10px;flex-shrink:0}
.title{font-weight:700;letter-spacing:.35px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.sep{width:1px;height:18px;background:var(--bdr);margin:0 4px}
button{background:var(--input);color:var(--txt);border:1px solid var(--bdr2);border-radius:1px;padding:4px 8px;font:inherit;font-size:11px;cursor:pointer}
button:hover{border-color:#79C0FF}
button.active{background:#243B5C;border-color:var(--accent)}
.spacer{flex:1}
.kpi-strip{background:var(--panel);border-bottom:1px solid var(--bdr);display:flex;align-items:stretch;overflow-x:auto;flex-shrink:0}
.verdict-cell{padding:6px 12px;border-right:1px solid var(--bdr);display:flex;flex-direction:column;justify-content:center;min-width:210px;background:#191D23}
.verdict-k{font-size:9px;color:var(--muted);letter-spacing:.6px}
.verdict-v{font-size:12px;font-weight:700;margin-top:2px}
.verdict-v.ok{color:var(--ok)}
.verdict-v.bad{color:var(--warn)}
.kpi-cell{padding:6px 11px;border-right:1px solid var(--bdr);display:flex;flex-direction:column;justify-content:center;min-width:118px;white-space:nowrap}
.kpi-k{font-size:9px;color:var(--muted);letter-spacing:.5px}
.kpi-v{font-size:11px;font-weight:700;color:var(--txt);margin-top:2px}
.kpi-v.ok{color:var(--ok)}
.kpi-v.bad{color:var(--bad)}
main{flex:1;display:flex;min-height:0}
aside{width:320px;background:var(--panel);border-right:1px solid var(--bdr);display:flex;flex-direction:column;flex-shrink:0}
.tabs{display:flex;border-bottom:1px solid var(--bdr)}
.tabs button{flex:1;border:none;border-right:1px solid var(--bdr);border-radius:0;padding:7px 6px;background:var(--hdr);color:var(--muted);font-weight:600}
.tabs button:last-child{border-right:none}
.tabs button.active{background:var(--panel);color:var(--txt);box-shadow:inset 0 -2px 0 var(--accent)}
.search-box{padding:8px;border-bottom:1px solid var(--bdr)}
.search-box input{width:100%;background:var(--input);color:var(--txt);border:1px solid var(--bdr2);border-radius:1px;padding:5px 7px;font:inherit;font-size:11px}
.side-list{flex:1;overflow-y:auto}
.part-item{padding:7px 10px;border-bottom:1px solid var(--bdr);cursor:pointer;display:flex;flex-direction:column;gap:2px}
.part-item:hover{background:#282E36}
.part-item.active{background:#1F3147;border-left:2px solid var(--accent)}
.part-name{font-weight:600;color:var(--txt)}
.part-meta{font-size:10px;color:var(--muted);display:flex;justify-content:space-between;gap:6px}
.badge{display:inline-block;padding:1px 5px;font-size:9px;font-weight:700;border:1px solid var(--bdr2);border-radius:1px}
.badge.ok{color:var(--ok);border-color:#2A5C35;background:#16261B}
.badge.bad{color:var(--bad);border-color:#6B2A2A;background:#2A1718}
.finding-row{padding:6px 10px;border-bottom:1px solid var(--bdr);font-size:10px;color:var(--warn);line-height:1.35}
.viewport{flex:1;position:relative;overflow:hidden;background:#111418;cursor:grab}
.viewport.dragging{cursor:grabbing}
.stage{position:absolute;top:0;left:0;transform-origin:0 0;background:var(--paper);border:1px solid var(--bdr2)}
.stage svg{display:block;width:100%;height:100%}
.stage .part-hit{cursor:pointer}
.stage .part-hit:hover rect{fill:rgba(47,116,208,0.16);stroke:#2F74D0;stroke-width:1.2}
.hud{position:absolute;right:10px;bottom:10px;background:var(--hdr);border:1px solid var(--bdr);padding:4px 8px;font-size:11px;color:var(--muted)}
</style>
</head>
<body>
<header>
  <button id="btnBack" title="Return to General Arrangement (Esc)">&larr; Sheet 1 GA (Esc)</button>
  <div class="sep"></div>
  <div class="title" id="activeTitle">{{.AircraftName}}</div>
  <div class="spacer"></div>
  <button id="btnFit">Fit</button>
  <button id="btn100">100%</button>
  <button id="btn200">200%</button>
  <button id="btn400">400%</button>
  <button id="btnOut">-</button>
  <span id="zoomLbl">100%</span>
  <button id="btnIn">+</button>
  <div class="sep"></div>
  <button id="btnDownload">Download SVG</button>
</header>
<section class="kpi-strip" id="kpiStrip"></section>
<main>
  <aside>
    <div class="tabs">
      <button id="tabParts" class="active">PARTS INDEX</button>
      <button id="tabFit">SYSTEM FIT &amp; PACKAGING</button>
    </div>
    <div class="search-box"><input id="search" type="text" placeholder="Filter parts or subsystems (wing, canopy, engine...)"></div>
    <div class="side-list" id="partList"></div>
  </aside>
  <section class="viewport" id="viewport">
    <div class="stage" id="stage"></div>
    <div class="hud" id="hud">Click any part on Sheet 1 GA or the System Fit checklist to open its ISO 128 blueprint. Press Esc to return.</div>
  </section>
</main>
<script>
const PARTS = {{.PartsJSON}};
const SVGS = {{.SVGsJSON}};
const OVERVIEW = {{.OverviewJSON}};
const masterSheetId = (PARTS.find(p => p.is_master_ga) || PARTS[0] || {}).sheet_id || "";
let activeSheetId = masterSheetId;
let activeTab = "parts";
const BASE_W = 1400;
let sheetAspect = 594 / 841;
let zoom = 1, panX = 16, panY = 16, dragging = false, lx = 0, ly = 0;

const kpiStripEl = document.getElementById("kpiStrip");
const partListEl = document.getElementById("partList");
const stageEl = document.getElementById("stage");
const viewportEl = document.getElementById("viewport");
const titleEl = document.getElementById("activeTitle");
const zoomLbl = document.getElementById("zoomLbl");
const hudEl = document.getElementById("hud");
const searchEl = document.getElementById("search");
const tabPartsBtn = document.getElementById("tabParts");
const tabFitBtn = document.getElementById("tabFit");

function renderKPIStrip() {
  kpiStripEl.textContent = "";
  const vCell = document.createElement("div");
  vCell.className = "verdict-cell";
  const vk = document.createElement("div");
  vk.className = "verdict-k";
  vk.textContent = "ENGINEERING VERDICT";
  const vv = document.createElement("div");
  vv.className = "verdict-v " + (OVERVIEW.will_work_out ? "ok" : "bad");
  vv.textContent = OVERVIEW.verdict || "DESIGN REVIEW";
  vCell.appendChild(vk);
  vCell.appendChild(vv);
  kpiStripEl.appendChild(vCell);

  const kpis = [
    ["BUILDABILITY", OVERVIEW.buildability, OVERVIEW.blocker_count === 0 ? "ok" : "bad"],
    ["STATIC MARGIN", (OVERVIEW.static_margin_pct >= 0 ? "+" : "") + OVERVIEW.static_margin_pct.toFixed(1) + "% MAC", OVERVIEW.static_margin_pct >= -8 ? "" : "bad"],
    ["L/D MAX", OVERVIEW.ld_max_est.toFixed(1), ""],
    ["T/W (DRY/AB)", OVERVIEW.tw_dry.toFixed(2) + " / " + OVERVIEW.tw_ab.toFixed(2), ""],
    ["WING LOADING", OVERVIEW.wing_loading_kg_m2.toFixed(0) + " kg/m\u00B2", ""],
    ["MASS & CG", OVERVIEW.mass_kg.toFixed(0) + " kg \u00B7 FS " + OVERVIEW.cg_station_mm.toFixed(0), ""],
    ["PARTS COUNT", String(OVERVIEW.parts_count) + " SHEETS", ""],
    ["DFM FINDINGS", OVERVIEW.blocker_count + " BLK \u00B7 " + OVERVIEW.warning_count + " WARN", OVERVIEW.blocker_count === 0 ? "ok" : "bad"]
  ];
  kpis.forEach(item => {
    const cell = document.createElement("div");
    cell.className = "kpi-cell";
    const k = document.createElement("div");
    k.className = "kpi-k";
    k.textContent = item[0];
    const v = document.createElement("div");
    v.className = "kpi-v" + (item[2] ? " " + item[2] : "");
    v.textContent = item[1];
    cell.appendChild(k);
    cell.appendChild(v);
    kpiStripEl.appendChild(cell);
  });
}

function applyTransform() {
  stageEl.style.width = Math.round(BASE_W * zoom) + "px";
  stageEl.style.height = Math.round(BASE_W * sheetAspect * zoom) + "px";
  stageEl.style.transform = "translate3d(" + Math.round(panX) + "px," + Math.round(panY) + "px,0)";
  zoomLbl.textContent = Math.round(zoom * 100) + "%";
}

function setZoomPreset(targetZoom) {
  const r = viewportEl.getBoundingClientRect();
  const cx = r.width * 0.5, cy = r.height * 0.5;
  const oldZ = zoom;
  zoom = Math.max(0.2, Math.min(12, targetZoom));
  panX = cx - (cx - panX) * (zoom / oldZ);
  panY = cy - (cy - panY) * (zoom / oldZ);
  applyTransform();
}

function fitSheet() {
  const svg = stageEl.querySelector("svg");
  if (!svg) return;
  const vb = svg.viewBox && svg.viewBox.baseVal;
  if (vb && vb.width > 0 && vb.height > 0) {
    sheetAspect = vb.height / vb.width;
  } else {
    sheetAspect = 594 / 841;
  }
  const r = viewportEl.getBoundingClientRect();
  zoom = Math.max(0.2, Math.min((r.width - 24) / BASE_W, (r.height - 24) / (BASE_W * sheetAspect)));
  panX = (r.width - BASE_W * zoom) * 0.5;
  panY = (r.height - BASE_W * sheetAspect * zoom) * 0.5;
  applyTransform();
}

function renderSidebar() {
  const q = (searchEl.value || "").trim().toLowerCase();
  partListEl.textContent = "";
  if (activeTab === "fit") {
    const findings = OVERVIEW.top_findings || [];
    findings.forEach(msg => {
      const f = document.createElement("div");
      f.className = "finding-row";
      f.textContent = msg;
      partListEl.appendChild(f);
    });
    const rows = OVERVIEW.packaging_rows || [];
    if (rows.length === 0) {
      const empty = document.createElement("div");
      empty.className = "part-item";
      empty.textContent = "No internal hardware subsystems placed yet.";
      partListEl.appendChild(empty);
      return;
    }
    rows.forEach(rw => {
      const hay = (rw.name + " " + rw.id + " " + rw.category + " " + rw.mount).toLowerCase();
      if (q && !hay.includes(q)) return;
      const div = document.createElement("div");
      div.className = "part-item" + (rw.sheet_id === activeSheetId ? " active" : "");
      const top = document.createElement("div");
      top.className = "part-meta";
      const nm = document.createElement("span");
      nm.className = "part-name";
      nm.textContent = rw.name;
      const bdg = document.createElement("span");
      bdg.className = "badge " + (rw.fits_oml ? "ok" : "bad");
      bdg.textContent = rw.fits_oml ? "FIT" : "PROTRUSION";
      top.appendChild(nm);
      top.appendChild(bdg);
      const meta = document.createElement("div");
      meta.className = "part-meta";
      const left = document.createElement("span");
      left.textContent = rw.category.toUpperCase() + " \u00B7 " + rw.mount.toUpperCase() + " \u00B7 CLR " + rw.clearance_mm.toFixed(0) + " mm";
      const right = document.createElement("span");
      right.textContent = rw.mass_kg.toFixed(1) + " kg";
      meta.appendChild(left);
      meta.appendChild(right);
      div.appendChild(top);
      div.appendChild(meta);
      if (rw.sheet_id && SVGS[rw.sheet_id]) {
        div.addEventListener("click", () => selectSheet(rw.sheet_id));
      }
      partListEl.appendChild(div);
    });
    return;
  }

  PARTS.forEach(p => {
    const hay = (p.part_name + " " + p.part_number + " " + p.category + " " + p.part_id).toLowerCase();
    if (q && !hay.includes(q)) return;
    const div = document.createElement("div");
    div.className = "part-item" + (p.sheet_id === activeSheetId ? " active" : "");
    const nm = document.createElement("div");
    nm.className = "part-name";
    nm.textContent = p.part_name;
    const meta = document.createElement("div");
    meta.className = "part-meta";
    const left = document.createElement("span");
    left.textContent = p.part_number + " \u00B7 " + p.category.toUpperCase();
    const right = document.createElement("span");
    right.textContent = p.metric_label || (p.mass_kg > 0 ? p.mass_kg.toFixed(1) + " kg" : p.scale);
    meta.appendChild(left);
    meta.appendChild(right);
    div.appendChild(nm);
    div.appendChild(meta);
    div.addEventListener("click", () => selectSheet(p.sheet_id));
    partListEl.appendChild(div);
  });
}

function selectSheet(sheetId) {
  if (!SVGS[sheetId]) return;
  activeSheetId = sheetId;
  const part = PARTS.find(p => p.sheet_id === sheetId);
  titleEl.textContent = part ? (part.part_name + "  [" + part.part_number + "]") : sheetId;
  stageEl.innerHTML = SVGS[sheetId];
  stageEl.querySelectorAll(".part-hit").forEach(g => {
    const target = g.getAttribute("data-target-sheet");
    const pname = g.getAttribute("data-part-name") || g.getAttribute("data-part-id");
    g.addEventListener("mouseenter", () => { hudEl.textContent = "Click to open ISO 128 blueprint: " + pname; });
    g.addEventListener("mouseleave", () => { hudEl.textContent = "Click any part on Sheet 1 GA or the System Fit checklist to open its ISO 128 blueprint. Press Esc to return."; });
    g.addEventListener("click", ev => {
      ev.stopPropagation();
      if (target && SVGS[target]) selectSheet(target);
    });
  });
  renderSidebar();
  fitSheet();
}

tabPartsBtn.addEventListener("click", () => {
  activeTab = "parts";
  tabPartsBtn.classList.add("active");
  tabFitBtn.classList.remove("active");
  renderSidebar();
});
tabFitBtn.addEventListener("click", () => {
  activeTab = "fit";
  tabFitBtn.classList.add("active");
  tabPartsBtn.classList.remove("active");
  renderSidebar();
});

document.getElementById("btnBack").addEventListener("click", () => selectSheet(masterSheetId));
document.getElementById("btnFit").addEventListener("click", fitSheet);
document.getElementById("btn100").addEventListener("click", () => setZoomPreset(1));
document.getElementById("btn200").addEventListener("click", () => setZoomPreset(2));
document.getElementById("btn400").addEventListener("click", () => setZoomPreset(4));
document.getElementById("btnIn").addEventListener("click", () => setZoomPreset(zoom * 1.25));
document.getElementById("btnOut").addEventListener("click", () => setZoomPreset(zoom * 0.8));
document.getElementById("btnDownload").addEventListener("click", () => {
  const part = PARTS.find(p => p.sheet_id === activeSheetId);
  const svgStr = SVGS[activeSheetId];
  if (!svgStr) return;
  const blob = new Blob([svgStr], {type: "image/svg+xml;charset=utf-8"});
  const a = document.createElement("a");
  a.href = URL.createObjectURL(blob);
  a.download = part ? part.svg_file.split("/").pop() : (activeSheetId + ".svg");
  a.click();
  setTimeout(() => URL.revokeObjectURL(a.href), 1000);
});

searchEl.addEventListener("input", renderSidebar);
window.addEventListener("keydown", ev => {
  if (ev.key === "Escape" && activeSheetId !== masterSheetId) {
    selectSheet(masterSheetId);
  }
});

viewportEl.addEventListener("mousedown", ev => {
  dragging = true; lx = ev.clientX; ly = ev.clientY;
  viewportEl.classList.add("dragging");
});
window.addEventListener("mousemove", ev => {
  if (!dragging) return;
  panX += ev.clientX - lx; panY += ev.clientY - ly;
  lx = ev.clientX; ly = ev.clientY;
  applyTransform();
});
window.addEventListener("mouseup", () => { dragging = false; viewportEl.classList.remove("dragging"); });
viewportEl.addEventListener("wheel", ev => {
  ev.preventDefault();
  const rect = viewportEl.getBoundingClientRect();
  const mx = ev.clientX - rect.left, my = ev.clientY - rect.top;
  const oldZ = zoom;
  zoom = Math.max(0.25, Math.min(16, oldZ * Math.exp(-ev.deltaY * 0.0018)));
  panX = mx - (mx - panX) * (zoom / oldZ);
  panY = my - (my - panY) * (zoom / oldZ);
  applyTransform();
}, {passive: false});
window.addEventListener("resize", fitSheet);

renderKPIStrip();
selectSheet(masterSheetId);
</script>
</body>
</html>
`))

func renderInteractiveBlueprintHTML(
	aircraftName string,
	entries []InteractivePartEntry,
	svgsJS template.JS,
	overview InteractiveFeasibilityOverview,
	totalSVGBytes int,
) ([]byte, error) {
	partsJS, err := safeInlineJSON(entries)
	if err != nil {
		return nil, err
	}
	overviewJS, err := safeInlineJSON(overview)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	out.Grow(max(totalSVGBytes, len(svgsJS)) + len(partsJS) + len(overviewJS) + 64*1024)
	err = interactiveHTMLTmpl.Execute(&out, struct {
		AircraftName string
		PartsJSON    template.JS
		SVGsJSON     template.JS
		OverviewJSON template.JS
	}{
		AircraftName: nonEmptyStr(aircraftName, "Aperture Aircraft"),
		PartsJSON:    partsJS,
		SVGsJSON:     svgsJS,
		OverviewJSON: overviewJS,
	})
	if err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

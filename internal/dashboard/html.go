package dashboard

const indexHTML = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>KAE — Live</title>
<style>
:root { color-scheme: dark;
  --bg:#0d0d0d; --panel:#121812; --border:#1e3a2f;
  --fg:#e0e0e0; --muted:#555555; --accent:#00ff88; --think:#4a9eff;
  --anomaly:#ff4466; --phase:#ffcc00; --dim:#3a3a3a;
}
* { box-sizing:border-box; }
body { margin:0; background:var(--bg); color:var(--fg);
  font-family: "SF Mono", "JetBrains Mono", Menlo, Consolas, monospace;
  min-height:100vh; }
header { padding:18px 22px; border-bottom:1px solid var(--border);
  display:flex; align-items:baseline; gap:14px; }
header h1 { margin:0; font-size:15px; color:var(--accent); letter-spacing:2px; }
header .phase { color:var(--phase); font-weight:bold; }
header .phase::before { content:"● "; animation:pulse 1.4s infinite; }
@keyframes pulse { 50% { opacity:.3; } }
.stat { font-size:12px; color:var(--muted); }
main { padding:22px; display:grid; gap:18px; grid-template-columns:repeat(auto-fit,minmax(150px,1fr)); }
.card { background:var(--panel); border:1px solid var(--border); border-radius:12px; padding:16px 18px; }
.card .k { font-size:11px; color:var(--muted); letter-spacing:1px; text-transform:uppercase; }
.card .v { font-size:34px; font-weight:700; margin-top:6px; }
.card .v.anomalies { color:var(--anomaly); }
.card .v.edges { color:var(--think); }
.card .v.nodes { color:var(--accent); }
#focus { grid-column:1/-1; }
#focus .v { font-size:16px; color:var(--fg); font-weight:normal; }
#stream { grid-column:1/-1; }
#stream .v { font-size:12px; line-height:1.6; color:var(--dim); white-space:pre-wrap; max-height:320px; overflow-y:auto; font-family:inherit; }
#top { grid-column:1/-1; }
#top ol { margin:8px 0 0; padding-left:20px; font-size:13px; color:var(--fg); }
#top li { margin:2px 0; }
canvas { grid-column:1/-1; width:100%; height:180px; background:var(--panel); border:1px solid var(--border); border-radius:12px; }
</style>
</head>
<body>
<header>
  <h1>KAE · LIVE</h1>
  <span class="phase" id="phase">waiting…</span>
  <span class="stat" id="runinfo"></span>
</header>
<main>
  <div class="card" id="focus"><div class="k">focus</div><div class="v" id="focusValue">—</div></div>
  <div class="card"><div class="k">cycles</div><div class="v" id="cycles">0</div></div>
  <div class="card"><div class="k">nodes</div><div class="v nodes" id="nodes">0</div></div>
  <div class="card"><div class="k">edges</div><div class="v edges" id="edges">0</div></div>
  <div class="card"><div class="k">anomalies</div><div class="v anomalies" id="anomalies">0</div></div>
  <div class="card"><div class="k">sources</div><div class="v" id="sources">0</div></div>
  <canvas id="chart"></canvas>
  <div class="card" id="top"><div class="k">top concepts</div><div id="toplist"><ol></ol></div></div>
  <div class="card" id="stream"><div class="k">trace</div><div class="v" id="trace">…</div></div>
</main>
<script>
const $ = id => document.getElementById(id);
const history = [];
const es = new EventSource("/events");
es.onmessage = e => {
  const d = JSON.parse(e.data);
  if (d.phase && d.phase !== "") $("phase").textContent = d.phase;
  if (d.focus && d.focus !== "") $("focusValue").textContent = d.focus;
  if (d.cycles) $("cycles").textContent = d.cycles;
  if (d.nodes) $("nodes").textContent = d.nodes;
  if (d.edges) $("edges").textContent = d.edges;
  if (d.anomalies) $("anomalies").textContent = d.anomalies;
  if (d.sources) $("sources").textContent = d.sources;
  if (d.outputChunk && d.outputChunk !== "") { $("trace").textContent += d.outputChunk; $("trace").scrollTop = $("trace").scrollHeight; }
  if (d.reportLine && d.reportLine !== "") $("trace").textContent = d.reportLine + "\n";
  if (d.topNodes) {
    const ol = document.querySelector("#toplist ol");
    ol.innerHTML = d.topNodes.slice(0,12).map(n => "<li>" + escapeHtml(n) + "</li>").join("");
  }
  if (d.nodes > 0) { history.push({c:d.cycles,n:d.nodes,e:d.edges,a:d.anomalies}); draw(); }
};
es.onerror = () => $("phase").textContent = "disconnected";
function escapeHtml(s){ return (s||"").replace(/[&<>]/g, c => ({"&":"&amp;","<":"&lt;",">":"&gt;"}[c])); }
function draw(){
  const cv=$("chart"), ctx=cv.getContext("2d");
  const g=cv.getBoundingClientRect(); cv.width=g.width*2; cv.height=g.height*2;
  ctx.scale(2,2); const W=g.width, H=g.height;
  ctx.clearRect(0,0,W,H);
  const max = Math.max(10, ...history.map(h=>Math.max(h.n,h.e)));
  const pts = history.slice(-80); const step = W/Math.max(1,pts.length-1);
  const line = (key,color)=>{ ctx.beginPath(); ctx.strokeStyle=color; ctx.lineWidth=2;
    pts.forEach((p,i)=>{ const x=i*step, y=H-(p[key]/max)*(H-10)-5; i?ctx.lineTo(x,y):ctx.moveTo(x,y); }); ctx.stroke(); };
  line("n","#00ff88"); line("e","#4a9eff"); line("a","#ff4466");
}
window.addEventListener("resize", draw);
</script>
</body>
</html>`

function fmtTokens(n) {
  if (n >= 1e6) return (n / 1e6).toFixed(1) + "M";
  if (n >= 1e3) return Math.round(n / 1e3) + "K";
  return String(n);
}

function esc(s) {
  return String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
}

function fmtCost(c, unpriced) {
  return "$" + c.toFixed(c >= 100 ? 1 : 2) + (unpriced ? "+" : "");
}

async function render() {
  const data = await chrome.storage.local.get(["geminiWebEvents", "geminiWebSyncMeta"]);
  const events = Array.isArray(data.geminiWebEvents) ? data.geminiWebEvents : [];
  const meta = data.geminiWebSyncMeta || {};

  const badge = document.getElementById("statusBadge");
  if (meta.connected) {
    badge.textContent = `已连接 (${meta.platform || "桌面端"})`;
    badge.className = "badge ok";
  } else {
    badge.textContent = "未连接桌面端";
    badge.className = "badge off";
  }

  const startOfToday = new Date();
  startOfToday.setHours(0, 0, 0, 0);
  const cutoff = Date.now() - 7 * 24 * 60 * 60 * 1000;

  let todayCount = 0, todayTok = 0, todayCost = 0;
  let weekCount = 0, weekTok = 0, weekCost = 0;
  let todayUnpriced = false, weekUnpriced = false;
  const byModel = new Map();

  for (const ev of events) {
    const t = Date.parse(ev.timestamp);
    if (Number.isNaN(t) || t < cutoff) continue;
    const inp = ev.input_tokens || 0;
    const out = ev.output_tokens || 0;
    const tok = inp + out;
    const cost = estimateCost(ev.model, inp, out, t);

    weekCount++;
    weekTok += tok;
    weekCost += cost ?? 0;
    weekUnpriced ||= cost === null;

    if (t >= startOfToday.getTime()) {
      todayCount++;
      todayTok += tok;
      todayCost += cost ?? 0;
      todayUnpriced ||= cost === null;
    }

    const m = ev.model || "gemini-web";
    const cur = byModel.get(m) || { count: 0, tok: 0, cost: 0 };
    cur.count++;
    cur.tok += tok;
    cur.cost += cost ?? 0;
    cur.unpriced ||= cost === null;
    byModel.set(m, cur);
  }

  document.getElementById("todayCount").textContent = `${todayCount} 次`;
  document.getElementById("todayTokens").textContent = `${fmtTokens(todayTok)} tokens · ${fmtCost(todayCost, todayUnpriced)}`;
  document.getElementById("weekCount").textContent = `${weekCount} 次`;
  document.getElementById("weekTokens").textContent = `${fmtTokens(weekTok)} tokens · ${fmtCost(weekCost, weekUnpriced)}`;

  const listEl = document.getElementById("modelList");
  if (byModel.size === 0) {
    listEl.innerHTML = `<div class="sub">暂无记录，在 gemini.google.com 发送消息后自动统计</div>`;
  } else {
    const rows = [...byModel.entries()]
      .sort((a, b) => b[1].cost - a[1].cost || b[1].tok - a[1].tok)
      .slice(0, 5)
      .map(
        ([m, v]) =>
          `<div class="m-row"><span>${esc(m)}</span><span>${v.count}次 · ${fmtTokens(v.tok)} · ${fmtCost(v.cost, v.unpriced)}</span></div>`
      );
    listEl.innerHTML = rows.join("");
  }
}

document.getElementById("syncBtn").addEventListener("click", async () => {
  await chrome.runtime.sendMessage({ type: "SYNC_NOW" });
  render();
});

document.getElementById("clearBtn").addEventListener("click", async () => {
  await chrome.runtime.sendMessage({ type: "CLEAR_EVENTS" });
  render();
});

render();

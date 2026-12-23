package usage

import "net/http"

func (s *Store) handleDashboard(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(dashboardHTML))
}

const dashboardHTML = `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width,initial-scale=1" />
<title>Gauge</title>
<style>
  :root {
    --bg: #0f1117;
    --card: #171a23;
    --border: rgba(255,255,255,0.08);
    --text: #eef1f7;
    --muted: #8f98a8;
    --claude: #db7852;
    --ag: #5485f5;
    --codex: #24ad85;
    --gemini: #9b6bff;
    --warn: #f59e0b;
    --danger: #ef4444;
  }
  * { box-sizing: border-box; }
  body {
    margin: 0; padding: 20px;
    background: var(--bg); color: var(--text);
    font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", "Microsoft YaHei UI", sans-serif;
    display: flex; justify-content: center;
  }
  .wrap { width: 100%; max-width: 460px; display: flex; flex-direction: column; gap: 12px; }
  .header { display: flex; align-items: center; justify-content: space-between; }
  .title { font-size: 16px; font-weight: 700; letter-spacing: -0.2px; display: flex; align-items: center; gap: 8px; }
  .pill { font-size: 11px; color: var(--muted); background: rgba(255,255,255,0.06); padding: 2px 8px; border-radius: 999px; }
  .btn {
    border: 1px solid var(--border); background: var(--card); color: var(--text);
    padding: 6px 12px; border-radius: 8px; font-size: 12px; cursor: pointer;
  }
  .btn:hover { background: #1f2430; }
  .card {
    background: var(--card); border: 1px solid var(--border);
    border-radius: 12px; padding: 14px; display: flex; flex-direction: column; gap: 10px;
  }
  .card-head { display: flex; align-items: center; gap: 8px; }
  .dot {
    width: 22px; height: 22px; border-radius: 50%; display: grid; place-items: center;
    font-size: 12px; font-weight: 700;
  }
  .card-name { font-weight: 600; font-size: 14px; }
  .card-time { margin-left: auto; font-size: 11px; color: var(--muted); font-variant-numeric: tabular-nums; }
  .row { display: flex; flex-direction: column; gap: 5px; }
  .row-top { display: flex; align-items: baseline; gap: 8px; font-size: 12px; }
  .row-sub { color: var(--muted); font-size: 11px; }
  .row-pct { margin-left: auto; font-weight: 600; font-variant-numeric: tabular-nums; }
  .bar-bg { height: 6px; border-radius: 999px; background: rgba(255,255,255,0.08); overflow: hidden; }
  .bar-fg { height: 100%; border-radius: 999px; transition: width .25s ease; }
  .err {
    font-size: 12px; color: #fbbf24; background: rgba(245,158,11,0.12);
    padding: 8px 10px; border-radius: 8px;
  }
  .stats {
    border-top: 1px solid var(--border); padding-top: 10px;
    display: grid; grid-template-columns: 1fr 1fr; gap: 8px;
  }
  .stat-k { font-size: 11px; color: var(--muted); }
  .stat-v { font-size: 13px; font-weight: 600; font-variant-numeric: tabular-nums; margin-top: 2px; }
  .stat-v span { font-weight: 400; font-size: 11px; color: var(--muted); margin-left: 5px; }
  .models { display: flex; flex-direction: column; gap: 5px; margin-top: 4px; }
  .m-row { display: flex; font-size: 11px; color: var(--muted); gap: 8px; }
  .m-row .m-cost { margin-left: auto; color: var(--text); font-variant-numeric: tabular-nums; }
  .footer {
    display: flex; align-items: center; justify-content: space-between;
    font-size: 12px; color: var(--muted); padding: 4px 2px;
  }
  .footer strong { color: var(--text); }
</style>
</head>
<body>
<div class="wrap">
  <div class="header">
    <div class="title">Gauge <span class="pill" id="plat">Windows</span></div>
    <button class="btn" id="refreshBtn">立即刷新</button>
  </div>
  <div id="cards"></div>
  <div class="footer">
    <div>近 7 天合计：<strong id="totalWeek">$0.00</strong></div>
    <div>本地同步接口：<code>127.0.0.1:47321</code></div>
  </div>
</div>
<script>
const esc = s => String(s ?? '').replace(/[&<>"']/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
const fmtTokens = n => n >= 1e9 ? (n/1e9).toFixed(2)+'B' : n >= 1e6 ? (n/1e6).toFixed(1)+'M' : n >= 1e3 ? Math.round(n/1e3)+'K' : String(n||0);
const fmtCost = (c, unp) => (c >= 100 ? '$'+c.toFixed(1) : '$'+(c||0).toFixed(2)) + (unp ? '+' : '');
const fmtTime = iso => iso ? new Date(iso).toLocaleTimeString('zh-CN',{hour:'2-digit',minute:'2-digit'}) : '';
const barColor = (pct, acc) => pct >= 90 ? 'var(--danger)' : pct >= 70 ? 'var(--warn)' : acc;
const resetText = iso => {
  if (!iso) return '';
  const diff = Math.floor((new Date(iso) - Date.now()) / 1000);
  if (diff <= 0) return '即将重置';
  const d = Math.floor(diff/86400), h = Math.floor((diff%86400)/3600), m = Math.floor((diff%3600)/60);
  if (d > 0) return '剩 '+d+'天'+h+'小时';
  if (h > 0) return '剩 '+h+'小时'+m+'分';
  return '剩 '+m+'分钟';
};

function quotaRow(label, pct, resetIso, accent) {
  const p = Math.max(0, Math.min(100, pct || 0));
  const c = barColor(p, accent);
  const rt = resetText(resetIso);
  return '<div class="row"><div class="row-top"><span>'+esc(label)+'</span>'
    + (rt ? '<span class="row-sub">'+esc(rt)+'</span>' : '')
    + '<span class="row-pct" style="color:'+(p>=70?c:'inherit')+'">'+Math.round(p)+'%</span></div>'
    + '<div class="bar-bg"><div class="bar-fg" style="width:'+p+'%;background:'+c+'"></div></div></div>';
}

function localBlock(sum, strip) {
  if (!sum) return '';
  const tTot = (sum.today.input||0)+(sum.today.output||0)+(sum.today.cache_write||0)+(sum.today.cache_read||0);
  const wTot = (sum.week.input||0)+(sum.week.output||0)+(sum.week.cache_write||0)+(sum.week.cache_read||0);
  let html = '<div class="stats">'
    + '<div><div class="stat-k">今日 API 折算</div><div class="stat-v">'+fmtCost(sum.today.cost,sum.today.has_unpriced)+'<span>'+fmtTokens(tTot)+(sum.today.count?' · '+sum.today.count+'次':'')+'</span></div></div>'
    + '<div><div class="stat-k">近 7 天</div><div class="stat-v">'+fmtCost(sum.week.cost,sum.week.has_unpriced)+'<span>'+fmtTokens(wTot)+(sum.week.count?' · '+sum.week.count+'次':'')+'</span></div></div>'
    + '</div>';
  if (sum.week_by_model && sum.week_by_model.length) {
    html += '<div class="models">' + sum.week_by_model.slice(0,5).map(m => {
      const name = strip ? m.model.replace(strip,'') : m.model;
      const tot = (m.totals.input||0)+(m.totals.output||0)+(m.totals.cache_write||0)+(m.totals.cache_read||0);
      return '<div class="m-row"><span>'+esc(name)+'</span><span>'+fmtTokens(tot)+'</span><span class="m-cost">'+fmtCost(m.totals.cost,m.totals.has_unpriced)+'</span></div>';
    }).join('') + '</div>';
  }
  return html;
}

function render(s) {
  document.getElementById('plat').textContent = s.platform || 'desktop';
  document.getElementById('totalWeek').textContent = fmtCost(s.total_week_cost, s.week_has_unpriced);
  const en = s.config.enabled || {};
  let out = '';

  if (en.claude) {
    let body = '';
    if (s.claude_usage) {
      if (s.claude_usage.five_hour) body += quotaRow('5 小时窗口', s.claude_usage.five_hour.utilization, s.claude_usage.five_hour.resets_at, 'var(--claude)');
      const wl = (s.claude_usage.limits||[]).filter(l => l.group === 'weekly');
      if (!wl.length && s.claude_usage.seven_day) body += quotaRow('每周额度', s.claude_usage.seven_day.utilization, s.claude_usage.seven_day.resets_at, 'var(--claude)');
      wl.forEach(l => body += quotaRow('每周 · '+(l.scope?.model?.display_name||'全部模型'), l.percent, l.resets_at, 'var(--claude)'));
    }
    if (s.claude_error) body += '<div class="err">'+esc(s.claude_error.message)+'</div>';
    out += '<div class="card"><div class="card-head"><div class="dot" style="background:rgba(219,120,82,.18);color:var(--claude)">✳</div><div class="card-name">Claude Code</div><div class="card-time">'+fmtTime(s.claude_updated)+'</div></div>'+body+localBlock(s.claude_local,'claude-')+'</div>';
  }

  if (en.antigravity) {
    let body = '';
    const groups = s.ag_usage?.command?.data?.groups || [];
    groups.forEach(g => {
      body += '<div class="row-sub">'+esc(g.name)+'</div>';
      (g.buckets||[]).forEach(b => {
        const used = (1 - Math.max(0, Math.min(1, b.remaining_fraction ?? 1))) * 100;
        body += quotaRow(b.window==='5h'?'5 小时':b.window==='weekly'?'每周':(b.name||b.window||'限额'), used, b.reset_time, 'var(--ag)');
      });
    });
    if (s.ag_error) body += '<div class="err">'+esc(s.ag_error.message)+'</div>';
    out += '<div class="card"><div class="card-head"><div class="dot" style="background:rgba(84,133,245,.18);color:var(--ag)">✦</div><div class="card-name">Antigravity</div><div class="card-time">'+fmtTime(s.ag_updated)+'</div></div>'+body+localBlock(s.ag_local)+'</div>';
  }

  if (en.codex) {
    let body = '';
    if (s.codex_usage?.rate_limit) {
      const rl = s.codex_usage.rate_limit;
      if (rl.primary_window) body += quotaRow('主限额窗口', rl.primary_window.used_percent, rl.primary_window.reset_at ? new Date(rl.primary_window.reset_at*1000).toISOString() : null, 'var(--codex)');
      if (rl.secondary_window) body += quotaRow('次限额窗口', rl.secondary_window.used_percent, rl.secondary_window.reset_at ? new Date(rl.secondary_window.reset_at*1000).toISOString() : null, 'var(--codex)');
    }
    if (s.codex_error) body += '<div class="err">'+esc(s.codex_error.message)+'</div>';
    out += '<div class="card"><div class="card-head"><div class="dot" style="background:rgba(36,173,133,.18);color:var(--codex)">◎</div><div class="card-name">Codex</div><div class="card-time">'+fmtTime(s.codex_updated)+'</div></div>'+body+localBlock(s.codex_local)+'</div>';
  }

  if (en.gemini_web) {
    const gs = s.gemini_summary;
    let body = '';
    if (!gs || (!gs.today.count && !gs.week.count)) {
      body = '<div class="row-sub">尚未收到浏览器插件数据。安装 <code>gemini-web-extension</code> 并在 gemini.google.com 对话后自动同步。</div>';
    } else if (gs.rate_limited > 0) {
      body = '<div class="err">今日检测到 '+gs.rate_limited+' 次 Gemini 网页版限流提示</div>';
    }
    out += '<div class="card"><div class="card-head"><div class="dot" style="background:rgba(155,107,255,.18);color:var(--gemini)">✧</div><div class="card-name">Gemini 网页版</div><span class="pill">插件估算</span><div class="card-time">'+fmtTime(s.gemini_updated)+'</div></div>'+body+localBlock(gs)+'</div>';
  }

  document.getElementById('cards').innerHTML = out;
}

async function load() {
  const r = await fetch('/api/state');
  render(await r.json());
}
document.getElementById('refreshBtn').onclick = async () => {
  await fetch('/api/refresh', {method:'POST'});
  setTimeout(load, 800);
};
load();
setInterval(load, 15000);
</script>
</body>
</html>`

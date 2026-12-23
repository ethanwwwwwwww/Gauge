const SYNC_BASE = "http://127.0.0.1:47321";
const STORAGE_KEY = "geminiWebEvents";
const META_KEY = "geminiWebSyncMeta";
const SEVEN_DAYS_MS = 7 * 24 * 60 * 60 * 1000;

async function getEvents() {
  const res = await chrome.storage.local.get(STORAGE_KEY);
  const list = Array.isArray(res[STORAGE_KEY]) ? res[STORAGE_KEY] : [];
  const cutoff = Date.now() - SEVEN_DAYS_MS;
  return list.filter((e) => {
    const t = Date.parse(e.timestamp);
    return !Number.isNaN(t) && t >= cutoff;
  });
}

async function saveEvents(list) {
  const trimmed = list.slice(-2000);
  await chrome.storage.local.set({ [STORAGE_KEY]: trimmed });
}

async function setMeta(patch) {
  const cur = (await chrome.storage.local.get(META_KEY))[META_KEY] || {};
  await chrome.storage.local.set({ [META_KEY]: { ...cur, ...patch } });
}

async function syncToDesktop() {
  const events = await getEvents();
  try {
    const healthResp = await fetch(`${SYNC_BASE}/api/health`, { method: "GET" });
    if (!healthResp.ok) throw new Error("health failed");
    const health = await healthResp.json();

    if (events.length > 0) {
      const resp = await fetch(`${SYNC_BASE}/api/gemini-web/sync`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ events }),
      });
      if (!resp.ok) throw new Error(`HTTP ${resp.status}`);
    }

    await setMeta({
      connected: true,
      platform: health.platform || "desktop",
      lastSyncAt: new Date().toISOString(),
      lastError: "",
    });
    return { ok: true, count: events.length, platform: health.platform };
  } catch (err) {
    await setMeta({
      connected: false,
      lastError: String(err?.message || err),
    });
    return { ok: false, error: String(err?.message || err) };
  }
}

chrome.runtime.onInstalled.addListener(() => {
  chrome.alarms.create("syncDesktop", { periodInMinutes: 1 });
  syncToDesktop();
});

chrome.alarms.onAlarm.addListener((alarm) => {
  if (alarm.name === "syncDesktop") {
    syncToDesktop();
  }
});

chrome.runtime.onMessage.addListener((msg, _sender, sendResponse) => {
  if (!msg) return;
  if (msg.type === "GEMINI_EVENT" && msg.event) {
    (async () => {
      const events = await getEvents();
      events.push(msg.event);
      await saveEvents(events);
      const res = await syncToDesktop();
      sendResponse({ ok: true, sync: res });
    })();
    return true;
  }
  if (msg.type === "SYNC_NOW") {
    syncToDesktop().then(sendResponse);
    return true;
  }
  if (msg.type === "CLEAR_EVENTS") {
    saveEvents([]).then(() => sendResponse({ ok: true }));
    return true;
  }
});

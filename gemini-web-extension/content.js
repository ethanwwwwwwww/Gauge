// Runs in ISOLATED world on https://gemini.google.com/*
(function () {
  const CHANNEL = "gauge-gemini";

  // CJK-aware token estimation:
  // - CJK characters average ~1.5 tokens each
  // - ASCII / Latin text averages ~1 token per 4 characters
  function estimateTokens(text) {
    if (!text || typeof text !== "string") return 0;
    const trimmed = text.trim();
    if (!trimmed) return 0;
    let cjk = 0;
    for (let i = 0; i < trimmed.length; i++) {
      const code = trimmed.charCodeAt(i);
      if (
        (code >= 0x4e00 && code <= 0x9fff) ||
        (code >= 0x3400 && code <= 0x4dbf) ||
        (code >= 0x3040 && code <= 0x30ff) ||
        (code >= 0xac00 && code <= 0xd7af)
      ) {
        cjk++;
      }
    }
    const other = trimmed.length - cjk;
    return Math.max(1, Math.round(cjk * 1.5 + other / 4));
  }

  function detectActiveModel() {
    // Try common Gemini model selector buttons/labels in the DOM
    const selectors = [
      "[data-test-id='bard-mode-menu-button']",
      "button[aria-label*='model' i]",
      "button[aria-label*='模型']",
      ".logo-pill-label-container",
      ".model-picker-button",
      "bard-mode-switcher",
    ];
    for (const sel of selectors) {
      const el = document.querySelector(sel);
      if (!el) continue;
      for (const label of [el.textContent, el.getAttribute("aria-label")]) {
        const id = geminiModel(label);
        if (id !== "gemini-web") return id;
      }
    }
    return "gemini-web";
  }

  function getLatestDOMText(selectors) {
    for (const sel of selectors) {
      const nodes = document.querySelectorAll(sel);
      if (nodes.length > 0) {
        const last = nodes[nodes.length - 1];
        const t = (last.innerText || last.textContent || "").trim();
        if (t) return t;
      }
    }
    return "";
  }

  window.addEventListener("message", (ev) => {
    if (ev.source !== window || !ev.data || ev.data.channel !== CHANNEL) return;
    if (ev.data.type !== "STREAM_GENERATE_DONE") return;

    // Wait briefly for DOM to settle in case replyText was empty and we need DOM fallback
    setTimeout(() => {
      let promptText = ev.data.promptText || "";
      let replyText = ev.data.replyText || "";

      if (!promptText) {
        promptText = getLatestDOMText(["user-query", ".user-query-container", "[data-test-id='user-query']"]);
      }
      if (!replyText) {
        replyText = getLatestDOMText(["model-response", ".model-response-text", "message-content"]);
      }

      const inputTokens = estimateTokens(promptText);
      let outputTokens = estimateTokens(replyText);
      if (outputTokens === 0 && ev.data.rawReplyLength > 200) {
        // Fallback rough estimate from raw stream payload when structure changes
        outputTokens = Math.max(10, Math.round(ev.data.rawReplyLength / 24));
      }

      if (inputTokens === 0 && outputTokens === 0 && !ev.data.rateLimited) {
        return;
      }

      const event = {
        id: `gw-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`,
        timestamp: ev.data.timestamp || new Date().toISOString(),
        model: detectActiveModel(),
        input_tokens: inputTokens,
        output_tokens: outputTokens,
        rate_limited: Boolean(ev.data.rateLimited),
        source: "gemini.google.com",
      };

      chrome.runtime.sendMessage({ type: "GEMINI_EVENT", event }).catch(() => {});
    }, 600);
  });
})();

// Runs in MAIN world on https://gemini.google.com/* to observe StreamGenerate calls.
(function () {
  if (window.__gaugeGeminiHooked) return;
  window.__gaugeGeminiHooked = true;

  const CHANNEL = "gauge-gemini";
  const isGenerateURL = (url) => {
    if (!url || typeof url !== "string") return false;
    return (
      url.includes("StreamGenerate") ||
      url.includes("BardFrontendService") && url.includes("Generate")
    );
  };

  function extractPromptText(body) {
    if (!body) return "";
    try {
      let raw = "";
      if (typeof body === "string") {
        raw = body;
      } else if (body instanceof URLSearchParams) {
        raw = body.toString();
      } else if (body instanceof FormData) {
        raw = String(body.get("f.req") || "");
      }
      if (raw.includes("f.req=")) {
        const params = new URLSearchParams(raw);
        raw = params.get("f.req") || raw;
      }
      // f.req is nested JSON string: [null, "[[\"prompt text\", ...], ...]"]
      const outer = JSON.parse(raw);
      if (Array.isArray(outer) && typeof outer[1] === "string") {
        const inner = JSON.parse(outer[1]);
        if (Array.isArray(inner) && Array.isArray(inner[0]) && typeof inner[0][0] === "string") {
          return inner[0][0];
        }
      }
      return raw.slice(0, 8000);
    } catch {
      return typeof body === "string" ? body.slice(0, 4000) : "";
    }
  }

  function extractResponseText(raw) {
    if (!raw || typeof raw !== "string") return "";
    // Gemini returns Batchexecute chunks prefixed with )]}' and length lines.
    // Extract longest plausible text segments from JSON payloads as a robust estimate.
    let best = "";
    const lines = raw.split("\n");
    for (const line of lines) {
      const trimmed = line.trim();
      if (!trimmed.startsWith("[")) continue;
      try {
        const arr = JSON.parse(trimmed);
        if (!Array.isArray(arr)) continue;
        for (const item of arr) {
          if (Array.isArray(item) && typeof item[2] === "string") {
            try {
              const payload = JSON.parse(item[2]);
              // Typical candidate text lives at payload[4][0][1][0]
              const cand = payload?.[4]?.[0]?.[1]?.[0];
              if (typeof cand === "string" && cand.length > best.length) {
                best = cand;
              }
            } catch {
              // ignore non-JSON inner string
            }
          }
        }
      } catch {
        // ignore partial chunk
      }
    }
    return best;
  }

  function detectRateLimit(raw, status) {
    if (status === 429) return true;
    if (!raw) return false;
    const lower = raw.toLowerCase();
    return (
      lower.includes("resource_exhausted") ||
      lower.includes("rate limit") ||
      lower.includes("usage limit") ||
      raw.includes("已达到上限") ||
      raw.includes("达到使用上限")
    );
  }

  const origFetch = window.fetch;
  window.fetch = async function (...args) {
    const [resource, init] = args;
    const url = typeof resource === "string" ? resource : resource?.url || "";
    const shouldTrack = isGenerateURL(url);
    const promptText = shouldTrack ? extractPromptText(init?.body) : "";

    const resp = await origFetch.apply(this, args);
    if (shouldTrack) {
      try {
        const cloned = resp.clone();
        cloned.text().then((text) => {
          const replyText = extractResponseText(text);
          const rateLimited = detectRateLimit(text, resp.status);
          window.postMessage(
            {
              channel: CHANNEL,
              type: "STREAM_GENERATE_DONE",
              promptText,
              replyText,
              rawReplyLength: text.length,
              status: resp.status,
              rateLimited,
              timestamp: new Date().toISOString(),
            },
            "*"
          );
        }).catch(() => {});
      } catch {
        // ignore clone failure
      }
    }
    return resp;
  };

  // Also hook XMLHttpRequest in case Gemini uses XHR for StreamGenerate
  const origOpen = XMLHttpRequest.prototype.open;
  const origSend = XMLHttpRequest.prototype.send;
  XMLHttpRequest.prototype.open = function (method, url, ...rest) {
    this.__cubUrl = typeof url === "string" ? url : "";
    return origOpen.call(this, method, url, ...rest);
  };
  XMLHttpRequest.prototype.send = function (body) {
    if (isGenerateURL(this.__cubUrl)) {
      const promptText = extractPromptText(body);
      this.addEventListener("loadend", () => {
        try {
          const text = typeof this.responseText === "string" ? this.responseText : "";
          const replyText = extractResponseText(text);
          const rateLimited = detectRateLimit(text, this.status);
          window.postMessage(
            {
              channel: CHANNEL,
              type: "STREAM_GENERATE_DONE",
              promptText,
              replyText,
              rawReplyLength: text.length,
              status: this.status,
              rateLimited,
              timestamp: new Date().toISOString(),
            },
            "*"
          );
        } catch {
          // ignore
        }
      });
    }
    return origSend.call(this, body);
  };
})();

function geminiModel(label) {
  const text = (label || "").trim().toLowerCase();
  const named = text.match(/\b(carbon|argon|neon|hydrogen|helium)\b/);
  if (named) return named[1] === "helium" ? "gemini-helium" : "gemini-4-" + named[1];
  const version = text.match(/\b[234](?:\.\d+)?\b/);
  const kind = text.match(/\b(pro|flash(?:[ -]?lite)?)\b/);
  if (!version || !kind || /\b(image|tts|live)\b/.test(text)) return "gemini-web";
  const family = kind[1].endsWith("lite") ? "flash-lite" : kind[1];
  return "gemini-" + version[0] + "-" + family;
}

function estimateCost(model, input, output, timestamp) {
  const p = GEMINI_PRICES[geminiModel(model)];
  if (!p) return null;
  const long = input > p.threshold;
  const sum = input * p.input * (long ? p.longInputFactor : 1)
    + output * p.output * (long ? p.longOutputFactor : 1);
  return sum * (timestamp >= p.doubleFrom * 1000 ? 2 : 1) / 1e6;
}

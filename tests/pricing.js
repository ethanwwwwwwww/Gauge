const fs = require("node:fs");
const vm = require("node:vm");
const assert = require("node:assert/strict");
const context = vm.createContext({});
for (const name of ["pricing", "models"]) {
  vm.runInContext(fs.readFileSync("gemini-web-extension/" + name + ".js", "utf8"), context);
}
const { geminiModel, estimateCost } = context;
for (const [label, id] of [
  ["Gemini Helium", "gemini-helium"], ["Gemini 4 Neon", "gemini-4-neon"],
  ["3.5 Flash Lite", "gemini-3.5-flash-lite"], ["Pro", "gemini-web"],
  ["Gemini 3.8 Flash TTS", "gemini-web"], ["快速", "gemini-web"],
]) assert.equal(geminiModel(label), id);
for (const c of require("../windows/internal/usage/testdata/costs.json")) {
  if (!c.model.startsWith("gemini") || c.write5m) continue;
  const cost = estimateCost(c.model, c.input, c.output ?? 0, (c.time ?? 0) * 1000);
  if (c.usd == null) assert.equal(cost, null);
  else assert.ok(Math.abs(cost - c.usd) < 1e-10, c.model);
}
console.log("Gemini extension pricing tests passed");

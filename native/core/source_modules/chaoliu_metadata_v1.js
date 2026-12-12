// Reviewed data-only metadata adapter; preserve order and exact source text.
async function transform(raw) {
  const fields = JSON.parse(raw);
  if (!Array.isArray(fields)) throw Error("Invalid metadata");
  return JSON.stringify(Array.from(new Set(fields.filter(v => typeof v === "string" && v.length > 0))));
}

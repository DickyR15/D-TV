// D-TV bundled Hanxiaoquan detail metadata adapter (v1).
// Native code supplies parsed metadata; no URLs, access or network operations.
async function transform(raw) {
  const fields = JSON.parse(raw);
  return JSON.stringify({
    description: fields["剧情"] || fields["简介"] || "",
    remark: fields["更新"] || fields["状态"] || ""
  });
}

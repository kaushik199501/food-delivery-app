/** Hands the browser a file to save. Text gets a byte order mark, so Excel reads Bengali and Hindi names. */
export function saveFile(content: Blob | string, name: string) {
  const url = URL.createObjectURL(typeof content === "string" ? new Blob(["\ufeff", content], { type: "text/csv;charset=utf-8" }) : content);
  const a = document.createElement("a");
  a.href = url;
  a.download = name;
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 10_000);
}

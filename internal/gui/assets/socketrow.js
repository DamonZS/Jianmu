export function socketRow(anchor, draft, socketable, compressible) {
  const control = el("select", "socket-mode");
  control.name = "socket";
  for (const [value, label] of [["", "Default"], ["auto", "Automatic"], ["on", "On"], ["off", "Off"]]) {
    control.append(new Option(t(label), value));
  }
  control.value = draft.socket || "";
  control.onchange = () => { draft.socket = control.value; };
  const socket = field(t("WebSocket"), control);
  const [toggle, checkbox] = tick(t("Compress large Responses requests with zstd"), !!draft.requestZstd);
  checkbox.onchange = () => { draft.requestZstd = checkbox.checked; };
  const compression = field(t("Request compression"), toggle, t("Only for POST /responses with JSON bodies of 256 KiB or more. The upstream must support Content-Encoding: zstd; leave this off unless confirmed."));
  anchor.replaceWith(...socket, ...compression);
  return () => {
    const socketDisplay = socketable() ? "" : "none";
    const compressionDisplay = compressible() ? "" : "none";
    for (const element of socket) element.style.display = socketDisplay;
    for (const element of compression) element.style.display = compressionDisplay;
  };
}

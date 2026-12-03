export function socketRow(anchor, draft, socketable) {
  const control = el("select", "socket-mode");
  control.name = "socket";
  for (const [value, label] of [["", "Default"], ["auto", "Automatic"], ["on", "On"], ["off", "Off"]]) {
    control.append(new Option(t(label), value));
  }
  control.value = draft.socket || "";
  control.onchange = () => { draft.socket = control.value; };
  const row = field(t("WebSocket"), control);
  anchor.replaceWith(...row);
  return () => {
    const display = socketable() ? "" : "none";
    for (const element of row) element.style.display = display;
  };
}

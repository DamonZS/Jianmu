let hermesAuxOpen = false;
window.hermesRows = function (a, kv, line, fieldBtn) {
  const bots = a.fields.filter((field) => field.key.startsWith("profile:"));
  if (bots.length) kv(t("Other profiles"), ...bots.map((field) => line(el("span", "ag-tier", field.label), fieldBtn(field, "ag-pick"), el("span", "ag-hint", "hermes -p " + field.key.slice(8)))));
  const aux = a.fields.filter((f) => f.key.startsWith("aux:"));
  if (!aux.length) return;
  const fold = el("details", "ag-aux adv"), body = el("div", "ag-aux-list");
  fold.open = hermesAuxOpen;
  fold.append(el("summary", "", t("Advanced")), body);
  fold.ontoggle = () => { hermesAuxOpen = fold.open; };
  body.append(...aux.map((field) => line(el("span", "ag-tier", t(field.label)), fieldBtn(field, "ag-pick"))));
  kv(t("Auxiliary models"), fold);
};

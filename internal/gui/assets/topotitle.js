// The toporeduce account beside the window's name.
(function () {
  const box = $("#topo"), login = $("#topoLogin"), user = $("#topoUser"), bell = $("#topoBell"), dot = $("#topoDot"), balance = $("#topoBalance");
  if (!box || !balance || web || mode !== "window") return;

  if (window.bootPrefs?.topoCaption) {
    const caption = $("#topoCaption");
    caption.hidden = false;
    caption.lastElementChild.before(box);
    caption.ondblclick = (event) => {
      if (!event.target.closest("button")) winRuntime.then((runtime) => runtime?.Window.ToggleMaximise());
    };
    for (const button of caption.querySelectorAll("[data-caption]")) {
      button.onclick = () => winRuntime.then((runtime) => runtime?.Window[button.dataset.caption]());
    }
  }

  const ICONS = {
    tokens: "M3.5 5.5h9v6h-9zM3.5 8h9M10 9.5h1.5",
    logs: "M4.5 3.5h7v9h-7zM6 6h4M6 8h4M6 10h2",
    dashboard: "M3.5 3.5h4v4h-4zM8.5 3.5h4v2h-4zM8.5 7.5h4v5h-4zM3.5 9.5h4v3h-4z",
    wallet: "M3.5 5h9v7h-9zM3.5 7h9M11 9.5h1.5",
    exit: "M6 3.5H3.5v9H6M9.5 5.5 12 8l-2.5 2.5M12 8H6",
  };
  const signed = (s) => !!(s && Number(s.id) > 0 && s.name);
  const noticeKind = (m) => /失败|错误|出错|未完成|无法|失效|failed|failure|error|denied/i.test(m) ? "err" : "ok";

  let state = null, seenNotice = "", busy = false, tick = 0;

  function showBalance(bal) {
    const parts = [];
    if (bal && typeof bal === "object") {
      for (const [key, low, label] of [["wallet", "wallet_low", "Balance"], ["plan", "plan_low", "Plan"]]) {
        if (typeof bal[key] !== "string" || !bal[key]) continue;
        const part = el("span", "tb-" + key + (bal[low] ? " low" : ""), bal[key]);
        part.title = t(label);
        part.dataset.label = part.title;
        parts.push(part);
      }
    }
    balance.replaceChildren(...parts);
    balance.hidden = !parts.length;
  }

  function apply(next) {
    if (!next || typeof next !== "object" || !("id" in next)) return;
    state = next;
    const on = signed(next);
    login.hidden = on;
    user.hidden = !on;
    bell.hidden = !on;
    dot.hidden = !on || !next.unread;
    if (on) {
      const name = String(next.name);
      user.replaceChildren(
        el("span", "topo-avatar", name.slice(0, 1).toUpperCase()),
        el("span", "topo-user-name", name),
        svg(CHEV, 10, 1.5),
      );
      user.title = name;
      user.setAttribute("aria-label", t("Account") + ": " + name);
    }
    showBalance(on ? next.balance : null);
    if (typeof next.notice === "string" && next.notice) {
      if (next.notice !== seenNotice) {
        seenNotice = next.notice;
        status(next.notice, noticeKind(next.notice));
      }
    } else seenNotice = "";
    box.hidden = false;
    syncPoll();
    fitTop?.();
  }

  async function refresh() {
    if (busy || document.visibilityState === "hidden") return;
    busy = true;
    try {
      apply(await api("topo/status"));
    } catch {
      if (!state) box.hidden = true, syncPoll();
    } finally {
      busy = false;
    }
  }

  function syncPoll() {
    clearInterval(tick);
    tick = state && document.visibilityState !== "hidden" ? setInterval(refresh, 12000) : 0;
  }

  async function open(page) {
    try {
      const next = await api("topo/open", { page });
      if (next && typeof next === "object" && "id" in next) apply(next);
      else await refresh();
      if (page === "announcements" || page === "logout") setTimeout(refresh, 1200), setTimeout(refresh, 3500);
    } catch (e) {
      statusErr(e);
    }
  }

  login.onclick = () => open("login");
  bell.onclick = () => open("announcements");

  let leaveTimer;
  function leave(event) {
    if (event.pointerType !== "mouse" || agentMenu?.anchor !== user) return;
    const menu = agentMenu;
    clearTimeout(leaveTimer);
    leaveTimer = setTimeout(() => {
      if (agentMenu === menu && !menu.box.matches(":hover") && !user.matches(":hover")) closeAgentMenu();
    }, 250);
  }
  user.onpointerleave = leave;

  user.onclick = () => {
    if (!signed(state)) return;
    const again = agentMenu?.anchor === user;
    closeAgentMenu();
    if (again) return;
    openRowMenu(user, [
      { name: "Manage API keys", icon: ICONS.tokens, run: () => open("tokens") },
      { name: "Logs", icon: ICONS.logs, run: () => open("logs") },
      { name: "Dashboard", icon: ICONS.dashboard, run: () => open("dashboard") },
      { name: "Wallet", icon: ICONS.wallet, run: () => open("wallet") },
      { name: "Settings", icon: PREFS_GLYPH, sep: true, run: () => open("settings") },
      { name: "Open in browser", icon: OUT, run: () => open("external") },
      { name: "Log out", icon: ICONS.exit, sep: true, run: () => open("logout") },
    ]);
    agentMenu.box.onpointerleave = leave;
  };

  addEventListener("focus", refresh);
  document.addEventListener("visibilitychange", () => {
    if (document.visibilityState === "visible") refresh();
    syncPoll();
  });
  refresh();
  syncPoll();
})();

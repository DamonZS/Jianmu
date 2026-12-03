function setupArtifactFiles(config, bridge) {
  let grant = "prompt";
  let pending = null;
  let generation = 0;
  const words = {
    "zh-CN": ["项目文件", "允许此页面读取以下项目目录？", "允许读取", "取消", "保存文件？", "保存", "撤销文件访问"],
    "zh-TW": ["專案檔案", "允許此頁面讀取以下專案目錄？", "允許讀取", "取消", "儲存檔案？", "儲存", "撤銷檔案存取"],
    "ja-JP": ["プロジェクトファイル", "このページに次のフォルダーの読み取りを許可しますか？", "許可", "キャンセル", "ファイルを保存しますか？", "保存", "アクセスを取り消す"],
    "de-DE": ["Projektdateien", "Darf diese Seite diesen Projektordner lesen?", "Lesen erlauben", "Abbrechen", "Datei speichern?", "Speichern", "Dateizugriff widerrufen"],
  }[document.documentElement.lang] || ["Project files", "Allow this page to read this project folder?", "Allow reading", "Cancel", "Save file?", "Save", "Revoke file access"];

  function setGrant(next, request) {
    grant = next;
    bridge.toPage({ type: "grants", req: request, grants: bridge.grants() });
  }

  bridge.permission("files", () => grant, (panel) => {
    const row = document.createElement("p");
    const revoke = document.createElement("button");
    revoke.type = "button";
    revoke.textContent = words[6];
    revoke.disabled = grant === "prompt";
    revoke.onclick = () => {
      generation++;
      setGrant("prompt");
      revoke.disabled = true;
    };
    row.append(words[0] + " ", revoke);
    panel.append(row);
  });

  async function request(operation, details = {}) {
    const response = await fetch(config.api + "/files", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ ...details, op: operation, t: config.token, version: config.version }),
    });
    if (!response.ok) throw (await response.json()).error;
    return response;
  }

  function ask(title, detail, action) {
    const dialog = document.createElement("dialog");
    const form = document.createElement("form");
    form.method = "dialog";
    const heading = document.createElement("h2");
    heading.textContent = title;
    const description = document.createElement("p");
    description.textContent = detail;
    const cancel = document.createElement("button");
    cancel.textContent = words[3];
    cancel.value = "cancel";
    cancel.autofocus = true;
    const allow = document.createElement("button");
    allow.textContent = action;
    allow.value = "allow";
    form.append(heading, description, cancel, allow);
    dialog.append(form);
    dialog.setAttribute("aria-label", title);
    document.body.append(dialog);
    return new Promise((resolve) => {
      dialog.addEventListener("close", () => {
        const accepted = dialog.returnValue === "allow";
        dialog.remove();
        resolve(accepted);
      }, { once: true });
      dialog.showModal();
    });
  }

  function authorize() {
    if (grant !== "prompt") return Promise.resolve(grant === "granted");
    if (!pending) {
      const current = generation;
      pending = request("where").then((response) => response.json()).then(async (where) => {
        if (current !== generation) return false;
        const allow = await ask(words[1], where.folder, words[2]);
        if (current !== generation) return false;
        setGrant(allow ? "granted" : "denied");
        return allow;
      }).finally(() => { pending = null; });
    }
    return pending;
  }

  bridge.on("files-ask", async (message) => {
    try { await authorize(); } catch { setGrant("denied"); }
    setGrant(grant, message.req);
  });
  bridge.on("files", async (message) => {
    const answer = { type: "files-done", req: message.req };
    const current = generation;
    try {
      if (!["list", "read", "download"].includes(message.op)) throw { code: "bad_request" };
      if (!await authorize() || current !== generation) throw { code: "not_granted" };
      const { path, recursive, cursor, offset, length } = message;
      if (message.op === "download") {
        const file = await (await request("stat", { path })).json();
        if (!await ask(words[4], file.name, words[5]) || current !== generation) throw { code: "declined" };
        const blob = await (await request("save", { path, revision: file.revision })).blob();
        if (current !== generation) throw { code: "not_granted" };
        const url = URL.createObjectURL(blob);
        const link = document.createElement("a");
        link.href = url;
        link.download = file.name;
        link.click();
        setTimeout(() => URL.revokeObjectURL(url), 30000);
        answer.result = {};
      } else {
        const response = await request(message.op, { path, recursive, cursor, offset, length });
        answer.result = message.op === "list" ? await response.json() : {
          bytes: await response.arrayBuffer(),
          size: Number(response.headers.get("X-Magpie-Size")),
          revision: response.headers.get("X-Magpie-Revision"),
        };
      }
    } catch (error) {
      answer.error = { code: error?.code || "unavailable", message: error?.message || words[0], retryAfterMs: error?.retryAfterMs };
    }
    if (current === generation) bridge.toPage(answer);
  });
  bridge.onLoad(() => { generation++; });
}

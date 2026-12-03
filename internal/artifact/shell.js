(function (C) {
  "use strict";
  var frame = document.getElementById("page"), ui = document.getElementById("ui");
  frame.src = C.src + (location.hash === "#install" ? "" : location.hash);
  var WORDS = {"zh":{"Install as app":"安装为应用","Install “{name}”?":"安装“{name}”？","It opens in its own window, always at its newest version.":"它在自己的窗口里打开，总是最新版本。","Install":"安装","In Safari, choose File › Add to Dock.":"在 Safari 里选择“文件 › 添加到程序坞”。","Use the app button in the address bar.":"使用地址栏里的应用按钮。","This browser can't install apps. Open the page in Chrome, Edge or Safari.":"这个浏览器不能安装应用。请在 Chrome、Edge 或 Safari 里打开这个页面。","OK":"好","Cancel":"取消"},"zh-TW":{"Install as app":"安裝為應用程式","Install “{name}”?":"安裝「{name}」？","It opens in its own window, always at its newest version.":"它在自己的視窗裡開啟，永遠是最新版本。","Install":"安裝","In Safari, choose File › Add to Dock.":"在 Safari 裡選擇「檔案 › 加入 Dock」。","Use the app button in the address bar.":"使用網址列裡的應用程式按鈕。","This browser can't install apps. Open the page in Chrome, Edge or Safari.":"這個瀏覽器無法安裝應用程式。請在 Chrome、Edge 或 Safari 裡開啟這個頁面。","OK":"好","Cancel":"取消"},"ja":{"Install as app":"アプリとしてインストール","Install “{name}”?":"「{name}」をインストールしますか？","It opens in its own window, always at its newest version.":"専用のウインドウで、常に最新のバージョンで開きます。","Install":"インストール","In Safari, choose File › Add to Dock.":"Safari で「ファイル › Dock に追加」を選んでください。","Use the app button in the address bar.":"アドレスバーのアプリボタンを使ってください。","This browser can't install apps. Open the page in Chrome, Edge or Safari.":"このブラウザはアプリをインストールできません。Chrome、Edge または Safari でページを開いてください。","OK":"OK","Cancel":"キャンセル"},"de":{"Install as app":"Als App installieren","Install “{name}”?":"„{name}“ installieren?","It opens in its own window, always at its newest version.":"Sie öffnet sich in einem eigenen Fenster, immer in der neuesten Version.","Install":"Installieren","In Safari, choose File › Add to Dock.":"Wähle in Safari „Ablage › Zum Dock hinzufügen“.","Use the app button in the address bar.":"Nutze die App-Taste in der Adressleiste.","This browser can't install apps. Open the page in Chrome, Edge or Safari.":"Dieser Browser kann keine Apps installieren. Öffne die Seite in Chrome, Edge oder Safari.","OK":"OK","Cancel":"Abbrechen"}};
  var speechWords = {
    zh: { "Comment": "评论", "Comments": "评论", "Add comments": "添加评论", "Add a comment": "添加评论", "Reply": "回复", "Send to {agent}": "发给 {agent}", "Open": "未解决", "Resolved": "已解决", "Resolve": "解决", "Reopen": "重新打开", "Delete": "删除", "Delete?": "确定删除？", "Close": "关闭", "Stop": "停止", "Try again": "重试", "{agent} is working…": "{agent} 正在处理…", "Waiting for {agent}…": "等待 {agent}…", "{agent} couldn't finish: {error}": "{agent} 没能完成：{error}", "No comments yet": "还没有评论", "No resolved comments": "没有已解决的评论", "Comment on the page": "评论整个页面", "You": "你", "The whole page": "整个页面", "Couldn't post: {error}": "没能发出：{error}", "1 reply": "1 条回复", "{n} replies": "{n} 条回复", "magpie can't be reached": "连不上 magpie", "No agent can take it on this computer": "这台电脑上没有能处理它的 agent", "Save “{name}”?": "保存“{name}”？", "Save": "保存", "Cancel": "取消", "Reading aloud": "正在朗读", "Listening": "正在听", "Let “{name}” take dictation?": "允许“{name}”听写？", "It gets the words you say, never the sound.": "它只拿到你说的文字，拿不到声音。", "Allow": "允许", "Don't allow": "不允许", "Ask": "询问", "Permissions": "权限", "Dictation": "听写" },
    "zh-TW": { "Comment": "留言", "Comments": "留言", "Add comments": "新增留言", "Add a comment": "新增留言", "Reply": "回覆", "Send to {agent}": "傳給 {agent}", "Open": "未解決", "Resolved": "已解決", "Resolve": "解決", "Reopen": "重新開啟", "Delete": "刪除", "Delete?": "確定刪除？", "Close": "關閉", "Stop": "停止", "Try again": "重試", "{agent} is working…": "{agent} 正在處理…", "Waiting for {agent}…": "等待 {agent}…", "{agent} couldn't finish: {error}": "{agent} 沒能完成：{error}", "No comments yet": "還沒有留言", "No resolved comments": "沒有已解決的留言", "Comment on the page": "留言給整個頁面", "You": "你", "The whole page": "整個頁面", "Couldn't post: {error}": "沒能送出：{error}", "1 reply": "1 則回覆", "{n} replies": "{n} 則回覆", "magpie can't be reached": "連不上 magpie", "No agent can take it on this computer": "這台電腦上沒有能處理它的 agent", "Save “{name}”?": "儲存「{name}」？", "Save": "儲存", "Cancel": "取消", "Reading aloud": "正在朗讀", "Listening": "正在聽", "Let “{name}” take dictation?": "允許「{name}」聽寫？", "It gets the words you say, never the sound.": "它只拿到你說的文字，拿不到聲音。", "Allow": "允許", "Don't allow": "不允許", "Ask": "詢問", "Permissions": "權限", "Dictation": "聽寫" },
    ja: { "Comment": "コメント", "Comments": "コメント", "Add comments": "コメントを追加", "Add a comment": "コメントを追加", "Reply": "返信", "Send to {agent}": "{agent} に送る", "Open": "未解決", "Resolved": "解決済み", "Resolve": "解決", "Reopen": "再開", "Delete": "削除", "Delete?": "削除しますか？", "Close": "閉じる", "Stop": "停止", "Try again": "再試行", "{agent} is working…": "{agent} が作業中…", "Waiting for {agent}…": "{agent} を待っています…", "{agent} couldn't finish: {error}": "{agent} は完了できませんでした：{error}", "No comments yet": "コメントはまだありません", "No resolved comments": "解決済みのコメントはありません", "Comment on the page": "ページ全体にコメント", "You": "あなた", "The whole page": "ページ全体", "Couldn't post: {error}": "投稿できませんでした：{error}", "1 reply": "返信 1 件", "{n} replies": "返信 {n} 件", "magpie can't be reached": "magpie に接続できません", "No agent can take it on this computer": "このコンピュータには対応できる agent がありません", "Save “{name}”?": "「{name}」を保存しますか？", "Save": "保存", "Cancel": "キャンセル", "Reading aloud": "読み上げ中", "Listening": "聞き取り中", "Let “{name}” take dictation?": "「{name}」に音声入力を許可しますか？", "It gets the words you say, never the sound.": "渡るのは話した言葉だけで、音声は渡りません。", "Allow": "許可", "Don't allow": "許可しない", "Ask": "毎回確認", "Permissions": "権限", "Dictation": "音声入力" },
    de: { "Comment": "Kommentieren", "Comments": "Kommentare", "Add comments": "Kommentare hinzufügen", "Add a comment": "Kommentar hinzufügen", "Reply": "Antworten", "Send to {agent}": "An {agent} senden", "Open": "Offen", "Resolved": "Erledigt", "Resolve": "Erledigen", "Reopen": "Wieder öffnen", "Delete": "Löschen", "Delete?": "Löschen?", "Close": "Schließen", "Stop": "Stoppen", "Try again": "Erneut versuchen", "{agent} is working…": "{agent} arbeitet…", "Waiting for {agent}…": "Wartet auf {agent}…", "{agent} couldn't finish: {error}": "{agent} wurde nicht fertig: {error}", "No comments yet": "Noch keine Kommentare", "No resolved comments": "Keine erledigten Kommentare", "Comment on the page": "Die ganze Seite kommentieren", "You": "Du", "The whole page": "Die ganze Seite", "Couldn't post: {error}": "Nicht gesendet: {error}", "1 reply": "1 Antwort", "{n} replies": "{n} Antworten", "magpie can't be reached": "magpie ist nicht erreichbar", "No agent can take it on this computer": "Kein Agent auf diesem Computer kann es übernehmen", "Save “{name}”?": "„{name}“ sichern?", "Save": "Sichern", "Cancel": "Abbrechen", "Reading aloud": "Wird vorgelesen", "Listening": "Hört zu", "Let “{name}” take dictation?": "„{name}“ Diktieren erlauben?", "It gets the words you say, never the sound.": "Die Seite bekommt nur deine Wörter, nie den Ton.", "Allow": "Erlauben", "Don't allow": "Nicht erlauben", "Ask": "Fragen", "Permissions": "Berechtigungen", "Dictation": "Diktieren" }
  };
  Object.keys(speechWords).forEach(function (lang) { Object.assign(WORDS[lang], speechWords[lang]); });
  var TAGS = { en: "en", zh: "zh-CN", "zh-TW": "zh-TW", ja: "ja-JP", de: "de-DE" };
  function sysLang(s) {
    s = (s || "").toLowerCase();
    if (/^zh-(tw|hk|mo|hant)\b/.test(s)) return "zh-TW";
    return s.indexOf("zh") === 0 ? "zh" : s.indexOf("ja") === 0 ? "ja" : s.indexOf("de") === 0 ? "de" : "en";
  }
  var lang = C.lang && C.lang !== "system" && TAGS[C.lang] ? C.lang : sysLang(navigator.language);
  document.documentElement.lang = TAGS[lang];
  function t(s, vars) {
    var w = (WORDS[lang] && WORDS[lang][s]) || s;
    return vars ? w.replace(/\{(\w+)\}/g, function (m, k) { return k in vars ? String(vars[k]) : m; }) : w;
  }

  function el(tag, cls, children) {
    var node = document.createElement(tag);
    if (cls) node.className = cls;
    (children || []).forEach(function (child) { node.append(child); });
    return node;
  }
  function button(word, cls) {
    var node = el("button", cls, [word]);
    node.type = "button";
    return node;
  }
  function icon(name, label) {
    var node = button("↓");
    node.setAttribute("aria-label", label);
    node.title = label;
    return node;
  }
  var bar = el("div", "bar", [el("span", "title", [C.title])]);
  ui.appendChild(bar);
  var installEvt = null, installBtn = null, installAsk = null;
  var wantInstall = location.hash === "#install";
  if (wantInstall) history.replaceState(null, "", location.pathname + location.search);
  var standalone = matchMedia("(display-mode: standalone)").matches || navigator.standalone === true;
  if (!C.pinned && C.app) {
    if (navigator.serviceWorker) navigator.serviceWorker.register(C.app + "/app-sw.js", { scope: C.app.replace(/_api$/, "") }).catch(function () {});
    addEventListener("beforeinstallprompt", function (e) {
      e.preventDefault();
      installEvt = e;
      if (!installBtn && !standalone) {
        installBtn = icon("install", t("Install as app"), " ");
        installBtn.addEventListener("click", install);
        bar.appendChild(installBtn);
      }
      if (wantInstall) { wantInstall = false; askInstall(); }
      else if (installAsk && !installAsk.offered) { installAsk.done(); askInstall(); }
    });
    addEventListener("appinstalled", function () {
      installEvt = null;
      if (installBtn) { installBtn.remove(); installBtn = null; }
      if (installAsk) installAsk.done();
    });
    // no offer by now: the browser can't, or it's installed already
    if (wantInstall && !standalone) setTimeout(function () { if (wantInstall) { wantInstall = false; askInstall(); } }, 2000);
  }
  function install() {
    var e = installEvt;
    if (!e) return;
    // an offer is asked once; the browser makes another if it can
    installEvt = null;
    if (installBtn) { installBtn.remove(); installBtn = null; }
    e.prompt();
  }
  // asked from Library: the browser's own question needs a click in the
  // page, so this one comes first; with no offer, how to do it here
  function askInstall() {
    if (installAsk) return;
    var node = el("div", "pop save");
    node.setAttribute("role", "alertdialog");
    var q = el("div", "ask"), acts = el("div", "acts");
    q.id = "install-q";
    node.setAttribute("aria-labelledby", "install-q");
    node.appendChild(q);
    var done = function () {
      if (installAsk !== mine) return;
      installAsk = null;
      node.classList.remove("in");
      setTimeout(function () { node.remove(); }, 120);
    };
    var mine = { done: done, offered: !!installEvt };
    if (installEvt) {
      q.textContent = t("Install “{name}”?", { name: C.title });
      node.appendChild(el("div", "size", [t("It opens in its own window, always at its newest version.")]));
      var no = button(t("Cancel")), yes = button(t("Install"), "primary");
      no.addEventListener("click", done);
      yes.addEventListener("click", function () { done(); install(); });
      acts.appendChild(no);
      acts.appendChild(yes);
    } else {
      var safari = /Safari\//.test(navigator.userAgent) && !/Chrom|Edg\/|Firefox|FxiOS|CriOS/.test(navigator.userAgent);
      q.textContent = safari ? t("In Safari, choose File › Add to Dock.") : window.chrome ? t("Use the app button in the address bar.") : t("This browser can't install apps. Open the page in Chrome, Edge or Safari.");
      var ok = button(t("OK"), "primary");
      ok.addEventListener("click", done);
      acts.appendChild(ok);
    }
    node.appendChild(acts);
    installAsk = mine;
    ui.appendChild(node);
    node.getBoundingClientRect();
    node.classList.add("in");
  }


  // -- reading aloud ----------------------------------------------------
  // the page's tts: each line's audio is asked for here, with the shell's
  // token, and handed to the page to play; while it reads, a Stop sits
  // at the bottom, and Escape stops it too
  var readingBar = null;
  function readLine(d) {
    var answer = function (a) { a.type = "tts-audio"; a.req = d.req; toPage(a); };
    if (typeof d.text !== "string" || typeof d.voice !== "string") return answer({ error: "upstream_error" });
    fetch(C.api + "/tts", { method: "POST", body: JSON.stringify({ t: C.token, text: d.text, voice: d.voice, version: C.pinned ? C.version : 0 }), headers: { "Content-Type": "text/plain" }, cache: "no-store" })
      .then(function (r) {
        if (r.ok) return r.blob().then(function (b) { answer({ blob: b }); });
        var after = parseFloat(r.headers.get("Retry-After") || "");
        return r.json().catch(function () { return {}; }).then(function (j) {
          var e = (j && j.error) || {};
          var a = { error: e.code || "upstream_error", message: e.message || "" };
          if (isFinite(after) && after > 0) a.retryAfterMs = after * 1000;
          answer(a);
        });
      }, function () { answer({ error: "unavailable", message: t("magpie can't be reached") }); });
  }
  function drawReading(state) {
    var on = state === "starting" || state === "speaking" || state === "paused";
    if (on && !readingBar) {
      var stop = button(t("Stop"));
      stop.addEventListener("click", function () { toPage({ type: "tts-stop" }); });
      readingBar = el("div", "reading", [el("span", "dot"), el("span", "what", [t("Reading aloud")]), stop]);
      readingBar.setAttribute("role", "status");
      ui.appendChild(readingBar);
      readingBar.getBoundingClientRect();
      readingBar.classList.add("in");
    } else if (!on && readingBar) {
      var gone = readingBar;
      readingBar = null;
      gone.classList.remove("in");
      setTimeout(function () { gone.remove(); }, 120);
    }
    if (readingBar) readingBar.classList.toggle("paused", state === "paused");
  }

  // -- dictation --------------------------------------------------------
  // the viewer's speech as text for the page. Asked once for each
  // artifact (kept here, at magpie's origin, until the viewer changes it
  // in Permissions), the microphone is opened here, never in the page;
  // while it is open, Listening and a Stop sit at the bottom. The
  // recording is cut at each pause into phrases, each sent to magpie with
  // the shell's token, and the page gets only their words: a guess while
  // a phrase goes on, the settled text once it ends.
  var GRANT = "magpie.artifact." + C.id + ".dictation";
  var DMAX = 60 * 60 * 1000, PHRASE_MAX = 30000, QUIET = 800, GUESS_EVERY = 2500;
  var dict = null, dAsk = null, listenBar = null;
  function grantOf() {
    try { return localStorage.getItem(GRANT) || "prompt"; } catch (e) { return "prompt"; }
  }
  function setGrant(g) {
    try { if (g === "prompt") localStorage.removeItem(GRANT); else localStorage.setItem(GRANT, g); } catch (e) {}
    toPage({ type: "grants", grants: { dictation: grantOf() } });
  }
  // the question: "granted", "denied", or "dismissed" when closed unanswered
  function askDictation() {
    if (dAsk) return dAsk.p;
    var node = el("div", "pop save");
    node.setAttribute("role", "alertdialog");
    var q = el("div", "ask", [t("Let “{name}” take dictation?", { name: C.title || "" })]);
    q.id = "dict-q";
    node.setAttribute("aria-labelledby", "dict-q");
    var no = button(t("Don't allow")), yes = button(t("Allow"), "primary");
    node.appendChild(q);
    node.appendChild(el("div", "size", [t("It gets the words you say, never the sound.")]));
    node.appendChild(el("div", "acts", [no, yes]));
    yes.disabled = no.disabled = true;
    var arm = setTimeout(function () { yes.disabled = no.disabled = false; }, 400);
    var timer = setTimeout(function () { mine.done("dismissed"); }, 60000);
    var mine = { node: node };
    mine.p = new Promise(function (res) {
      mine.done = function (a) {
        if (dAsk !== mine) return;
        dAsk = null;
        clearTimeout(timer);
        clearTimeout(arm);
        node.classList.remove("in");
        setTimeout(function () { node.remove(); }, 120);
        if (a !== "dismissed") setGrant(a);
        res(a);
      };
    });
    dAsk = mine;
    no.addEventListener("click", function () { mine.done("denied"); });
    yes.addEventListener("click", function () { mine.done("granted"); });
    ui.appendChild(node);
    node.getBoundingClientRect();
    node.classList.add("in");
    return mine.p;
  }
  function dState(st, reason, message) {
    var m = { type: "dict-state", state: st };
    if (reason) m.reason = reason;
    if (message) m.message = message;
    toPage(m);
    drawListening(st);
  }
  function recType() {
    var c = ["audio/webm;codecs=opus", "audio/webm", "audio/ogg;codecs=opus", "audio/mp4"];
    for (var i = 0; i < c.length; i++) if (MediaRecorder.isTypeSupported && MediaRecorder.isTypeSupported(c[i])) return c[i];
    return "";
  }
  // a piece of recording to magpie: {text} or {error, message}
  function hear(s, blob) {
    var h = { "Content-Type": (blob.type || s.mime || "audio/webm").split(";")[0], "X-Magpie-Token": C.token, "X-Magpie-Version": String(C.pinned ? C.version : 0) };
    if (s.lang) h["X-Magpie-Language"] = s.lang;
    return fetch(C.api + "/dictation", { method: "POST", body: blob, headers: h, cache: "no-store" }).then(function (r) {
      return r.json().catch(function () { return {}; }).then(function (j) {
        if (r.ok && j && typeof j.text === "string") return { text: j.text.trim() };
        var e = (j && j.error) || {};
        var code = r.status === 429 ? "rate_limited" : { not_granted: 1, unavailable: 1, rate_limited: 1 }[e.code] ? e.code : "upstream_error";
        return { error: code, message: typeof e.message === "string" ? e.message : "" };
      });
    }, function () { return { error: "upstream_error", message: t("magpie can't be reached") }; });
  }
  function phrase(s) {
    var rec = new MediaRecorder(s.stream, s.mime ? { mimeType: s.mime } : undefined);
    var p = { rec: rec, chunks: [], at: Date.now(), voiced: !s.an, guessing: false, guessAt: 0 };
    rec.ondataavailable = function (e) { if (e.data && e.data.size) p.chunks.push(e.data); };
    rec.onstop = function () { if (p.stopped) p.stopped(); };
    rec.start(500);
    s.phrase = p;
  }
  // a phrase ends: the next starts at once (unless it was the last), and
  // its words go to the page in the order the phrases were said
  function cut(s, last) {
    var p = s.phrase;
    if (!p || p.cut) return Promise.resolve();
    p.cut = true;
    if (!last) phrase(s);
    return new Promise(function (res) {
      p.stopped = res;
      try { p.rec.stop(); } catch (e) { res(); }
    }).then(function () {
      if (!p.voiced || !p.chunks.length) return;
      var heard = hear(s, new Blob(p.chunks, { type: p.chunks[0].type || s.mime }));
      s.chain = s.chain.then(function () {
        return heard.then(function (a) {
          if (dict !== s) return;
          if (a.error) return endDict(s, a.error, a.message);
          toPage({ type: "dict-final", text: a.text });
        });
      });
      return s.chain;
    });
  }
  function guess(s, p) {
    p.guessing = true;
    p.guessAt = Date.now();
    hear(s, new Blob(p.chunks, { type: p.chunks[0].type || s.mime })).then(function (a) {
      p.guessing = false;
      if (dict === s && s.phrase === p && !p.cut && !a.error && a.text) toPage({ type: "dict-partial", text: a.text });
    });
  }
  var levels = null;
  function tick(s) {
    var now = Date.now(), p = s.phrase;
    if (!p || s.ending) return;
    if (now - s.began >= DMAX) return stopDict(s, "time_limit");
    if (s.an && s.ctx.state === "running") {
      if (!levels || levels.length !== s.an.fftSize) levels = new Float32Array(s.an.fftSize);
      s.an.getFloatTimeDomainData(levels);
      var sum = 0;
      for (var i = 0; i < levels.length; i++) sum += levels[i] * levels[i];
      var rms = Math.sqrt(sum / levels.length);
      // a voice stands out of the room's own level, which follows the quiet
      if (rms > Math.max(0.012, s.floor * 2.5)) { p.voiced = true; s.voiceAt = now; }
      else s.floor = s.floor ? s.floor * 0.95 + rms * 0.05 : rms;
    } else p.voiced = true;
    if (p.voiced && s.an && s.ctx.state === "running" && now - s.voiceAt >= QUIET && now - p.at >= 1000 || now - p.at >= PHRASE_MAX || !p.voiced && now - p.at >= 10000) {
      cut(s);
      return;
    }
    if (p.voiced && !p.guessing && p.chunks.length && now - p.at >= 1200 && now - p.guessAt >= GUESS_EVERY) guess(s, p);
  }
  function startDict(d) {
    if (dict) { if (!dict.ending && dict.stream) dState("listening"); return; }
    var lang = typeof d.language === "string" && /^[a-z]{2}(-[A-Za-z]{2})?$/.test(d.language) ? d.language : "";
    var s = { lang: lang, chain: Promise.resolve(), began: Date.now(), floor: 0, voiceAt: 0 };
    dict = s;
    dState("starting");
    if (!(navigator.mediaDevices && navigator.mediaDevices.getUserMedia) || typeof MediaRecorder !== "function") return endDict(s, "unavailable", "this browser can't record");
    var g = grantOf();
    (g === "prompt" ? askDictation() : Promise.resolve(g)).then(function (a) {
      if (dict !== s) return;
      if (a === "denied") return endDict(s, "not_granted", "the viewer doesn't let this artifact take dictation");
      if (a !== "granted") return endDict(s, "dismissed", "the viewer closed the question");
      return navigator.mediaDevices.getUserMedia({ audio: { echoCancellation: true, noiseSuppression: true } }).then(function (stream) {
        if (dict !== s) { stream.getTracks().forEach(function (k) { k.stop(); }); return; }
        s.stream = stream;
        s.mime = recType();
        var AC = window.AudioContext || window.webkitAudioContext;
        if (AC) {
          try {
            s.ctx = new AC();
            s.an = s.ctx.createAnalyser();
            s.an.fftSize = 1024;
            s.ctx.createMediaStreamSource(stream).connect(s.an);
            if (s.ctx.resume) s.ctx.resume().catch(function () {});
          } catch (e) { s.an = null; }
        }
        try { phrase(s); } catch (e) { return endDict(s, "upstream_error", "the microphone couldn't be recorded"); }
        stream.getTracks().forEach(function (k) { k.onended = function () { stopDict(s, "upstream_error"); }; });
        s.timer = setInterval(function () { tick(s); }, 100);
        dState("listening");
      }, function (e) {
        endDict(s, e && (e.name === "NotAllowedError" || e.name === "SecurityError") ? "not_granted" : "upstream_error", e && e.message || "");
      });
    });
  }
  // stop: the last phrase's words still go to the page, then idle
  function stopDict(s, reason) {
    if (!s || dict !== s || s.ending) return;
    s.ending = reason;
    if (!s.stream) return endDict(s, reason);
    clearInterval(s.timer);
    dState("finishing");
    cut(s, true).then(function () { return s.chain; }).then(function () { endDict(s, reason); });
  }
  function endDict(s, reason, message) {
    if (dict !== s) return;
    dict = null;
    clearInterval(s.timer);
    if (dAsk) dAsk.done("dismissed");
    if (s.phrase && !s.phrase.cut) try { s.phrase.rec.stop(); } catch (e) {}
    if (s.stream) s.stream.getTracks().forEach(function (k) { k.onended = null; k.stop(); });
    if (s.ctx && s.ctx.close) s.ctx.close().catch(function () {});
    dState("idle", reason, message);
  }
  document.addEventListener("visibilitychange", function () {
    if (document.visibilityState === "hidden" && dict) stopDict(dict, "hidden");
  });
  function drawListening(state) {
    var on = state === "listening" || state === "finishing";
    if (on && !listenBar) {
      var stop = button(t("Stop"));
      stop.addEventListener("click", function () { stopDict(dict, "viewer_stopped"); });
      listenBar = el("div", "reading listening", [el("span", "dot"), el("span", "what", [t("Listening")]), stop]);
      listenBar.setAttribute("role", "status");
      ui.appendChild(listenBar);
      listenBar.getBoundingClientRect();
      listenBar.classList.add("in");
    } else if (!on && listenBar) {
      var gone = listenBar;
      listenBar = null;
      gone.classList.remove("in");
      setTimeout(function () { gone.remove(); }, 120);
    }
    if (listenBar) listenBar.classList.toggle("paused", state === "finishing");
  }

  // the page's Permissions: what the viewer decided for this artifact,
  // and where they change it
  var perms = null;
  function openPerms(req, serves) {
    var answer = function () { toPage({ type: "perms-closed", req: req }); };
    if (perms) return answer();
    var node = el("div", "pop save perms");
    node.setAttribute("role", "dialog");
    var h = el("div", "ask", [t("Permissions")]);
    h.id = "perms-h";
    node.setAttribute("aria-labelledby", "perms-h");
    node.appendChild(h);
    var seg = el("div", "seg");
    [["prompt", t("Ask")], ["granted", t("Allow")], ["denied", t("Don't allow")]].forEach(function (o) {
      var b = el("button", grantOf() === o[0] ? "on" : "", [o[1]]);
      b.type = "button";
      b.setAttribute("aria-pressed", String(grantOf() === o[0]));
      b.addEventListener("click", function () {
        setGrant(o[0]);
        Array.prototype.forEach.call(seg.children, function (x) { x.className = x === b ? "on" : ""; x.setAttribute("aria-pressed", String(x === b)); });
      });
      seg.appendChild(b);
    });
    if (!serves || serves.dictation) node.appendChild(el("div", "perm", [el("span", "", [t("Dictation")]), seg]));
    permissionRows.forEach(function (row) { var item = row(node, serves); if (item) node.appendChild(item); });
    var close = button(t("Close"));
    node.appendChild(el("div", "acts", [close]));
    perms = {
      done: function () {
        if (!perms) return;
        perms = null;
        node.classList.remove("in");
        setTimeout(function () { node.remove(); }, 120);
        answer();
      }
    };
    close.addEventListener("click", perms.done);
    ui.appendChild(node);
    node.getBoundingClientRect();
    node.classList.add("in");
    close.focus();
  }


  var MSG = "artifact-shell", handlers = {}, loadHandlers = [], grantReaders = {}, permissionRows = [];
  function currentGrants() {
    var grants = { dictation: grantOf() };
    Object.keys(grantReaders).forEach(function (name) { grants[name] = grantReaders[name](); });
    return grants;
  }
  function toPage(message) {
    message.magpie = MSG;
    frame.contentWindow.postMessage(message, "*");
  }
  var bridge = {
    toPage: toPage,
    on: function (type, handler) { handlers[type] = handler; },
    onLoad: function (handler) { loadHandlers.push(handler); },
    grants: currentGrants,
    permission: function (name, read, row) { grantReaders[name] = read; if (row) permissionRows.push(row); }
  };
  window.addEventListener("message", function (event) {
    var data = event.data;
    if (event.source !== frame.contentWindow || !data || data.magpie !== MSG) return;
    if (data.type === "hello") {
      toPage({ type: "hi", grants: currentGrants() });
    } else if (handlers[data.type]) handlers[data.type](data);
  });
  frame.addEventListener("load", function () {
    drawReading("idle");
    if (dict) endDict(dict, "hidden");
    if (perms) perms.done();
    loadHandlers.forEach(function (handler) { handler(); });
  });
  bridge.on("tts-line", readLine);
  bridge.on("tts-state", function (data) { drawReading(data.state); });
  bridge.on("dict-start", startDict);
  bridge.on("dict-stop", function (data) { if (dict) stopDict(dict, data.viewer ? "viewer_stopped" : "stopped"); });
  bridge.on("dict-ask", function (data) {
    (grantOf() === "prompt" && !dict ? askDictation() : Promise.resolve()).then(function () {
      toPage({ type: "grants", req: data.req, grants: { dictation: grantOf() } });
    });
  });
  bridge.on("perms", function (data) { openPerms(data.req, data.serves); });
  function escapeSpeech() {
    if (installAsk) installAsk.done();
    else if (dAsk) dAsk.done("dismissed");
    else if (perms) perms.done();
    else if (listenBar) stopDict(dict, "viewer_stopped");
    else if (readingBar) toPage({ type: "tts-stop" });
  }
  bridge.on("escape", escapeSpeech);
  if (typeof setupArtifactFiles === "function") setupArtifactFiles(C, bridge);

  document.addEventListener("keydown", function (e) {
    if (e.key === "Escape" && !e.defaultPrevented) escapeSpeech();
  });
})

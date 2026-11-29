(() => {
  "use strict";

  const LOCAL_ENGINE = "http://127.0.0.1:7335";
  const EXAMPLES = [
    "What breaks when a small team adopts microservices?",
    "When does semantic search perform worse than keyword search?",
    "Why can better video reconstruction lead to worse generation?",
  ];
  const WEB_MODES = [
    ["auto", "When needed"],
    ["always", "Always"],
    ["never", "Never"],
  ];
  const SMALL_WORDS = new Set(
    "the and for are but not you all any can had her was one our out has have how its may now than that this with what when why who will does did from into over they them their there then also about which while where would could should been being were your".split(" "),
  );

  const state = {
    base: "",
    status: null,
    turns: [],
    web: readSetting("seek-web", "auto"),
    depth: readSetting("seek-depth", "key"),
    controller: null,
    peekTimer: 0,
    peekController: null,
  };

  const $ = (id) => document.getElementById(id);

  // h builds DOM nodes. Every string becomes a text node, so nothing that
  // came from a web page or a model is ever parsed as HTML.
  function h(tag, attrs, ...children) {
    const node = document.createElement(tag);
    for (const [key, value] of Object.entries(attrs || {})) {
      if (value === false || value == null) continue;
      if (key === "class") node.className = value;
      else if (key.startsWith("on")) node.addEventListener(key.slice(2), value);
      else if (value === true) node.setAttribute(key, "");
      else node.setAttribute(key, value);
    }
    for (const child of children.flat()) {
      if (child == null || child === false) continue;
      node.append(child.nodeType ? child : document.createTextNode(String(child)));
    }
    return node;
  }

  function safeURL(value) {
    return typeof value === "string" && /^https?:\/\//i.test(value) ? value : null;
  }

  function link(text, url, className) {
    const href = safeURL(url);
    if (!href) return document.createTextNode(text);
    return h("a", { href, class: className || "muted", rel: "noreferrer", target: "_blank" }, text);
  }

  function count(n, one, many) {
    return n.toLocaleString() + " " + (n === 1 ? one : many);
  }

  function readSetting(key, fallback) {
    try {
      return localStorage.getItem(key) || fallback;
    } catch {
      return fallback;
    }
  }

  function writeSetting(key, value) {
    try {
      localStorage.setItem(key, value);
    } catch {
      /* private mode: the setting lasts for this page only */
    }
  }

  function recentQuestions() {
    try {
      const saved = JSON.parse(readSetting("seek-recent", "[]"));
      return Array.isArray(saved) ? saved.filter((item) => typeof item === "string").slice(0, 5) : [];
    } catch {
      return [];
    }
  }

  function rememberQuestion(question) {
    const next = [question, ...recentQuestions().filter((item) => item !== question)].slice(0, 5);
    writeSetting("seek-recent", JSON.stringify(next));
  }

  // toggle wires a disclosure button to a panel and keeps its label honest.
  function toggle(panel, showLabel, hideLabel) {
    const button = h("button", { class: "link-button", type: "button", "aria-expanded": String(!panel.hidden) }, panel.hidden ? showLabel : hideLabel);
    button.addEventListener("click", () => {
      panel.hidden = !panel.hidden;
      button.textContent = panel.hidden ? showLabel : hideLabel;
      button.setAttribute("aria-expanded", String(!panel.hidden));
    });
    return button;
  }

  // ---- engine connection ----

  async function probe(base) {
    const controller = new AbortController();
    const timer = setTimeout(() => controller.abort(), 1500);
    try {
      const response = await fetch(base + "/api/status", { signal: controller.signal });
      const type = response.headers.get("content-type") || "";
      if (!response.ok || !type.includes("json")) return null;
      return await response.json();
    } catch {
      return null;
    } finally {
      clearTimeout(timer);
    }
  }

  async function connect() {
    const candidates = [];
    if (location.protocol.startsWith("http")) candidates.push("");
    const local = ["localhost", "127.0.0.1", "[::1]"].includes(location.hostname);
    if (!local) candidates.push(LOCAL_ENGINE);
    for (const base of candidates) {
      const status = await probe(base);
      if (status && status.corpus) {
        state.base = base;
        state.status = status;
        return true;
      }
    }
    return false;
  }

  async function refreshStatus() {
    const status = await probe(state.base);
    if (status) state.status = status;
    renderFooter();
  }

  // streamLines posts JSON and calls onEvent for each NDJSON line.
  async function streamLines(path, body, signal, onEvent) {
    const response = await fetch(state.base + path, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
      signal,
    });
    if (!response.ok) {
      let message = "The engine returned HTTP " + response.status + ".";
      try {
        message = (await response.json()).error || message;
      } catch {
        /* keep the status message */
      }
      throw new Error(message);
    }
    const reader = response.body.getReader();
    const decoder = new TextDecoder();
    let buffered = "";
    for (;;) {
      const { value, done } = await reader.read();
      if (done) break;
      buffered += decoder.decode(value, { stream: true });
      let newline;
      while ((newline = buffered.indexOf("\n")) >= 0) {
        const line = buffered.slice(0, newline).trim();
        buffered = buffered.slice(newline + 1);
        if (line) onEvent(JSON.parse(line));
      }
    }
    if (buffered.trim()) onEvent(JSON.parse(buffered));
  }

  // ---- views ----

  function show(view) {
    $("view-home").hidden = view !== "home";
    $("view-answer").hidden = view !== "answer";
    $("view-library").hidden = view !== "library";
    const libraryLink = $("nav-library");
    if (view === "library") libraryLink.setAttribute("aria-current", "page");
    else libraryLink.removeAttribute("aria-current");
    document.title = view === "answer" && state.turns.length ? state.turns[0].question : "seek";
    if (view === "home") renderChips();
    window.scrollTo(0, 0);
  }

  function route() {
    const hash = location.hash || "#/";
    if (state.status && (hash.startsWith("#/library") || hash.startsWith("#/corpus"))) {
      show("library");
      loadLibrary();
      return;
    }
    if (state.status && hash.startsWith("#/ask")) {
      const question = new URLSearchParams(hash.split("?")[1] || "").get("q");
      if (question) {
        if (!state.turns.length || state.turns[0].question !== question) startThread(question);
        show("answer");
        return;
      }
    }
    show("home");
  }

  function goAsk(question) {
    const target = "#/ask?q=" + encodeURIComponent(question);
    if (location.hash === target) startThread(question);
    else location.hash = target;
  }

  function webModeControl(name) {
    const fieldset = h("fieldset", { class: "web-mode" }, h("legend", {}, "Read the web while answering"));
    for (const [value, label] of WEB_MODES) {
      const input = h("input", { type: "radio", name, value });
      input.checked = state.web === value;
      input.addEventListener("change", () => {
        state.web = value;
        writeSetting("seek-web", value);
        document.querySelectorAll('.web-mode input[value="' + value + '"]').forEach((other) => {
          other.checked = true;
        });
      });
      fieldset.append(h("label", {}, input, label));
    }
    return fieldset;
  }

  function renderChips() {
    const recent = recentQuestions();
    const questions = recent.length ? recent : EXAMPLES;
    $("examples").replaceChildren(...questions.map((question) => h("button", { class: "chip", type: "button", onclick: () => goAsk(question) }, question)));
    showEmptyLibraryNote();
  }

  // A new install has nothing to search. Say what asking will do about it.
  function showEmptyLibraryNote() {
    const empty = state.status && state.status.corpus && state.status.corpus.passages === 0;
    if (!empty || $("ask-input").value.trim()) return;
    $("matches").replaceChildren(h("p", { class: "matches-note" }, "Your library is empty. Ask anything and seek will read the web for it, then keep what it read."));
  }

  // ---- passages: credit line, highlighted snippets ----

  const ROLES = { comment: "comment on", answer: "answer to", question: "asking" };

  // credit names the person first, then where they said it.
  function credit(author, passageKind, docKind, title, url, domain, published, license) {
    const line = h("span", {});
    if (author) {
      line.append(h("span", { class: "who" }, author), docKind === "thread" ? ", " + (ROLES[passageKind] || ROLES.comment) + " " : ", ");
    }
    line.append(link(title || url || "source", url));
    const tail = [domain, (published || "").slice(0, 4), license].filter(Boolean);
    if (tail.length) line.append(", " + tail.join(", "));
    return line;
  }

  function contentWords(question) {
    const seen = new Set();
    for (const raw of question.toLowerCase().split(/[^\p{L}\p{N}]+/u)) {
      if (raw.length < 3 || SMALL_WORDS.has(raw)) continue;
      const stem = raw.replace(/(ies|es|s|ing|ed)$/, "");
      seen.add(stem.length >= 3 ? stem : raw);
    }
    return [...seen];
  }

  function wordPattern(words) {
    if (!words.length) return null;
    const escaped = words.map((word) => word.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"));
    return new RegExp("(?<![\\p{L}\\p{N}])(?:" + escaped.join("|") + ")[\\p{L}\\p{N}]*", "giu");
  }

  // snippetNodes cuts a window around the first matching word and marks every
  // match in it. The cut is shown with ellipses, so it is never passed off as
  // the whole passage.
  function snippetNodes(text, words) {
    const flat = text.replace(/\s+/g, " ").trim();
    const pattern = wordPattern(words);
    let start = 0;
    if (pattern) {
      const first = pattern.exec(flat);
      pattern.lastIndex = 0;
      if (first && first.index > 140) {
        const space = flat.lastIndexOf(" ", first.index - 90);
        start = space > 0 ? space + 1 : 0;
      }
    }
    const size = 320;
    let end = Math.min(flat.length, start + size);
    if (end < flat.length) {
      const space = flat.lastIndexOf(" ", end);
      if (space > start) end = space;
    }
    const piece = flat.slice(start, end);
    const nodes = [];
    if (start > 0) nodes.push("… ");
    let last = 0;
    if (pattern) {
      for (const match of piece.matchAll(pattern)) {
        if (match.index > last) nodes.push(piece.slice(last, match.index));
        nodes.push(h("mark", {}, match[0]));
        last = match.index + match[0].length;
      }
    }
    nodes.push(piece.slice(last));
    if (end < flat.length) nodes.push(" …");
    return nodes;
  }

  function passageRow(passage, words) {
    return h(
      "li",
      { class: "voice" },
      h("p", { class: "snippet-text" }, snippetNodes(passage.text, words)),
      h("p", { class: "credit" }, credit(passage.author, passage.kind, passage.doc_kind, passage.title, passage.permalink || passage.url, passage.domain, passage.published)),
    );
  }

  function passageList(passages, words) {
    return h("ol", { class: "voices compact" }, passages.map((passage) => passageRow(passage, words)));
  }

  // ---- as-you-type lookup in the library ----

  function clearMatches() {
    clearTimeout(state.peekTimer);
    if (state.peekController) state.peekController.abort();
    $("matches").replaceChildren();
  }

  function schedulePeek() {
    const question = $("ask-input").value.trim();
    $("examples").hidden = question.length > 0;
    clearTimeout(state.peekTimer);
    if (question.length < 3 || !contentWords(question).length) {
      clearMatches();
      showEmptyLibraryNote();
      return;
    }
    state.peekTimer = setTimeout(() => peek(question), 160);
  }

  async function peek(question) {
    if (state.peekController) state.peekController.abort();
    const controller = new AbortController();
    state.peekController = controller;
    let result;
    try {
      const response = await fetch(state.base + "/api/search?fast=1&q=" + encodeURIComponent(question), { signal: controller.signal });
      if (!response.ok) return;
      result = await response.json();
    } catch {
      return;
    }
    if (controller.signal.aborted || $("ask-input").value.trim() !== question) return;

    const passages = result.passages || [];
    if (passages.length) {
      $("matches").replaceChildren(passageList(passages, contentWords(question)));
      return;
    }
    const note =
      state.web === "never"
        ? "Nothing in your library mentions this, and reading the web is set to never."
        : "Nothing in your library mentions this yet. Asking will read the web.";
    $("matches").replaceChildren(h("p", { class: "matches-note" }, note));
  }

  // ---- asking ----

  function startThread(question) {
    if (state.controller) state.controller.abort();
    clearMatches();
    $("ask-input").value = "";
    $("examples").hidden = false;
    state.turns = [];
    $("thread").replaceChildren();
    $("follow").hidden = true;
    rememberQuestion(question);
    ask(question);
  }

  async function ask(question, options) {
    const web = (options && options.web) || state.web;
    const history = state.turns.map((turn) => ({ question: turn.question }));
    const stage = h("p", { class: "stage", role: "status" }, "Asking the engine");
    const body = h("div", {});
    const section = h("section", { class: "turn" }, h("h1", {}, question), stage, body);
    const turn = { question, section, body };

    if (options && options.replace) {
      const index = state.turns.indexOf(options.replace);
      options.replace.section.replaceWith(section);
      state.turns[index] = turn;
      history.length = index;
    } else {
      state.turns.push(turn);
      $("thread").append(section);
    }
    if (state.turns.length > 1) section.scrollIntoView({ block: "start" });

    const words = contentWords(question);
    const controller = new AbortController();
    state.controller = controller;
    let finished = false;
    try {
      await streamLines("/api/ask", { question, history, web }, controller.signal, (event) => {
        if (event.type === "stage") {
          stage.textContent = event.message;
          // The passages arrive before the answer does. Show them, so there
          // is something to read while the model picks sentences.
          if (event.passages) body.replaceChildren(passageList(event.passages, words));
        }
        if (event.type === "result") {
          finished = true;
          stage.remove();
          body.replaceChildren();
          renderResult(turn, event.result);
        }
        if (event.type === "error") {
          finished = true;
          stage.remove();
          body.replaceChildren();
          renderFailure(turn, event.message, event.result);
        }
      });
      if (!finished) throw new Error("The engine closed the connection before answering.");
    } catch (error) {
      if (controller.signal.aborted) return;
      stage.remove();
      body.replaceChildren();
      renderFailure(turn, error.message || String(error), null);
    } finally {
      if (state.controller === controller) state.controller = null;
    }
    $("follow").hidden = false;
    refreshStatus();
  }

  function renderFailure(turn, message, result) {
    const retry = h("button", { class: "btn btn-secondary", type: "button", onclick: () => ask(turn.question, { replace: turn }) }, "Try again");
    turn.body.append(h("ol", { class: "voices" }, h("li", { class: "voice aside error", role: "alert" }, h("span", {}, message), retry)));
    if (result && result.passages && result.passages.length) {
      turn.body.append(considered(result.passages, contentWords(turn.question), true));
    }
  }

  function renderResult(turn, result) {
    const answer = result.answer || { blocks: [], sources: [], check: {} };
    const quotes = (answer.blocks || []).filter((block) => block.type === "quote");

    if (answer.gist) turn.body.append(h("p", { class: "gist" }, answer.gist));
    if (!result.sample) {
      const line = h("p", { class: "receipt" }, h("span", {}, receipt(result, quotes)));
      if (compactAllowed(answer) && quotes.some(hasContext)) line.append(depthToggle());
      turn.body.append(line);
      const semantic = result.retrieval && result.retrieval.semantic_error;
      if (semantic) turn.body.append(h("p", { class: "receipt" }, "Semantic search was skipped, so only keyword matches were used. " + semantic));
    }

    // One row per voice. A linking line belongs to the quote it introduces.
    const rows = h("ol", { class: "voices", "data-depth": result.sample || !compactAllowed(answer) ? "excerpts" : state.depth });
    let leadIn = null;
    for (const block of answer.blocks || []) {
      if (block.type !== "quote") {
        leadIn = block.text;
        continue;
      }
      rows.append(quoteRow(block, answer, result, leadIn));
      leadIn = null;
    }
    if (answer.gap) {
      const row = h("li", { class: "voice aside" }, h("span", {}, h("strong", {}, "Not covered. "), answer.gap));
      if (!result.sample && !(result.web && result.web.used)) {
        row.append(h("button", { class: "btn btn-secondary", type: "button", onclick: () => ask(turn.question, { replace: turn, web: "always" }) }, "Read the web for this"));
      }
      rows.append(row);
    }
    if (rows.children.length) turn.body.append(rows);

    if (quotes.length) turn.body.append(legend(turn, answer, result));
    else if (!result.sample && result.passages && result.passages.length) {
      turn.body.append(considered(result.passages, contentWords(turn.question), false));
    }
  }

  // receipt states how much was read and how little is shown.
  function receipt(result, quotes) {
    const seconds = (result.timing.total_ms / 1000).toFixed(1);
    const read = ((result.web && result.web.read) || []).filter((doc) => !doc.error).length;
    const passages = (result.passages || []).length;
    const afterWeb = result.web && result.web.used && read ? ", after reading " + count(read, "page or thread", "pages and threads") : "";

    if (!quotes.length) {
      return afterWeb
        ? "Read " + count(read, "page or thread", "pages and threads") + " in " + seconds + " s and found nothing to quote."
        : "Searched your library for " + seconds + " s and found nothing to quote.";
    }
    const voices = new Set(quotes.map((block) => block.author || "source " + block.source));
    const who = quotes.every((block) => block.author) ? count(voices.size, "person", "people") : count(voices.size, "source", "sources");
    const where = afterWeb || " in your library";
    return count(quotes.length, "quote", "quotes") + " from " + who + ". Chosen from " + count(passages, "passage", "passages") + where + ", in " + seconds + " s.";
  }

  // A quote has a key sentence (the one picked as the answer) and usually a
  // sentence or two of the author's own context around it.
  function keyIndexes(block) {
    const marked = block.sentences.map((sentence, index) => (sentence.emphasis ? index : -1)).filter((index) => index >= 0);
    return marked.length ? marked : [0];
  }

  // A quote can fold down to its key sentence unless the check found that
  // the sentence needs the ones around it.
  function hasContext(block) {
    return block.kind !== "code" && !block.needs_context && block.sentences.length > keyIndexes(block).length;
  }

  // Showing a key sentence alone is only offered when a check has looked at
  // whether it can stand alone.
  function compactAllowed(answer) {
    return Boolean(answer.check && answer.check.verified);
  }

  function depthLabel() {
    return state.depth === "key" ? "Show full excerpts" : "Show key sentences only";
  }

  // depthToggle lets the reader choose how much of each quote to read. It
  // applies to every answer on the page.
  function depthToggle() {
    const button = h("button", { class: "link-button depth-toggle", type: "button" }, depthLabel());
    button.addEventListener("click", () => {
      state.depth = state.depth === "key" ? "excerpts" : "key";
      writeSetting("seek-depth", state.depth);
      document.querySelectorAll("#thread .voices[data-depth]").forEach((list) => {
        list.dataset.depth = state.depth;
        list.querySelectorAll(".voice").forEach((row) => {
          row.classList.remove("open");
          const refresh = rowActions.get(row);
          if (refresh) refresh();
        });
      });
      document.querySelectorAll(".depth-toggle").forEach((other) => {
        other.textContent = depthLabel();
      });
    });
    return button;
  }

  // Each quote row has one action, which always offers the next step of
  // reading: the excerpt around a key sentence, then the passage around that.
  const rowActions = new WeakMap();

  function quoteRow(block, answer, result, leadIn) {
    const row = h("li", { class: "voice" });
    if (leadIn) row.append(h("p", { class: "lead-in" }, leadIn));

    const expandable = hasContext(block);
    if (block.kind === "code") {
      row.append(h("pre", {}, block.sentences.map((sentence) => sentence.text).join("\n")));
    } else {
      const keys = new Set(keyIndexes(block));
      const quote = h("blockquote", {});
      const skipped = () => h("span", { class: "elision", title: "Sentences skipped here" }, "[…] ");
      // Spaces and skip markers travel with the context sentence they sit
      // next to, so the key-sentence view leaves no stray gaps behind.
      let previousContext = null;
      let keysShown = 0;
      block.sentences.forEach((sentence, index) => {
        if (keys.has(index)) {
          if (index > 0) (previousContext || quote).append(" ");
          if (previousContext && keysShown) quote.append(h("span", { class: "key-only elision" }, " […] "));
          if (sentence.gap_before) quote.append(h("span", { class: "rest" }, skipped()));
          quote.append(sentence.emphasis ? h("strong", {}, sentence.text) : sentence.text);
          previousContext = null;
          keysShown++;
          return;
        }
        const context = h("span", { class: "rest" });
        if (index > 0) context.append(" ");
        if (sentence.gap_before) context.append(skipped());
        context.append(sentence.text);
        quote.append(context);
        previousContext = context;
      });
      row.append(quote);
    }

    const source = (answer.sources || [])[block.source - 1] || {};
    const line = h(
      "p",
      { class: "credit" },
      credit(block.author, block.kind, source.kind, source.title, block.permalink || source.url, source.domain, source.published, source.license),
    );
    row.append(line);

    const hit = (result.passages || []).find((passage) => passage.id === block.passage_id);
    const panel = hit ? surrounding(hit) : null;
    if (panel) {
      panel.hidden = true;
      row.append(panel);
    }
    if (!expandable && !panel) return row;

    const action = h("button", { class: "link-button", type: "button" });
    const folded = () => expandable && row.parentNode && row.parentNode.dataset.depth === "key" && !row.classList.contains("open");
    const refresh = () => {
      if (folded()) action.textContent = "Show excerpt";
      else if (panel) action.textContent = panel.hidden ? "Show surrounding text" : "Hide surrounding text";
      else action.textContent = "Hide excerpt";
      action.setAttribute("aria-expanded", String(!folded() && (!panel || !panel.hidden)));
    };
    action.addEventListener("click", () => {
      if (folded()) row.classList.add("open");
      else if (panel) panel.hidden = !panel.hidden;
      else row.classList.remove("open");
      refresh();
    });
    rowActions.set(row, refresh);
    line.append(action);
    // The label depends on the list the row sits in, which exists once the
    // row has been attached.
    queueMicrotask(refresh);
    return row;
  }

  function surrounding(hit) {
    const panel = h("dl", { class: "surrounding" });
    if (hit.parent) panel.append(h("dt", {}, "In reply to"), h("dd", {}, hit.parent));
    if (hit.section) panel.append(h("dt", {}, "Section"), h("dd", {}, hit.section));
    panel.append(h("dt", {}, "Full passage"));
    if (hit.before) panel.append(h("dd", {}, hit.before));
    panel.append(h("dd", { class: "passage" }, hit.text));
    if (hit.after) panel.append(h("dd", {}, hit.after));
    return panel;
  }

  function legend(turn, answer, result) {
    const check = answer.check || {};
    const generated = Boolean(answer.gist || answer.gap) || (answer.blocks || []).some((block) => block.type === "connection");
    let first = "Text in quotation marks is copied from its source.";
    if (result.sample) first += " Everything else is seek's own wording.";
    else if (generated) first += " Everything else was written by " + (result.model || "the model") + ".";
    const lines = [first];

    if (!result.sample) {
      if (!check.verified) lines.push("This answer was not checked against its sources.");
      else if (!check.removed && !check.repaired) lines.push("A second model call checked it against the sources and changed nothing.");
      else {
        const changes = [];
        if (check.removed) changes.push("removed " + count(check.removed, "part", "parts"));
        if (check.repaired) changes.push("added a missing qualification to " + count(check.repaired, "quote", "quotes"));
        lines.push("A second model call checked it against the sources and " + changes.join(" and ") + ".");
      }
    }

    const meta = h("div", { class: "meta" }, lines.map((line) => h("p", {}, line)));
    if (result.sample) return meta;

    const actions = h("p", { class: "meta-actions" });
    if (check.notes && check.notes.length) {
      const list = h("ul", {}, check.notes.map((note) => h("li", {}, note)));
      list.hidden = true;
      actions.append(toggle(list, "Show what the check found", "Hide what the check found"));
      meta.append(actions, list);
    } else {
      meta.append(actions);
    }
    const copy = h("button", { class: "link-button", type: "button" }, "Copy as text");
    copy.addEventListener("click", async () => {
      try {
        await navigator.clipboard.writeText(answerText(turn.question, answer));
      } catch {
        return;
      }
      copy.textContent = "Copied";
      setTimeout(() => {
        copy.textContent = "Copy as text";
      }, 1500);
    });
    actions.append(copy);
    // The gap row already offers this when something is missing.
    if (!answer.gap && !(result.web && result.web.used)) {
      actions.append(h("button", { class: "link-button", type: "button", onclick: () => ask(turn.question, { replace: turn, web: "always" }) }, "Read the web for more"));
    }
    if (result.passages && result.passages.length) {
      const list = passageList(result.passages, contentWords(turn.question));
      list.hidden = true;
      const noun = count(result.passages.length, "passage", "passages");
      actions.append(toggle(list, "Show the " + noun + " considered", "Hide the " + noun + " considered"));
      meta.append(list);
    }
    return meta;
  }

  // answerText is the answer as plain text: each quote in quotation marks,
  // followed by who wrote it and where.
  function answerText(question, answer) {
    const parts = [question];
    if (answer.gist) parts.push(answer.gist);
    for (const block of answer.blocks || []) {
      if (block.type !== "quote") {
        parts.push(block.text);
        continue;
      }
      const source = (answer.sources || [])[block.source - 1] || {};
      const text = block.sentences.map((sentence) => (sentence.gap_before ? "[…] " : "") + sentence.text).join(" ");
      const role = source.kind === "thread" ? (ROLES[block.kind] || ROLES.comment) + " " : "";
      const who = [block.author ? block.author + ", " + role + (source.title || "") : source.title, (source.published || "").slice(0, 4)].filter(Boolean).join(", ");
      parts.push((block.kind === "code" ? text : "“" + text + "”") + "\n" + who + "\n" + (block.permalink || source.url || ""));
    }
    if (answer.gap) parts.push("Not covered. " + answer.gap);
    return parts.join("\n\n") + "\n";
  }

  function considered(passages, words, open) {
    const list = passageList(passages, words);
    list.hidden = !open;
    const noun = count(passages.length, "passage", "passages");
    return h("div", { class: "considered" }, h("p", {}, toggle(list, "Show the " + noun + " considered", "Hide the " + noun + " considered")), list);
  }

  // ---- library ----

  function ago(iso) {
    const then = new Date(iso).getTime();
    if (!then) return "";
    const minutes = Math.round((Date.now() - then) / 60000);
    if (minutes < 1) return "just now";
    if (minutes < 60) return minutes + " min ago";
    if (minutes < 48 * 60) return Math.round(minutes / 60) + " h ago";
    return Math.round(minutes / 1440) + " days ago";
  }

  async function loadLibrary() {
    let data;
    try {
      const response = await fetch(state.base + "/api/sources");
      data = await response.json();
      if (!response.ok) throw new Error(data.error || "HTTP " + response.status);
    } catch (error) {
      $("library-summary").textContent = "Could not load the library. " + (error.message || error);
      return;
    }

    const stats = data.stats;
    let summary = count(stats.passages, "passage", "passages") + " from " + count(stats.documents, "document", "documents") + ".";
    for (const [model, embedded] of Object.entries(stats.embedded || {})) {
      summary += " " + embedded.toLocaleString() + " have embeddings from " + model + ".";
    }
    $("library-summary").textContent = summary;

    const list = $("source-list");
    list.replaceChildren();
    if (!data.sources.length) {
      list.append(h("p", { class: "empty" }, "Nothing here yet. Add a source above, or ask a question and seek will read the web for it."));
      return;
    }
    for (const source of data.sources) list.append(sourceRow(source));
  }

  function sourceRow(source) {
    const discovered = source.url === "seek:discovered";
    const name = discovered ? "Read while answering" : source.title || source.url;
    const facts = [count(source.documents, "document", "documents"), count(source.passages, "passage", "passages"), "refreshed " + ago(source.refreshed_at)];
    const info = h("div", {}, h("span", { class: "name" }, name), h("span", { class: "detail" }, facts.join(", ")));
    if (!discovered && source.title) info.append(h("span", { class: "detail" }, link(source.url, source.url)));

    const actions = h("div", { class: "actions" });
    const reset = () => actions.replaceChildren(h("button", { class: "link-button", type: "button", onclick: confirm }, "Remove"));
    const confirm = () => {
      actions.replaceChildren(
        h("span", {}, "Remove " + count(source.documents, "document", "documents") + "?"),
        h("button", { class: "link-button danger", type: "button", onclick: remove }, "Remove"),
        h("button", { class: "link-button", type: "button", onclick: reset }, "Cancel"),
      );
    };
    const remove = async () => {
      try {
        const response = await fetch(state.base + "/api/sources/" + source.id, { method: "DELETE" });
        if (!response.ok) throw new Error((await response.json()).error || "HTTP " + response.status);
        await loadLibrary();
        refreshStatus();
      } catch (error) {
        actions.replaceChildren(h("span", { role: "alert" }, "Could not remove it. " + (error.message || error)));
      }
    };
    reset();
    return h("div", { class: "source" }, info, actions);
  }

  async function pull(reference) {
    const log = $("pull-log");
    const button = $("pull-form").querySelector("button");
    log.hidden = false;
    log.textContent = "Pulling " + reference + "\n";
    button.disabled = true;
    const write = (line) => {
      log.textContent += line + "\n";
      log.scrollTop = log.scrollHeight;
    };
    try {
      await streamLines("/api/pull", { url: reference }, undefined, (event) => {
        if (event.type === "doc") {
          if (event.error) write("failed  " + (event.title || event.url) + ". " + event.error);
          else if (event.new) write("read    " + (event.title || event.url) + " (" + count(event.passages, "passage", "passages") + ")");
        }
        if (event.type === "error") write("Could not pull it. " + event.message);
        if (event.type === "result") {
          write(event.kind + " " + (event.title || event.url) + ": " + event.added + " new, " + event.updated + " updated, " + event.unchanged + " unchanged, " + event.failed + " failed");
          if (event.feed_hint) {
            write("This site has a feed. It is in the box above, ready to pull.");
            $("pull-input").value = event.feed_hint;
          } else {
            $("pull-input").value = "";
          }
        }
      });
    } catch (error) {
      write("Could not pull it. " + (error.message || error));
    }
    button.disabled = false;
    loadLibrary();
    refreshStatus();
  }

  // ---- shell ----

  function renderFooter() {
    const status = state.status;
    if (!status) return;
    $("footer-engine").textContent = "seek " + status.version;
  }

  function wireCopyButtons() {
    document.querySelectorAll("[data-copy]").forEach((button) => {
      button.addEventListener("click", async () => {
        const text = $(button.dataset.copy).textContent.trim();
        try {
          await navigator.clipboard.writeText(text);
        } catch {
          return;
        }
        if (button.classList.contains("icon-button")) {
          const label = button.getAttribute("aria-label");
          button.setAttribute("aria-label", "Copied");
          button.title = "Copied";
          setTimeout(() => {
            button.setAttribute("aria-label", label);
            button.removeAttribute("title");
          }, 1500);
        } else {
          const label = button.textContent;
          button.textContent = "Copied";
          setTimeout(() => {
            button.textContent = label;
          }, 1500);
        }
      });
    });
  }

  function renderSample() {
    const sample = window.SEEK_SAMPLE;
    if (!sample) return;
    const body = h("div", {});
    $("sample").append(h("section", { class: "turn" }, h("h3", {}, sample.question), body));
    renderResult({ question: sample.question, body }, sample);
  }

  // "/" jumps to the question box, as it does on most search pages.
  function focusOnSlash(event) {
    if (event.key !== "/" || event.metaKey || event.ctrlKey || event.altKey) return;
    const target = event.target;
    if (target && (target.tagName === "INPUT" || target.tagName === "TEXTAREA" || target.isContentEditable)) return;
    const input = !$("view-home").hidden ? $("ask-input") : !$("view-answer").hidden && !$("follow").hidden ? $("follow-input") : null;
    if (!input || document.body.dataset.mode !== "local") return;
    event.preventDefault();
    input.focus();
  }

  async function start() {
    wireCopyButtons();
    renderSample();
    renderChips();

    $("library-web-mode").append(webModeControl("web-library"));

    $("ask-input").addEventListener("input", schedulePeek);
    $("ask-form").addEventListener("submit", (event) => {
      event.preventDefault();
      const question = $("ask-input").value.trim();
      if (question) goAsk(question);
    });
    $("follow-form").addEventListener("submit", (event) => {
      event.preventDefault();
      const question = $("follow-input").value.trim();
      if (!question || state.controller) return;
      $("follow-input").value = "";
      ask(question);
    });
    $("pull-form").addEventListener("submit", (event) => {
      event.preventDefault();
      const reference = $("pull-input").value.trim();
      if (reference) pull(reference);
    });
    window.addEventListener("hashchange", route);
    document.addEventListener("keydown", focusOnSlash);

    if (await connect()) {
      document.body.dataset.mode = "local";
      renderFooter();
    }
    route();
    if (document.body.dataset.mode === "local" && !$("view-home").hidden) $("ask-input").focus();

    // Page analytics only ever run on the hosted copy, never on your machine.
    if (location.hostname.endsWith(".vercel.app")) {
      document.head.append(h("script", { defer: true, src: "/_vercel/insights/script.js" }));
    }
  }

  start();
})();

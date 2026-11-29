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

  const state = {
    base: "",
    status: null,
    turns: [],
    web: readSetting("seek-web", "auto"),
    controller: null,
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
    $("view-corpus").hidden = view !== "corpus";
    const corpusLink = $("nav-corpus");
    if (view === "corpus") corpusLink.setAttribute("aria-current", "page");
    else corpusLink.removeAttribute("aria-current");
    window.scrollTo(0, 0);
  }

  function route() {
    const hash = location.hash || "#/";
    if (state.status && hash.startsWith("#/corpus")) {
      show("corpus");
      loadCorpus();
      return;
    }
    if (state.status && hash.startsWith("#/ask")) {
      const question = new URLSearchParams(hash.split("?")[1] || "").get("q");
      if (question) {
        show("answer");
        if (!state.turns.length || state.turns[0].question !== question) startThread(question);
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
    const fieldset = h("fieldset", { class: "web-mode" }, h("legend", {}, "Read the web"));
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

  // ---- asking ----

  function startThread(question) {
    if (state.controller) state.controller.abort();
    state.turns = [];
    $("thread").replaceChildren();
    $("follow").hidden = true;
    ask(question);
  }

  async function ask(question, options) {
    const web = (options && options.web) || state.web;
    const history = state.turns.map((turn) => ({ question: turn.question }));
    const stages = h("div", { class: "stages", role: "status" });
    const body = h("div", {});
    const section = h("section", { class: "turn" }, h("h1", {}, question), stages, body);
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

    const lines = [];
    const addStage = (message) => {
      lines.push(message);
      const recent = lines.slice(-6);
      stages.replaceChildren(
        ...recent.map((line, index) => h("div", { class: index === recent.length - 1 ? "current" : null }, line)),
      );
    };
    addStage("Asking the engine");

    const controller = new AbortController();
    state.controller = controller;
    let finished = false;
    try {
      await streamLines("/api/ask", { question, history, web }, controller.signal, (event) => {
        if (event.type === "stage") addStage(event.message);
        if (event.type === "result") {
          finished = true;
          stages.remove();
          renderResult(turn, event.result);
        }
        if (event.type === "error") {
          finished = true;
          stages.remove();
          renderFailure(turn, event.message, event.result);
        }
      });
      if (!finished) throw new Error("The engine closed the connection before answering.");
    } catch (error) {
      if (controller.signal.aborted) return;
      stages.remove();
      renderFailure(turn, error.message || String(error), null);
    } finally {
      if (state.controller === controller) state.controller = null;
    }
    $("follow").hidden = false;
    refreshStatus();
  }

  function renderFailure(turn, message, result) {
    const retry = h("button", { class: "btn btn-secondary", type: "button", onclick: () => ask(turn.question, { replace: turn }) }, "Try again");
    turn.body.append(h("div", { class: "notice error", role: "alert" }, h("span", {}, message), retry));
    if (result && result.passages && result.passages.length) {
      turn.body.append(considered(result.passages, true));
    }
  }

  function renderResult(turn, result) {
    const answer = result.answer || { blocks: [], sources: [], check: {} };
    const quotes = (answer.blocks || []).filter((block) => block.type === "quote").length;

    if (!result.sample) {
      turn.body.append(h("p", { class: "summary" }, summarySentence(result, quotes)));
      const semantic = result.retrieval && result.retrieval.semantic_error;
      if (semantic) turn.body.append(h("p", { class: "summary" }, "Semantic search was skipped, so only keyword matches were used. " + semantic));
    }

    if (answer.blocks && answer.blocks.length) {
      const blocks = h("div", { class: "blocks" });
      for (const block of answer.blocks) {
        if (block.type === "quote") blocks.append(renderQuote(block, answer, result));
        else blocks.append(h("p", { class: "connection" }, block.text));
      }
      turn.body.append(blocks);
    }

    if (answer.gap) {
      const notice = h("div", { class: "notice" }, h("span", {}, h("strong", {}, "Not covered. "), answer.gap));
      if (!result.sample && !(result.web && result.web.used)) {
        notice.append(
          h("button", { class: "btn btn-secondary", type: "button", onclick: () => ask(turn.question, { replace: turn, web: "always" }) }, "Read the web for this"),
        );
      }
      turn.body.append(notice);
    }

    if (quotes) turn.body.append(renderCheck(answer, result));
    if (answer.sources && answer.sources.length) turn.body.append(renderSources(answer.sources));
    if (!result.sample && result.passages && result.passages.length) turn.body.append(considered(result.passages, false));
  }

  function summarySentence(result, quotes) {
    const seconds = (result.timing.total_ms / 1000).toFixed(1);
    const read = ((result.web && result.web.read) || []).filter((doc) => !doc.error).length;
    const passages = (result.passages || []).length;
    let text = quotes ? "Answered in " + seconds + " s from " + passages + " passages" : "Searched for " + seconds + " s";
    if (result.web && result.web.used) text += read ? ", after reading " + read + " pages and threads" : ", after a web search that found nothing new";
    else text += " in your corpus";
    return text + ".";
  }

  function renderQuote(block, answer, result) {
    const figure = h("figure", { class: "quote" });
    if (block.kind === "code") {
      figure.append(h("pre", {}, block.sentences.map((sentence) => sentence.text).join("\n")));
    } else {
      const quote = h("blockquote", {});
      block.sentences.forEach((sentence, index) => {
        if (index > 0) quote.append(" ");
        if (sentence.gap_before) quote.append(h("span", { class: "elision", title: "Sentences skipped here" }, "[…] "));
        quote.append(sentence.emphasis ? h("strong", {}, sentence.text) : sentence.text);
      });
      figure.append(quote);
    }

    const source = (answer.sources || [])[block.source - 1] || {};
    const credit = h("span", {});
    const roles = { comment: "comment on", answer: "answer to", question: "asking" };
    if (block.author) {
      credit.append(h("span", { class: "who" }, block.author), source.kind === "thread" ? ", " + (roles[block.kind] || "comment on") + " " : ", ");
    }
    credit.append(link(source.title || source.url || "source", block.permalink || source.url));
    const tail = [source.domain, (source.published || "").slice(0, 4)].filter(Boolean);
    if (tail.length) credit.append(", " + tail.join(", "));
    const caption = h("figcaption", {}, credit);

    const hit = (result.passages || []).find((passage) => passage.id === block.passage_id);
    if (hit) {
      const panel = surrounding(hit);
      panel.hidden = true;
      const toggle = h("button", { class: "link-button", type: "button", "aria-expanded": "false" }, "Show surrounding text");
      toggle.addEventListener("click", () => {
        panel.hidden = !panel.hidden;
        toggle.textContent = panel.hidden ? "Show surrounding text" : "Hide surrounding text";
        toggle.setAttribute("aria-expanded", String(!panel.hidden));
      });
      caption.append(toggle);
      figure.append(caption, panel);
    } else {
      figure.append(caption);
    }
    return figure;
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

  function renderCheck(answer, result) {
    const check = answer.check || {};
    const connections = (answer.blocks || []).some((block) => block.type === "connection");
    const lines = ["Boxed text is quoted verbatim."];
    if (result.sample) lines[0] += " The line between boxes is a connection seek adds.";
    else if (connections) lines[0] += " Lines between boxes were written by " + (result.model || "the model") + ".";

    if (!result.sample) {
      if (!check.verified) lines.push("This arrangement was not checked against its sources.");
      else if (!check.removed && !check.repaired) lines.push("A second model call checked this arrangement against its sources and changed nothing.");
      else {
        const changes = [];
        if (check.removed) changes.push("removed " + check.removed + (check.removed === 1 ? " block" : " blocks"));
        if (check.repaired) changes.push("extended " + check.repaired + (check.repaired === 1 ? " excerpt" : " excerpts"));
        lines.push("A second model call checked this arrangement against its sources and " + changes.join(" and ") + ".");
      }
    }

    const meta = h("div", { class: "meta" }, lines.map((line) => h("p", {}, line)));
    if (!result.sample && check.notes && check.notes.length) {
      const list = h("ul", {}, check.notes.map((note) => h("li", {}, note)));
      list.hidden = true;
      const toggle = h("button", { class: "link-button", type: "button", "aria-expanded": "false" }, "Show what the check found");
      toggle.addEventListener("click", () => {
        list.hidden = !list.hidden;
        toggle.textContent = list.hidden ? "Show what the check found" : "Hide what the check found";
        toggle.setAttribute("aria-expanded", String(!list.hidden));
      });
      meta.append(h("p", {}, toggle), list);
    }
    return meta;
  }

  function renderSources(sources) {
    const list = h("ol", {});
    for (const source of sources) {
      // A thread's "author" is whoever started it, not the people quoted.
      const author = source.kind === "thread" ? "" : source.author;
      const detail = [author, source.domain, (source.published || "").slice(0, 4), source.license].filter(Boolean).join(", ");
      list.append(
        h("li", {}, h("span", { class: "n" }, source.n), h("span", {}, link(source.title || source.url, source.url, "title"), h("span", { class: "detail" }, detail))),
      );
    }
    return h("div", { class: "sources" }, h("h2", {}, "Sources"), list);
  }

  function considered(passages, open) {
    const list = h("ol", {});
    for (const passage of passages) {
      const text = passage.text.length > 480 ? passage.text.slice(0, 480).trimEnd() + "…" : passage.text;
      const from = h("span", { class: "from" });
      if (passage.author) from.append(passage.author + ", ");
      from.append(link(passage.title || passage.url, passage.permalink || passage.url));
      if (passage.domain) from.append(", " + passage.domain);
      list.append(h("li", {}, text, from));
    }
    list.hidden = !open;
    const label = () => (list.hidden ? "Show the " : "Hide the ") + passages.length + " passages considered";
    const toggle = h("button", { class: "link-button", type: "button", "aria-expanded": String(open) }, label());
    toggle.addEventListener("click", () => {
      list.hidden = !list.hidden;
      toggle.textContent = label();
      toggle.setAttribute("aria-expanded", String(!list.hidden));
    });
    return h("div", { class: "considered" }, h("p", { class: "summary" }, toggle), list);
  }

  // ---- corpus ----

  function ago(iso) {
    const then = new Date(iso).getTime();
    if (!then) return "";
    const minutes = Math.round((Date.now() - then) / 60000);
    if (minutes < 1) return "just now";
    if (minutes < 60) return minutes + " min ago";
    if (minutes < 48 * 60) return Math.round(minutes / 60) + " h ago";
    return Math.round(minutes / 1440) + " days ago";
  }

  async function loadCorpus() {
    let data;
    try {
      const response = await fetch(state.base + "/api/sources");
      data = await response.json();
      if (!response.ok) throw new Error(data.error || "HTTP " + response.status);
    } catch (error) {
      $("corpus-summary").textContent = "Could not load the corpus: " + (error.message || error);
      return;
    }

    const stats = data.stats;
    let summary = stats.passages.toLocaleString() + " passages from " + stats.documents.toLocaleString() + " documents.";
    for (const [model, count] of Object.entries(stats.embedded || {})) {
      summary += " " + count.toLocaleString() + " have embeddings from " + model + ".";
    }
    $("corpus-summary").textContent = summary;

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
    const detail = h("span", { class: "detail" }, [source.kind, source.documents + " documents", source.passages + " passages", "refreshed " + ago(source.refreshed_at)].join(", "));
    const info = h("div", {}, h("span", { class: "name" }, name), detail);
    if (!discovered && source.title) info.append(h("span", { class: "detail" }, link(source.url, source.url)));

    const actions = h("div", { class: "actions" });
    const reset = () => actions.replaceChildren(h("button", { class: "link-button", type: "button", onclick: confirm }, "Remove"));
    const confirm = () => {
      actions.replaceChildren(
        h("span", {}, "Remove " + source.documents + " documents?"),
        h("button", { class: "link-button danger", type: "button", onclick: remove }, "Remove"),
        h("button", { class: "link-button", type: "button", onclick: reset }, "Cancel"),
      );
    };
    const remove = async () => {
      try {
        const response = await fetch(state.base + "/api/sources/" + source.id, { method: "DELETE" });
        if (!response.ok) throw new Error((await response.json()).error || "HTTP " + response.status);
        await loadCorpus();
        refreshStatus();
      } catch (error) {
        actions.replaceChildren(h("span", { role: "alert" }, "Could not remove it: " + (error.message || error)));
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
          if (event.error) write("failed  " + (event.title || event.url) + ": " + event.error);
          else if (event.new) write("read    " + (event.title || event.url) + " (" + event.passages + " passages)");
        }
        if (event.type === "error") write("Could not pull it: " + event.message);
        if (event.type === "result") {
          write(event.kind + " " + (event.title || event.url) + ": " + event.added + " new, " + event.updated + " updated, " + event.unchanged + " unchanged, " + event.failed + " failed");
          if (event.feed_hint) {
            write("This site has a feed: " + event.feed_hint);
            $("pull-input").value = event.feed_hint;
          } else {
            $("pull-input").value = "";
          }
        }
      });
    } catch (error) {
      write("Could not pull it: " + (error.message || error));
    }
    button.disabled = false;
    loadCorpus();
    refreshStatus();
  }

  // ---- shell ----

  function renderFooter() {
    const status = state.status;
    if (!status) return;
    $("footer-engine").textContent = "seek " + status.version + (status.model ? ", " + status.model : "");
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

  async function start() {
    wireCopyButtons();
    renderSample();

    $("examples").append(...EXAMPLES.map((question) => h("button", { class: "chip", type: "button", onclick: () => goAsk(question) }, question)));
    $("home-web-mode").append(webModeControl("web-home"));
    $("follow-web-mode").append(webModeControl("web-follow"));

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

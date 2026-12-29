const importer = document.querySelector("#import-dialog");
if (importer) {
  const opener = document.querySelector("#import-open");
  opener.addEventListener("click", () => importer.showModal());
  const picker = importer.querySelector("#source-picker");
  if (picker) {
    const path = importer.querySelector("#source-path");
    const status = importer.querySelector("#source-picker-status");
    const token = picker.form.elements.namedItem("token");
    let pending;
    importer.addEventListener("close", () => {
      pending?.abort();
      status.textContent = "";
    });
    picker.addEventListener("click", async () => {
      const request = new AbortController();
      pending = request;
      picker.disabled = true;
      status.textContent = "正在等待选择目录…";
      try {
        const response = await fetch(picker.dataset.url, {
          method: "POST",
          body: new URLSearchParams({token: token.value}),
          signal: request.signal,
        });
        if (response.status === 204) {
          status.textContent = "";
        } else if (response.ok) {
          path.value = (await response.json()).path;
          status.textContent = "已选择目录。";
          path.focus();
        } else {
          status.textContent = response.status === 409 ? "目录选择窗口已打开。" : "无法打开目录选择器，请手动输入路径。";
        }
      } catch {
        if (!request.signal.aborted) status.textContent = "无法打开目录选择器，请手动输入路径。";
      } finally {
        picker.disabled = false;
        pending = undefined;
      }
    });
  }
  if (importer.hasAttribute("data-feedback")) {
    opener.focus();
    importer.showModal();
    const output = importer.querySelector("output");
    output.tabIndex = -1;
    output.focus();
  }
}

function ordinaryClick(event) {
  return event.button === 0 && !event.defaultPrevented &&
    !event.metaKey && !event.ctrlKey && !event.shiftKey && !event.altKey;
}

function storageKey(view, href = location.href) {
  const url = new URL(href);
  url.hash = "";
  url.searchParams.delete("added");
  url.searchParams.delete("existing");
  url.searchParams.delete("failed");
  url.searchParams.sort();
  return `dashboard:${view}:${url.pathname}${url.search}`;
}

function remember(key, state) {
  try { sessionStorage.setItem(key, JSON.stringify(state)); } catch { /* storage is optional */ }
}

function recalled(key) {
  try { return JSON.parse(sessionStorage.getItem(key)); } catch { return null; }
}

function restoreOverviewFocus(link, input, preventScroll) {
  if (!link) return;
  if (input) {
    link.dataset.returnInput = input;
    const clear = () => {
      delete link.dataset.returnInput;
      link.removeEventListener("blur", clear);
      link.removeEventListener("keydown", clear);
    };
    link.addEventListener("blur", clear);
    link.addEventListener("keydown", clear);
  }
  link.focus({preventScroll});
}

const overviewBack = document.querySelector("[data-overview-back]");
if (overviewBack) {
  const target = new URL(overviewBack.href);
  const key = storageKey("overview", target);
  const row = target.hash.slice(1);
  function recordReturnInput(input, explicit = false) {
    const state = recalled(key);
    if (state?.row === row) {
      if (state.input !== input) remember(key, {...state, input});
    } else if (explicit) {
      remember(key, {row, input});
    }
  }
  // Browser toolbar actions are not observable; use the last input seen by this page.
  window.addEventListener("pointerdown", () => recordReturnInput("pointer"), {capture: true, passive: true});
  window.addEventListener("keydown", () => recordReturnInput("keyboard"), {capture: true});
  overviewBack.addEventListener("click", event => {
    if (ordinaryClick(event)) recordReturnInput(event.detail ? "pointer" : "keyboard", true);
  });
}

const filters = document.querySelector("#overview-filters");
if (filters) {
  const search = filters.elements.q;
  const stageFilters = document.querySelector("#stage-filters");
  const stageToggle = stageFilters.querySelector("summary");
  const stagePanel = document.querySelector("#stage-panel");
  const stageSearch = document.querySelector("#stage-option-search");
  const stageEmpty = document.querySelector("#stage-empty");
  const boxes = [...stageFilters.querySelectorAll('input[name="stage"]')];
  document.querySelector("#stage-search-control").hidden = false;
  if (typeof stagePanel.showPopover === "function") {
    stagePanel.setAttribute("popover", "manual");
    const viewport = window.visualViewport;
    function positionStagePanel() {
      if (!stagePanel.matches(":popover-open")) return;
      const edge = 12;
      const gap = 4;
      const left = (viewport?.offsetLeft ?? 0) + edge;
      const top = (viewport?.offsetTop ?? 0) + edge;
      const right = left + (viewport?.width ?? document.documentElement.clientWidth) - 2 * edge;
      const bottom = top + (viewport?.height ?? document.documentElement.clientHeight) - 2 * edge;
      const anchor = stageToggle.getBoundingClientRect();
      const anchorVisible = anchor.bottom > top - edge && anchor.top < bottom + edge &&
        anchor.right > left - edge && anchor.left < right + edge;
      stagePanel.style.visibility = anchorVisible ? "" : "hidden";
      if (!anchorVisible) return;
      stagePanel.style.maxWidth = `${right - left}px`;
      const width = stagePanel.getBoundingClientRect().width;
      const height = stagePanel.scrollHeight + stagePanel.offsetHeight - stagePanel.clientHeight;
      const below = Math.max(0, bottom - anchor.bottom - gap);
      const above = Math.max(0, anchor.top - gap - top);
      const openAbove = height > below && above > below;
      stagePanel.style.maxHeight = `${openAbove ? above : below}px`;
      stagePanel.style.left = `${Math.max(left, Math.min(anchor.left, right - width))}px`;
      stagePanel.style.top = `${openAbove ? anchor.top - gap - stagePanel.getBoundingClientRect().height : anchor.bottom + gap}px`;
    }
    let positioningFrame = 0;
    function scheduleStagePosition() {
      if (positioningFrame || !stageFilters.open) return;
      positioningFrame = requestAnimationFrame(() => {
        positioningFrame = 0;
        positionStagePanel();
      });
    }
    const syncStagePanel = () => {
      stagePanel.togglePopover(stageFilters.open);
      positionStagePanel();
    };
    stageFilters.addEventListener("toggle", syncStagePanel);
    // Capture scroll from the table as well as the page.
    window.addEventListener("scroll", scheduleStagePosition, {capture: true, passive: true});
    window.addEventListener("resize", scheduleStagePosition);
    viewport?.addEventListener("scroll", scheduleStagePosition);
    viewport?.addEventListener("resize", scheduleStagePosition);
    const observer = new ResizeObserver(scheduleStagePosition);
    observer.observe(stageToggle);
    observer.observe(stagePanel);
    observer.observe(stagePanel.querySelector("fieldset"));
    syncStagePanel();
  }
  stageSearch.addEventListener("input", () => {
    const query = stageSearch.value.trim().toLowerCase();
    let matches = 0;
    for (const box of boxes) {
      const option = box.closest("label");
      option.hidden = !option.textContent.toLowerCase().includes(query);
      if (!option.hidden) matches++;
    }
    stageEmpty.hidden = matches !== 0;
  });
  const results = document.querySelector("#results-scroll");
  const error = document.querySelector("#filter-error");
  let composing = false;
  let timer;
  let pending;
  let version = 0;

  function invalidate() {
    window.clearTimeout(timer);
    pending?.abort();
    version++;
  }

  function desiredURL() {
    const url = new URL(filters.action);
    const data = new FormData(filters);
    const q = data.get("q").trim();
    if (q) url.searchParams.set("q", q);
    if (data.get("sort") !== "updated" || data.get("dir") !== "desc") {
      url.searchParams.set("dir", data.get("dir"));
      url.searchParams.set("sort", data.get("sort"));
    }
    for (const stage of data.getAll("stage").sort()) url.searchParams.append("stage", stage);
    url.searchParams.sort();
    return url;
  }

  async function refresh() {
    invalidate();
    const requested = version;
    const url = desiredURL();
    pending = new AbortController();
    const signal = pending.signal;
    try {
      const response = await fetch(url, { signal, mode: "same-origin" });
      if (!response.ok) throw new Error("Filter request failed");
      const parsed = new DOMParser().parseFromString(await response.text(), "text/html");
      if (requested !== version || signal.aborted) return;
      const textIDs = ["result-count", "sort-label", "stage-summary", "stage-selection"];
      const ids = ["metrics", "diagnostics", "result-rows", "overview-pagination", ...textIDs, "sort-created", "sort-updated"];
      const next = ids.map(id => parsed.getElementById(id));
      if (next.some(el => !el)) throw new Error("Invalid filter response");
      const focus = document.activeElement;
      const focusedHref = focus?.dataset.metric || focus?.dataset.sort;
      for (let i = 0; i < ids.length; i++) {
        const current = document.getElementById(ids[i]);
        if (textIDs.includes(ids[i])) current.textContent = next[i].textContent;
        else current.replaceWith(next[i]);
      }
      const clear = "[data-clear-stages]";
      // The parsed page has no session base URL; use the original relative attribute.
      document.querySelector(clear).setAttribute("href", parsed.querySelector(clear).getAttribute("href"));
      if (focusedHref) {
        [...document.querySelectorAll("[data-metric], [data-sort]")]
          .find(link => link.dataset.metric === focusedHref || link.dataset.sort === focusedHref)?.focus({preventScroll: true});
      }
      results.scrollTo({top: 0});
      history.replaceState(history.state, "", response.url);
      error.hidden = true;
    } catch {
      if (requested === version && !signal.aborted) error.hidden = false;
    }
  }

  function schedule() {
    invalidate();
    if (!composing) timer = window.setTimeout(refresh, 250);
  }
  search.addEventListener("compositionstart", () => { composing = true; invalidate(); });
  search.addEventListener("compositionend", () => { composing = false; schedule(); });
  search.addEventListener("input", schedule);
  search.addEventListener("keydown", event => {
    if (event.key === "Enter" && (composing || event.isComposing)) event.preventDefault();
  });
  filters.addEventListener("submit", event => {
    event.preventDefault();
    if (!composing) void refresh();
  });
  document.querySelector("#search-submit").hidden = true;
  stageFilters.addEventListener("change", event => {
    if (event.target.matches('input[name="stage"]')) void refresh();
  });
  stageFilters.addEventListener("keydown", event => {
    if (event.key !== "Escape" || !stageFilters.open) return;
    event.preventDefault();
    stageFilters.open = false;
    stageToggle.focus({preventScroll: true});
  });

  document.addEventListener("click", event => {
    if (!ordinaryClick(event)) return;
    if (stageFilters.open && !stageFilters.contains(event.target)) {
      const focusWasInside = stageFilters.contains(document.activeElement);
      stageFilters.open = false;
      if (focusWasInside) stageToggle.focus({preventScroll: true});
    }
    const link = event.target.closest("[data-metric], [data-sort], [data-clear-stages], [data-delivery-link]");
    if (!link) return;
    if (link.hasAttribute("data-delivery-link")) {
      remember(storageKey("overview"), {
        x: results.scrollLeft, y: results.scrollTop, page: window.scrollY,
        row: link.closest("tr").id, focus: link.getAttribute("href"), stageOpen: stageFilters.open,
        input: event.detail ? "pointer" : "keyboard"
      });
      return;
    }
    event.preventDefault();
    if (link.dataset.sort) {
      const kind = link.dataset.sort;
      filters.elements.dir.value = filters.elements.sort.value === kind && filters.elements.dir.value === "desc" ? "asc" : "desc";
      filters.elements.sort.value = kind;
    } else {
      const stages = new URL(link.href).searchParams.getAll("stage");
      for (const box of boxes) box.checked = stages.includes(box.value);
    }
    void refresh();
  });

  window.addEventListener("pageshow", event => {
    const state = recalled(storageKey("overview"));
    const fromBack = event.persisted || performance.getEntriesByType("navigation")[0]?.type === "back_forward";
    const sameRow = state && location.hash === `#${state.row}`;
    if (!state?.focus || (!fromBack && !sameRow)) {
      if (location.hash.startsWith("#row-")) {
        const link = document.getElementById(location.hash.slice(1))?.querySelector("[data-delivery-link]");
        restoreOverviewFocus(link, sameRow ? state.input : null, false);
      }
      return;
    }
    stageFilters.open = state.stageOpen;
    const row = document.getElementById(state.row);
    const focus = [...(row?.querySelectorAll("[data-delivery-link]") || [])]
      .find(link => link.getAttribute("href") === state.focus);
    if (focus?.closest("details")) focus.closest("details").open = true;
    restoreOverviewFocus(focus, state.input, true);
    results.scrollTo(state.x, state.y);
    window.scrollTo(0, state.page);
  });
}

const detailQuery = new URLSearchParams(location.search);
const flow = detailQuery.has("material") || detailQuery.has("review") ? null : document.querySelector("#flow");
if (flow) {
  const grid = flow.closest(".detail-grid");
  const footer = grid.querySelector("#flow-footer");
  const navigationLinks = ".stage, .flow-more, .inspector .close-detail";
  let pending;

  function syncLinks() {
    for (const link of grid.querySelectorAll(`${navigationLinks}, [data-reader-open], [data-all-development]`)) {
      const url = new URL(link.href);
      if (link.classList.contains("flow-more")) {
        const key = new URLSearchParams(location.search).get("node");
        if (key) url.searchParams.set("node", key);
        else url.searchParams.delete("node");
      } else if (Number(flow.dataset.limit) > 10) {
        url.searchParams.set("limit", flow.dataset.limit);
      }
      link.href = url;
    }
  }

  const timelineLink = key => key && document.getElementById(`event-${key}`);

  function startRequest() {
    pending?.abort();
    pending = new AbortController();
    grid.querySelector(".detail-load-error")?.remove();
    return pending;
  }

  async function readPage(url, request) {
    const response = await fetch(url, { signal: request.signal, mode: "same-origin" });
    if (!response.ok) throw new Error("Dashboard request failed");
    return new DOMParser().parseFromString(await response.text(), "text/html");
  }

  function showError(anchor, message) {
    const notice = document.createElement("p");
    notice.className = "notice detail-load-error";
    notice.setAttribute("role", "status");
    notice.textContent = message;
    (anchor || footer).before(notice);
  }

  async function showDetail(url, trigger = null) {
    const key = url.searchParams.get("node");
    const previous = grid.querySelector(".stage.selected");
    const next = timelineLink(key);
    if (!trigger && ((!key && !previous) || (previous && previous === next))) {
      pending?.abort();
      return;
    }
    const request = startRequest();
    const anchor = trigger?.closest(".inspector") ? previous : trigger || previous || next;
    let panel;
    try {
      if (key) {
        const parsed = await readPage(url, request);
        panel = parsed.querySelector("#preview.inspector");
        if (!panel) throw new Error("Detail no longer exists");
      }
      if (request.signal.aborted) return;
      const top = anchor?.getBoundingClientRect().top;
      grid.querySelector(".inspector")?.remove();
      grid.classList.toggle("with-panel", Boolean(panel));
      previous?.classList.remove("selected");
      next?.classList.add("selected");
      if (panel) grid.prepend(panel);
      if (top !== undefined) window.scrollBy(0, anchor.getBoundingClientRect().top - top);
      if (trigger && url.href !== location.href) history.pushState(null, "", url);
      syncLinks();
      if (panel) {
        panel.querySelector("#preview-title")?.focus({ preventScroll: true });
        if (trigger && matchMedia("(max-width: 860px)").matches) {
          panel.scrollIntoView({ block: "start" });
        }
      } else if (trigger) {
        previous?.focus({ preventScroll: true });
        if (matchMedia("(max-width: 860px)").matches) previous?.scrollIntoView({ block: "nearest" });
      }
    } catch {
      if (request.signal.aborted) return;
      showError(anchor, "无法打开这次状态详情。记录可能已更新，请刷新后重试。");
    }
  }

  async function loadOlder(url) {
    const request = startRequest();
    try {
      const parsed = await readPage(url, request);
      if (request.signal.aborted) return;
      const expanded = parsed.querySelector("#flow");
      const nextFooter = parsed.querySelector("#flow-footer");
      const rows = [...flow.querySelectorAll(".stage")].slice(1);
      const nextRows = [...expanded.querySelectorAll(".stage")].slice(1);
      const added = nextRows.length - rows.length;
      if (added <= 0 || !rows.every((row, i) => row.id === nextRows[added + i].id)) {
        throw new Error("Flow changed");
      }
      const anchor = rows[0];
      const top = anchor?.getBoundingClientRect().top;
      const newestOlder = nextRows[added - 1];
      flow.firstElementChild.after(...Array.from(expanded.children).slice(1, added + 1));
      flow.dataset.limit = expanded.dataset.limit;
      footer.replaceChildren(...nextFooter.childNodes);
      const updated = new URL(location.href);
      updated.searchParams.set("limit", flow.dataset.limit);
      history.replaceState(null, "", updated);
      syncLinks();
      if (top !== undefined) window.scrollBy(0, anchor.getBoundingClientRect().top - top);
      newestOlder.focus({ preventScroll: true });
    } catch {
      if (!request.signal.aborted) showError(null, "无法加载更早记录。流转记录可能已更新，请刷新后重试。");
    }
  }

  syncLinks();
  grid.addEventListener("click", event => {
    const link = event.target.closest(navigationLinks);
    if (!link || !ordinaryClick(event) || (link.matches(".close-detail") && !location.search.includes("node="))) return;
    const url = new URL(link.href);
    if (url.origin !== location.origin || url.pathname !== location.pathname) return;
    event.preventDefault();
    if (link.classList.contains("flow-more")) void loadOlder(url);
    else void showDetail(url, link);
  });
  window.addEventListener("popstate", () => void showDetail(new URL(location.href)));
}

const readerDisclosureSelector = ".activity, .repo-group";

document.addEventListener("click", event => {
  if (!ordinaryClick(event)) return;
  const open = event.target.closest("[data-reader-open]");
  if (!open) return;
  const panel = document.querySelector("#preview");
  remember(storageKey("reader"), {
    link: open.id,
    page: window.scrollY, panel: panel?.scrollTop || 0,
    disclosures: Object.fromEntries(
      [...document.querySelectorAll(readerDisclosureSelector)].map(el => [el.id, el.open])
    )
  });
});

function restoreReaderReturn(fromBack) {
  const state = recalled(storageKey("reader"));
  const anchor = document.getElementById(location.hash.slice(1));
  const link = anchor?.matches("[data-reader-open]") ? anchor
    : fromBack && state ? document.getElementById(state.link) : null;
  if (!link?.matches("[data-reader-open]")) return;
  if (state?.link === link.id) {
    for (const [id, open] of Object.entries(state.disclosures || {})) {
      const details = document.getElementById(id);
      if (details?.matches(readerDisclosureSelector)) details.open = open;
    }
  }
  const group = link.closest(".repo-group");
  if (group) group.open = true;
  link.focus({preventScroll: true});
  if (state?.link === link.id) {
    document.querySelector("#preview")?.scrollTo(0, state.panel);
    window.scrollTo(0, state.page);
  } else {
    link.scrollIntoView({block: "nearest"});
  }
}

window.addEventListener("pageshow", event => {
  const fromBack = event.persisted || performance.getEntriesByType("navigation")[0]?.type === "back_forward";
  requestAnimationFrame(() => restoreReaderReturn(fromBack));
});

const reader = document.querySelector(".reader");
if (reader) {
  if (!location.hash) reader.querySelector("#reader-title")?.focus({preventScroll: true});
  for (const block of reader.querySelectorAll(".markdown pre, .markdown table")) {
    block.tabIndex = 0;
    if (block.matches("pre")) {
      block.setAttribute("role", "region");
      block.setAttribute("aria-label", "代码块（可横向滚动）");
    }
  }
}

const target = document.getElementById(location.hash.slice(1));
if (target?.id === "preview") {
  document.querySelector("#preview-title")?.focus({preventScroll: true});
} else if (target?.matches(".stage, [id^=material-], [id^=decision-]")) {
  target.focus({preventScroll: true});
}

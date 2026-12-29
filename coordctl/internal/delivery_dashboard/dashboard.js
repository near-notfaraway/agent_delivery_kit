const importer = document.querySelector("#import-dialog");
if (importer) {
  const opener = document.querySelector("#import-open");
  opener.addEventListener("click", () => importer.showModal());
  if (importer.hasAttribute("data-feedback")) {
    opener.focus();
    importer.showModal();
    const output = importer.querySelector("output");
    output.tabIndex = -1;
    output.focus();
  }
}

const flow = document.querySelector("#flow");
if (flow) {
  const grid = flow.closest(".detail-grid");
  const footer = grid.querySelector("#flow-footer");
  const navigationLinks = ".stage, .flow-more, .inspector .secondary";
  let pending;

  function syncLinks() {
    for (const link of grid.querySelectorAll(navigationLinks)) {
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
    const request = startRequest();
    const key = url.searchParams.get("node");
    const previous = grid.querySelector(".stage.selected");
    const next = timelineLink(key);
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
      if (panel) grid.append(panel);
      if (top !== undefined) window.scrollBy(0, anchor.getBoundingClientRect().top - top);
      if (trigger && url.href !== location.href) history.pushState(null, "", url);
      syncLinks();
      if (panel) {
        panel.querySelector("#preview-title")?.focus({ preventScroll: true });
        if (trigger && matchMedia("(max-width: 860px)").matches) {
          panel.scrollIntoView({ block: "nearest" });
        }
      } else if (trigger) {
        previous?.focus({ preventScroll: true });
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
      const rows = [...flow.querySelectorAll(".stage")];
      const nextRows = [...expanded.querySelectorAll(".stage")];
      const added = nextRows.length - rows.length;
      if (added <= 0 || !rows.every((row, i) => row.id === nextRows[added + i].id)) {
        throw new Error("Flow changed");
      }
      const anchor = rows[0];
      const top = anchor?.getBoundingClientRect().top;
      const newestOlder = nextRows[added - 1];
      flow.prepend(...Array.from(expanded.children).slice(0, added));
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
    if (!link || event.defaultPrevented || event.button !== 0 ||
        event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
    const url = new URL(link.href);
    if (url.origin !== location.origin || url.pathname !== location.pathname) return;
    event.preventDefault();
    if (link.classList.contains("flow-more")) void loadOlder(url);
    else void showDetail(url, link);
  });
  window.addEventListener("popstate", () => void showDetail(new URL(location.href)));
}

const target = document.getElementById(location.hash.slice(1));
if (target?.id === "preview") {
  document.querySelector("#preview-title").focus({preventScroll: true});
} else if (target?.classList.contains("stage")) {
  target.focus({preventScroll: true});
}

import { mount } from "@cloudflare/nimbus-docs/client";

const BAND_BOTTOM = 0.3;
const SCROLL_EPSILON = 1;
const GESTURE_MS = 400;

function prefersReducedMotion(): boolean {
  return window.matchMedia("(prefers-reduced-motion: reduce)").matches;
}

function initMobileToc(root: HTMLElement): () => void {
  const select = root.querySelector<HTMLSelectElement>(
    "[data-nb-mobile-toc-select]",
  );
  if (!select) return () => {};

  type Heading = { slug: string; el: HTMLElement };
  const headings: Heading[] = Array.from(select.options)
    .map((o) => o.value)
    .filter((v) => v !== "_top")
    .map((slug) => ({ slug, el: document.getElementById(slug) }))
    .filter((h): h is Heading => h.el !== null);

  const controller = new AbortController();

  let pinned: string | null = null;
  let pinnedSeen = false;

  function setActive(slug: string) {
    if (select!.value !== slug) select!.value = slug;
  }

  function inViewport(el: HTMLElement): boolean {
    const rect = el.getBoundingClientRect();
    return rect.bottom >= 0 && rect.top <= window.innerHeight;
  }

  function pinTargetVisible(): boolean | null {
    if (pinned === "_top") return window.scrollY <= SCROLL_EPSILON;
    const el = pinned ? document.getElementById(pinned) : null;
    return el ? inViewport(el) : null;
  }

  function releaseStalePin() {
    if (pinned === null) return;
    const visible = pinTargetVisible();
    if (visible === null) return;
    if (visible) pinnedSeen = true;
    else if (pinnedSeen) pinned = null;
  }

  let handFrom: number | null = null;
  let handTimer = 0;
  let handViewport = "";

  function viewportKey(): string {
    return `${window.innerWidth}x${window.innerHeight}x${document.documentElement.scrollHeight}`;
  }

  function releasePin() {
    if (pinned === null) return;
    const key = viewportKey();
    if (handFrom === null || key !== handViewport) {
      handFrom = window.scrollY;
      handViewport = key;
    }
    clearTimeout(handTimer);
    handTimer = window.setTimeout(() => {
      releaseOnHandScroll();
      handFrom = null;
    }, GESTURE_MS);
  }

  function releaseOnHandScroll() {
    if (handFrom === null) return;
    if (pinned === null) {
      handFrom = null;
      return;
    }
    if (viewportKey() !== handViewport) {
      handFrom = null;
      clearTimeout(handTimer);
      return;
    }
    if (Math.abs(window.scrollY - handFrom) <= SCROLL_EPSILON) return;
    handFrom = null;
    clearTimeout(handTimer);
    pinned = null;
    resolve();
  }


  // select → page
  select.addEventListener(
    "change",
    () => {
      const slug = select.value;
      pinned = slug;
      handFrom = null;
      clearTimeout(handTimer);
      const el = slug === "_top" ? null : document.getElementById(slug);
      pinnedSeen = pinTargetVisible() === true;

      const behavior: ScrollBehavior = prefersReducedMotion()
        ? "auto"
        : "smooth";
      if (slug === "_top") {
        window.scrollTo({ top: 0, behavior });
        return;
      }
      el?.scrollIntoView({ behavior });
    },
    { signal: controller.signal },
  );

  const FIELDS = "select, input, textarea, [contenteditable], [role=listbox], [role=combobox], [role=menu]";
  const ACTIVATORS = "button, summary, [role=button], [role=menuitem], [role=option], [role=tab]";
  const ACTIVATION_KEYS = new Set([" ", "Spacebar", "Enter"]);
  const NAV_KEYS = new Set([
    "ArrowUp",
    "ArrowDown",
    "PageUp",
    "PageDown",
    "Home",
    "End",
    " ",
    "Spacebar",
  ]);
  for (const event of ["wheel", "touchmove"]) {
    window.addEventListener(event, releasePin, {
      passive: true,
      signal: controller.signal,
    });
  }
  window.addEventListener(
    "keydown",
    (e) => {
      if (!NAV_KEYS.has(e.key)) return;
      const target = e.target;
      if (target instanceof Element) {
        if (target.closest(FIELDS)) return;
        if (ACTIVATION_KEYS.has(e.key) && target.closest(ACTIVATORS)) return;
      }
      releasePin();
    },
    { signal: controller.signal },
  );

  if (headings.length === 0) {
    return () => controller.abort();
  }

  function resolve() {
    releaseStalePin();
    if (pinned !== null) {
      setActive(pinned);
      return;
    }

    const anchor = parseFloat(getComputedStyle(headings[0].el).scrollMarginTop);
    const bandBottom = Math.max(window.innerHeight * BAND_BOTTOM, anchor);
    let active = "_top";
    for (const { slug, el } of headings) {
      if (el.getBoundingClientRect().top > bandBottom + SCROLL_EPSILON) break;
      active = slug;
    }
    setActive(active);
  }

  let frame = 0;
  function onScroll() {
    releaseOnHandScroll();
    releaseStalePin();
    if (frame) return;
    frame = requestAnimationFrame(() => {
      frame = 0;
      resolve();
    });
  }

  for (const event of ["scroll", "resize", "pageshow"]) {
    window.addEventListener(event, onScroll, {
      passive: true,
      signal: controller.signal,
    });
  }
  resolve();

  return () => {
    controller.abort();
    cancelAnimationFrame(frame);
    clearTimeout(handTimer);
  };
}

mount("[data-nb-mobile-toc]", initMobileToc);

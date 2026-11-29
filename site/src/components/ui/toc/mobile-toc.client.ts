import { mount } from "@cloudflare/nimbus-docs/client";

const BAND_BOTTOM = 0.3;
const SCROLL_EPSILON = 1;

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

  function releaseStalePin() {
    if (pinned === null || pinned === "_top") return;
    const el = document.getElementById(pinned);
    if (!el) return;
    if (inViewport(el)) pinnedSeen = true;
    else if (pinnedSeen) pinned = null;
  }

  function releasePin() {
    if (pinned === null) return;
    pinned = null;
    resolve();
  }

  // select → page
  select.addEventListener(
    "change",
    () => {
      const slug = select.value;
      pinned = slug;
      const el = slug === "_top" ? null : document.getElementById(slug);
      pinnedSeen = !!el && inViewport(el);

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
      if (e.target !== select && NAV_KEYS.has(e.key)) releasePin();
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
  };
}

mount("[data-nb-mobile-toc]", initMobileToc);

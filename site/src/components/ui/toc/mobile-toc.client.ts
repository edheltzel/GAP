import { mount } from "@cloudflare/nimbus-docs/client";

const BAND_BOTTOM = 0.3;
const SUPPRESS_MS = 1000;
const SETTLE_MS = 150;
const SCROLL_EPSILON = 1;
const ANCHOR_TOLERANCE = 2;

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

  let suppress = false;
  let jumped: HTMLElement | null = null;
  let jumpLanded = false;
  let suppressTimer: ReturnType<typeof setTimeout> | undefined;
  let lastScroll = 0;

  function setActive(slug: string) {
    if (select!.value !== slug) select!.value = slug;
  }

  function endSuppress() {
    if (jumped && !jumpLanded && performance.now() - lastScroll < SETTLE_MS) {
      suppressTimer = setTimeout(endSuppress, SETTLE_MS);
      return;
    }
    suppress = false;
    resolve();
  }

  // select → page
  select.addEventListener(
    "change",
    () => {
      const slug = select.value;
      jumped = slug === "_top" ? null : document.getElementById(slug);
      jumpLanded = false;
      suppress = true;
      clearTimeout(suppressTimer);
      suppressTimer = setTimeout(endSuppress, SUPPRESS_MS);

      const behavior: ScrollBehavior = prefersReducedMotion()
        ? "auto"
        : "smooth";
      if (slug === "_top") {
        window.scrollTo({ top: 0, behavior });
        return;
      }
      document.getElementById(slug)?.scrollIntoView({ behavior });
      trackJump();
    },
    { signal: controller.signal },
  );

  if (headings.length === 0) {
    return () => {
      controller.abort();
      clearTimeout(suppressTimer);
    };
  }

  function anchorOffset(): number {
    return parseFloat(getComputedStyle(headings[0].el).scrollMarginTop);
  }

  function trackJump() {
    if (!jumped) return;
    const top = jumped.getBoundingClientRect().top;
    const atAnchor = Math.abs(top - anchorOffset()) <= ANCHOR_TOLERANCE;
    const atEnd =
      window.scrollY >=
        document.documentElement.scrollHeight - window.innerHeight - SCROLL_EPSILON &&
      top >= 0 &&
      top < window.innerHeight;
    if (atAnchor || atEnd) jumpLanded = true;
    else if (jumpLanded) jumped = null;
  }

  function resolve() {
    trackJump();
    if (suppress) return;

    const anchor = anchorOffset();
    const bandBottom = Math.max(window.innerHeight * BAND_BOTTOM, anchor);
    if (jumped && jumpLanded) {
      setActive(jumped.id);
      return;
    }
    jumped = null;
    let active = "_top";
    for (const { slug, el } of headings) {
      if (el.getBoundingClientRect().top > bandBottom + SCROLL_EPSILON) break;
      active = slug;
    }
    setActive(active);
  }

  let frame = 0;
  function onScroll() {
    lastScroll = performance.now();
    trackJump();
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
    clearTimeout(suppressTimer);
  };
}

mount("[data-nb-mobile-toc]", initMobileToc);

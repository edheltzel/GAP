import { always } from "@antithesishq/bombadil";
import { CharSet } from "@antithesishq/bombadil/actions";
import { actions, extract, weighted, type State } from "@antithesishq/bombadil/terminal";
import { CharSets, pasteText, typeFromSet } from "@antithesishq/bombadil/terminal/defaults/actions";
export { exitSuccess, noReplacementChars } from "@antithesishq/bombadil/terminal/defaults/properties";

const PILL = /^ (HELP|FILTER|CMD|SEARCH|EDIT|CONFIRM|RUN|DONE|DETAIL|NORMAL) /;
const HEADER = /global agent policy|packages and projects/;

const rowsOf = (state: State) =>
  Array.from({ length: state.grid.size.rows }, (_, i) => state.grid.rowText(i));

let pillMissing = 0;

const missing = extract((state) => {
  const rows = rowsOf(state);
  const redrawn = !(state.lastAction && typeof state.lastAction === "object" && "Resize" in state.lastAction);
  const lost = state.exitStatus === null && rows.some((row) => HEADER.test(row)) && !rows.some((row) => PILL.test(row));
  pillMissing = lost && redrawn ? pillMissing + 1 : 0;
  return pillMissing;
});

export const footerStaysOnScreen = always(() => missing.current < 2);

export const neverPanics = always(
  ((panicked) => () => !panicked.current)(
    extract((state) => rowsOf(state).some((row) => /^(panic:|goroutine \d+ \[|Caught panic)/.test(row.trim()))),
  ),
);

const marks = extract((state) => {
  const text = rowsOf(state).join("\n");
  const marked = /\b(\d+) marked\b/.exec(text);
  const asked = /Remove (\d+) packages?\?/.exec(text);
  return {
    marked: marked ? Number(marked[1]) : null,
    asked: asked ? Number(asked[1]) : null,
  };
});

export const removalAsksForEveryMark = always(() => {
  const { marked, asked } = marks.current;
  return marked === null || asked === null || asked === Math.max(marked, 1);
});

let dialog = { open: false, columns: 0, wanted: 0, seen: [] as string[] };
let running = false;

const removal = extract((state) => {
  const rows = rowsOf(state);
  const text = rows.join("\n");
  const mode = rows.map((row) => PILL.exec(row)?.[1]).find(Boolean) ?? null;
  const columns = state.grid.size.columns;
  const title = /Remove (\d+)/.exec(text);
  let verdict = "ok";
  if (mode === "CONFIRM" && title) {
    if (!dialog.open || dialog.columns !== columns) {
      dialog = { open: true, columns, wanted: Number(title[1]), seen: [] };
    }
    for (const row of rows) {
      const id = /\u2502 +(u[a-f]) +\u2502/.exec(row)?.[1];
      if (id && !dialog.seen.includes(id)) dialog.seen.push(id);
    }
  } else if ((mode === "RUN" || mode === "DONE") && (running || dialog.open || /\bremove u/.test(text))) {
    if (!running && !dialog.open) verdict = "no dialog";
    if (dialog.open && dialog.seen.length < dialog.wanted) verdict = `saw ${dialog.seen.length} of ${dialog.wanted}`;
    for (const [, id] of text.matchAll(/\bremove (u[a-f])\b/g)) {
      if (!dialog.seen.includes(id)) verdict = `never showed ${id}`;
    }
    running = true;
    dialog = { ...dialog, open: false };
  } else if (mode !== null && mode !== "CONFIRM") {
    running = mode === "RUN" || mode === "DONE";
    dialog = { ...dialog, open: false };
  }
  return { verdict, mode, asking: dialog.open, seen: dialog.seen, wanted: dialog.wanted };
});

export const removalOnlyAfterEveryIdWasShown = always(() => removal.current.verdict === "ok");

const key = (...keys: string[]) => typeFromSet(CharSet.fromLiterals(...keys));

const resize = (rows: [number, number]) =>
  actions(() => [{ Resize: { columns: [20, 160], rows } }]);

const browsing = removal.map(({ mode }) => mode === "NORMAL");
const asking = removal.map((state) => state.asking);

export const explore = weighted([
  [40, key("j", "k", "g", "G", "h", "l", "H", "M", "L", "\t", "1", "2", "3", "?")],
  [30, key(" ", "d", "x", "u", "c", "a", "e", "f", "r", "y", "/", ":", "S")],
  [30, key("\r", "\x1b", "n")],
  [3, key("s", "U", "C", "E")],
  [1, key("q", "\x03")],
  [10, typeFromSet(CharSets.CONTROL_ALL)],
  [6, typeFromSet(CharSets.UNICODE_SAFE)],
  [2, pasteText("u\na")],
  [20, resize([6, 50])],
  [5, actions(() => [{ Click: { row: [0, 40], column: [0, 140] } }, { ScrollUp: {} }, { ScrollDown: {} }])],
  [5, actions(() => [{ Wait: {} }])],
]);

export const markAndRemove = weighted([
  [6, key(" ")],
  [1, key("d")],
]).when(browsing);

export const answerRemoval = weighted([
  [3, resize([6, 14])],
  [3, key("j", "k")],
  [2, key("\r")],
]).when(asking);

#!/usr/bin/env node
// Draws real terminal output as an SVG for the README, the way a terminal shows it.
//   node tools/term-svg.mjs still <output.ansi> <title> > docs/who.svg     one screen, from captured output
//   node tools/term-svg.mjs live <live-wide.json> <title> > docs/live.svg  the `privatize live` recording, animated
// Capture output with colour on, through a pretend terminal: script -q /dev/null privatize who graph.facebook.com
// The recording comes from TestRecordLive (LIVE_FRAMES=<folder> go test ./internal/cli -run TestRecordLive).
// Animation is SVG's own (SMIL), which GitHub shows in a README. Nothing is fetched: no fonts, no scripts.
import { readFileSync } from "node:fs";

const [mode, file, title = "Terminal"] = process.argv.slice(2);
if (!["still", "live"].includes(mode) || !file) {
  console.error("Usage: node tools/term-svg.mjs still|live <file> [title]");
  process.exit(2);
}

const INK = "#EDEDED", DIM = "#8E8E8E", BLUE = "#4C9BFF", RED = "#FF6B5E", BACK = "#141414", BAR = "#1E1E1E";
const FONT = 14, CW = 8.4, LH = 20, PAD = 22, TOP = 40; // px; CW is a monospace character at 14px
const LOW = "▁▂▃▄▅▆▇█";
const esc = (s) => s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
const num = (n) => +n.toFixed(2);

// One line of terminal text as pieces: { text, bold, colour }. Same rules as privatize.net's player.
function pieces(line) {
  const out = []; let bold = false, colour = INK;
  for (const part of line.split(/(\x1b\[[0-9;]*m)/)) {
    if (part[0] !== "\x1b") { if (part) out.push({ text: part, bold, colour }); continue; }
    const code = part.slice(2, -1);
    if (code === "0" || code === "") { bold = false; colour = INK; }
    else if (code === "1") bold = true;
    else if (code === "2") colour = DIM;
    else if (code === "1;31") { bold = true; colour = RED; }
    else if (code.startsWith("38;5")) colour = BLUE;
  }
  return out;
}

// One row as SVG: text runs (stretched to the exact cell width, so any monospace font lines up) and blocks as shapes.
function row(line, r) {
  const y = TOP + PAD / 2 + r * LH, base = num(y + LH * 0.72);
  let col = 0, svg = "";
  const shapes = new Map(); // colour -> [[x, top, width, height]], neighbours of the same height merged
  const block = (colour, x, top, w, h) => {
    const list = shapes.get(colour) ?? shapes.set(colour, []).get(colour), last = list.at(-1);
    if (last && last[1] === top && last[3] === h && Math.abs(last[0] + last[2] - x) < 0.01) last[2] += w;
    else list.push([x, top, w, h]);
  };
  for (const p of pieces(line)) {
    let run = "", start = col;
    // Each stretch of text between gaps of two or more spaces is placed at its own column, so no viewer has to keep
    // runs of spaces (most collapse them); single spaces inside a stretch are kept by every viewer.
    const flush = () => {
      for (const m of run.matchAll(/\S+(?: \S+)*/g)) {
        const t = m[0];
        svg += `<text x="${num(PAD + (start + m.index) * CW)}" y="${base}" textLength="${num(t.length * CW)}" lengthAdjust="spacingAndGlyphs"${p.bold ? ' font-weight="700"' : ""}${p.colour !== INK ? ` fill="${p.colour}"` : ""}>${esc(t)}</text>`;
      }
      run = "";
    };
    for (const c of p.text) {
      const x = PAD + col * CW;
      if (LOW.includes(c)) { flush(); const h = LH * (LOW.indexOf(c) + 1) / 8; block(p.colour, x, y + LH - h, CW, h); }
      else if (c === "━" || c === "╸") { flush(); const h = LH * .26; block(p.colour, x, y + (LH - h) / 2, c === "━" ? CW : CW / 2, h); }
      else if (c === "▀") { flush(); block(p.colour, x, y, CW, LH / 2); }
      else { if (!run) start = col; run += c; }
      col++;
    }
    flush();
  }
  const one = (n) => +n.toFixed(1);
  for (const [colour, list] of shapes) {
    const d = list.map(([x, top, w, h]) => `M${one(x)} ${one(top)}h${one(w)}v${one(h)}h-${one(w)}z`).join("");
    svg += `<path d="${d}"${colour !== INK ? ` fill="${colour}"` : ""}/>`;
  }
  return svg;
}

function frame(cols, rows, body, label) {
  const W = num(PAD * 2 + cols * CW), H = num(TOP + PAD + rows * LH);
  return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${W} ${H}" width="${W}" height="${H}" role="img" aria-label="${esc(label)}">
<title>${esc(label)}</title>
<rect width="${W}" height="${H}" rx="10" fill="${BACK}"/>
<path d="M0 10a10 10 0 0 1 10-10h${num(W - 20)}a10 10 0 0 1 10 10v${TOP - 10}h-${W}z" fill="${BAR}"/>
<g fill="#3A3A3A"><circle cx="20" cy="20" r="5.5"/><circle cx="38" cy="20" r="5.5"/><circle cx="56" cy="20" r="5.5"/></g>
<text x="${num(W / 2)}" y="25" text-anchor="middle" fill="${DIM}" font-family="-apple-system, 'Segoe UI', Helvetica, Arial, sans-serif" font-size="13">${esc(title)}</text>
<g font-family="ui-monospace, SFMono-Regular, Menlo, Consolas, 'DejaVu Sans Mono', monospace" font-size="${FONT}" fill="${INK}">
${body}
</g>
</svg>
`;
}

if (mode === "still") {
  // Captured through `script`: drop its ^D and backspaces and the carriage returns, keep the colour codes.
  const text = readFileSync(file, "utf8").replace(/^(\^D|\x04)\x08*/, "").replace(/\r/g, "")
    .replace(/[\x00-\x09\x0b-\x1a\x1c-\x1f\x7f]/g, "").replace(/\n+$/, "");
  const lines = text.split("\n");
  const cols = Math.max(...lines.map((l) => l.replace(/\x1b\[[0-9;]*m/g, "").length));
  process.stdout.write(frame(cols, lines.length, lines.map(row).join("\n"), title));
} else {
  // Each frame holds only the rows that changed. A row's text is drawn once for every stretch it stays the same,
  // shown from its first frame to its last against one clock that starts again when the recording ends.
  const rec = JSON.parse(readFileSync(file, "utf8"));
  const total = rec.frames.length / rec.fps, open = new Array(rec.rows).fill(null), parts = [];
  const close = (r, end) => {
    const o = open[r]; if (!o) return;
    const svg = row(o.line, r);
    if (svg) {
      if (o.from === 0 && end === rec.frames.length) parts.push(svg);
      else parts.push(`<g display="none"><set attributeName="display" to="inline" begin="clk.begin+${num(o.from / rec.fps)}s" dur="${num((end - o.from) / rec.fps)}s"/>${svg}</g>`);
    }
    open[r] = null;
  };
  rec.frames.forEach((f, i) => {
    for (const [n, line] of Object.entries(f)) { close(+n, i); open[+n] = { line, from: i }; }
  });
  for (let r = 0; r < rec.rows; r++) close(r, rec.frames.length);
  const clock = `<rect width="0" height="0"><animate id="clk" attributeName="x" from="0" to="0" dur="${total}s" begin="0s;clk.end"/></rect>`;
  process.stdout.write(frame(rec.cols, rec.rows, clock + "\n" + parts.join("\n"), title));
}

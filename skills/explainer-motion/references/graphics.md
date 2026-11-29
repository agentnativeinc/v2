# Graphics kit

A clip is an HTML fragment. `engine/build.py` wraps it with the engine (`motion.js`, as `M`), the kit (`kit.js`, as `K`), the fonts, and every `_*.js` / `_*.css` beside it. `render.js` draws frame by frame with motion blur to ProRes 4444 with alpha. Every style is a pure function of `t`: no CSS transitions, no timers.

```html
<title>04 Spend and life expectancy</title>
<style>.num{font-weight:800;letter-spacing:-.03em}</style>
<script>
// local = cut - 28.8      ← write the offset; every time below is clip-local
const C = K.C;
K.backdrop(0, 880, null, null);                       // dark grid behind the top half
K.tag('Healthcare spending · % of GDP', 120, 330, C.hi, 0.3, 5.3);
const n = K.el('', K.box(620, 400, 340, null, {fontSize: '88px', color: C.a})); n.className = 'k num';
K.show(n, 1.6, 5.3, {from: 'up'});
K.count(n, 1.6, 0.9, 0, 18, (v) => v.toFixed(0) + '%');   // lands on "18 percent"
K.scene({T: 13.2});                                   // clip length; transparent background
</script>
```

## K

| call | does |
|---|---|
| `K.el(html, style, parent?)` | a positioned element. `K.box(x, y, w, h, extra)` builds the style; pass `parent` for content inside a card |
| `K.show(el, tin, tout, {from})` | entrance on a spring and a quicker exit. `from`: `up`, `depth` (flies in from behind, tilted), `left`, `right`, `pop`. `base` adds a transform such as `rotate(-4deg)` |
| `K.words(el, 'text with *highlight phrase*', times or t0, {hi, tout})` | kinetic words, one per spoken word; a `*phrase*` takes the highlight colour |
| `K.count(el, t0, dur, from, to, fmt)` | a number that counts up and lands at `t0 + dur` |
| `K.grow(el, t0, frac)` | a bar that springs to `frac` of its track |
| `K.draw(el, t0, dur)` | a line that draws across: strike-through, underline, connector |
| `K.focus(t0, t1)` | a 0→1→0 value, for highlighting and dimming |
| `K.backdrop(y0, y1, tin, tout)` | the dark grid band; use `(0, 880)` in a split and `(0, 1920)` under a pip |
| `K.tag(text, x, y, colour, tin, tout)` | mono caps label with a dot |
| `K.card(x, y, w, h, colour, html, {parent})` | glass card with a coloured edge and glow (class `card`) |
| `K.on(t => …)` | anything else, per frame |
| `K.scene({T, bg})` | finish the clip; `bg: null` (default) renders with alpha |
| `K.C`, `K.theme({...})` | colours: `a`, `b` (the two sides), `acc`, `hi`, `bad`, `ink`, `dim` |

`M` (motion.js) is there too: `M.S` (spring), `M.track` (many-target springs), `M.eo` / `M.eio` (easing), `M.icon(name, size, colour, stroke)`, `M.setText`. Its one-shape-and-cursor scene (`M.scene`) is still available for Product split interactions (`references/engine-api.md`).

## Patterns that read as high budget

- **Land on the word.** Elements enter 0–0.1 s before their word, never after the word ends. Numbers finish counting on the word.
- **Stagger.** Groups enter 80–250 ms apart in reading order. Two things never pop in on the same frame.
- **Depth.** Cards come from `depth` (perspective, tilt); text rises (`up`); stamps `pop`. Exits are about 40% shorter than entrances and never bounce.
- **Continuity.** When the speaker walks through parts, keep a header across clips (tabs, a numbered rail) and move the highlight. The same element in the same place across a cut feels like one shot.
- **Hierarchy.** One hero per frame (a number at 150–200 px, a title at 84–92 px), labels in mono at 22–30 px, nothing to be read under 28 px except labels. Five words at most per line.
- **Density.** The top half should never be one lonely line for more than ~2 s. Add the label, the unit, the comparison or the next step.
- **Facts.** Show only the numbers the speaker says. Where a visual needs filler (a price list), use skeleton bars and say so in the summary.

## Checking

`node $SKILL/engine/beats.js dist/NN.html sheet.png t1 t2 …` makes a sheet of stills. Look at the settled state of every beat and at one moment mid-entrance.

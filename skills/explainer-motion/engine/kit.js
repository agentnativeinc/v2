/* explainer kit: free-layout motion graphics on top of motion.js (M).
   Everything is a pure function of t, so render.js can draw any frame in any order.
   A clip calls K.* to make elements and register what they do over time, then K.scene({T}). */
(function () {
  const K = (window.K = {});
  const S = M.S, clamp = M.clamp, eo = M.eo;
  K.W = 1080; K.H = 1920;
  // Theme: change per channel in the clip or with K.theme({...}). Meaning, not decoration:
  // a = side A of a comparison, b = side B, acc = structure, hi = highlight, bad = warning.
  K.C = { ink: '#F5F5F7', dim: '#9A9AA6', faint: 'rgba(255,255,255,.08)', panel: 'rgba(16,17,24,.88)',
    a: '#F07A2B', b: '#2BB673', acc: '#8A6CF0', hi: '#F5D33F', bad: '#FF4D6D' };
  K.theme = (c) => Object.assign(K.C, c);
  // Safe area for 1080x1920 on TikTok, Reels and Shorts together: x 120..888 is fully safe;
  // the top 288 px are covered by the app's tabs. In a split, graphics live in y 300..860.
  K.TOP = { x: 60, y: 300, w: 960, h: 560 };

  const fns = [];
  K.on = (f) => { fns.push(f); return f; };
  let stage;
  const root = () => (stage = stage || document.getElementById('stage'));

  K.el = (html, style = {}, parent) => {
    const t = document.createElement('div');
    t.className = 'k';
    t.innerHTML = html;
    Object.assign(t.style, style);
    (parent || root()).appendChild(t);
    return t;
  };
  const px = (v) => (typeof v === 'number' ? v + 'px' : v);
  K.box = (x, y, w, h, extra = {}) => ({ left: px(x), top: px(y), width: px(w), height: h == null ? 'auto' : px(h), ...extra });

  // Entrance and exit. from: 'up' (rise), 'depth' (fly in from behind, tilted), 'left', 'right', 'pop'.
  // Arrivals ride a spring with a small overshoot; exits are quicker and never bounce.
  K.show = (el, tin, tout, o = {}) => {
    const from = o.from || 'up', base = o.base || '', dist = o.dist ?? 40;
    return K.on((t) => {
      const a = tin == null ? 1 : S(t - tin, o.w || 14, o.z || 0.8);
      const fade = tin == null ? 1 : eo((t - tin) / (o.fadeIn || 0.22));
      const b = tout == null ? 0 : eo((t - tout) / (o.out || 0.22));
      const op = fade * (1 - b);
      // visibility, not display: clips set display:flex/grid inline and must keep it
      if (op < 0.003) { el.style.visibility = 'hidden'; return; }
      el.style.visibility = '';
      el.style.opacity = op.toFixed(4);
      const blur = (1 - Math.min(1, a)) * 10 + b * 8;
      el.style.filter = blur > 0.05 ? `blur(${blur.toFixed(2)}px)` : 'none';
      const u = 1 - a;
      let tr = '';
      if (from === 'up') tr = `translateY(${(u * dist - b * dist * 0.5).toFixed(2)}px)`;
      if (from === 'left') tr = `translateX(${(-u * dist * 2).toFixed(2)}px)`;
      if (from === 'right') tr = `translateX(${(u * dist * 2).toFixed(2)}px)`;
      if (from === 'pop') tr = `scale(${(0.6 + 0.4 * a - 0.06 * b).toFixed(4)})`;
      if (from === 'depth') tr = `perspective(1400px) translateZ(${(-u * 420).toFixed(1)}px) rotateX(${(u * 28).toFixed(2)}deg) scale(${(1 - 0.04 * b).toFixed(4)})`;
      el.style.transform = tr + ' ' + base;
    });
  };

  // Words that land one by one: times is a list (one per word, put each on its spoken word) or
  // a start time with a stagger. Words wrapped in *stars* take the highlight colour.
  K.words = (el, text, times, o = {}) => {
    const ws = text.split(' ');
    let on = false; // *a highlighted phrase* can span words
    el.innerHTML = ws.map((w) => {
      const start = w.startsWith('*'), end = /\*[.,!?:;]?$/.test(w);
      const hi = on || start;
      on = (on || start) && !end;
      const clean = w.replace(/^\*/, '').replace(/\*([.,!?:;]?)$/, '$1');
      return `<span class="w" style="${hi ? `color:${o.hi || K.C.hi}` : ''}">${clean}</span>`;
    }).join(' ');
    const spans = [...el.querySelectorAll('.w')];
    spans.forEach((s, i) => {
      const tin = Array.isArray(times) ? times[Math.min(i, times.length - 1)] : times + i * (o.stagger ?? 0.08);
      K.show(s, tin, o.tout ?? null, { from: 'up', dist: o.dist ?? 26, out: 0.18 });
    });
    return el;
  };

  // A number that counts to its value: fmt(v) formats it. Lands on time t0+dur.
  K.count = (el, t0, dur, a, b, fmt = (v) => v.toFixed(0)) =>
    K.on((t) => M.setText(el, fmt(a + (b - a) * eo((t - t0) / dur))));

  // A bar that grows to frac of its track on a spring.
  K.grow = (el, t0, frac, prop = 'width', full = 100, unit = '%') =>
    K.on((t) => { el.style[prop] = (full * frac * clamp(S(t - t0, 10, 0.9), 0, 1.2)).toFixed(2) + unit; });

  // A line drawn across (strike-through, underline, connector): width from 0 to w.
  K.draw = (el, t0, dur = 0.35) => K.on((t) => { el.style.transform = `scaleX(${eo((t - t0) / dur).toFixed(4)})`; });

  // Highlight: a value 0..1 that springs on at t0 and off at t1 (for focus, glow, colour mixes).
  K.focus = (t0, t1) => (t) => clamp(S(t - t0, 12, 0.9)) * (t1 == null ? 1 : 1 - clamp(S(t - t1, 14, 1)));

  // Dark grid backdrop over a band of the frame (the graphics half of a split).
  K.backdrop = (y0, y1, tin, tout) => {
    const el = K.el('', K.box(0, y0, K.W, y1 - y0, { background: 'radial-gradient(120% 90% at 50% 40%, #171925 0%, #0B0B0D 70%)' }));
    K.el('', K.box(0, 0, K.W, y1 - y0, {
      backgroundImage: `linear-gradient(${K.C.faint} 1px, transparent 1px), linear-gradient(90deg, ${K.C.faint} 1px, transparent 1px)`,
      backgroundSize: '60px 60px', backgroundPosition: '30px 0',
      maskImage: 'radial-gradient(90% 80% at 50% 45%, #000 30%, transparent 100%)',
      WebkitMaskImage: 'radial-gradient(90% 80% at 50% 45%, #000 30%, transparent 100%)' }), el);
    K.on((t) => { el.style.opacity = (tin == null ? 1 : eo((t - tin) / 0.2)) * (tout == null ? 1 : 1 - eo((t - tout) / 0.2)); });
    return el;
  };

  // Mono label chip: "01 · THE SYSTEM"
  K.tag = (text, x, y, color, tin, tout) => {
    const el = K.el(`<i style="background:${color}"></i>${text}`, K.box(x, y, null, null), null);
    el.className = 'k tag';
    K.show(el, tin, tout, { from: 'left', dist: 14 });
    return el;
  };

  // Glass card with a coloured edge and a soft glow of the same colour.
  K.card = (x, y, w, h, color, html = '', o = {}) => {
    const el = K.el(html, K.box(x, y, w, h), o.parent);
    el.className = 'k card';
    el.style.setProperty('--c', color);
    return el;
  };

  K.scene = ({ T, bg = null }) => {
    const st = root();
    const W = K.W, H = K.H;
    st.style.width = W + 'px'; st.style.height = H + 'px';
    const wrap = document.getElementById('wrap');
    wrap.style.width = W + 'px'; wrap.style.height = H + 'px';
    st.style.background = bg || 'transparent';
    if (!bg) document.documentElement.classList.add('alpha');
    const seek = (t) => { for (const f of fns) f(t); };
    window.seek = seek; window.DURATION = T;
    const RENDER = location.search.includes('render');
    document.body.classList.add(RENDER ? 'render' : 'preview');
    seek(0);
    if (!RENDER) {
      const fit = () => { const k = Math.min(innerWidth / W, (innerHeight - 30) / H); wrap.style.transform = `translate(-50%,-50%) scale(${k})`; };
      fit(); addEventListener('resize', fit);
      const t0 = performance.now();
      const loop = () => { seek(((performance.now() - t0) / 1000) % (T + 0.8)); requestAnimationFrame(loop); };
      requestAnimationFrame(loop);
    }
  };
})();

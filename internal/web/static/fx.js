// Hiệu ứng dùng chung cho host.html và play.html: âm thanh, pháo giấy, rung, số chạy, giữ màn hình sáng.
// Không dùng thư viện hay file âm thanh nào: mọi tiếng đều được tổng hợp bằng Web Audio API.
'use strict';

const FX = (() => {
  const reducedMotion = matchMedia('(prefers-reduced-motion: reduce)').matches;

  // ---- Âm thanh ----

  const MUTE_KEY = 'dn-muted';
  let muted = localStorage.getItem(MUTE_KEY) === '1';
  let ctx = null;

  // Trình duyệt chỉ cho phát tiếng sau khi người dùng chạm/bấm vào trang ít nhất một lần.
  // Nên tạo (hoặc đánh thức) AudioContext ngay trong lần chạm đầu tiên.
  function unlock() {
    if (!ctx) {
      const AC = window.AudioContext || window.webkitAudioContext;
      if (!AC) return;
      ctx = new AC();
    }
    if (ctx.state === 'suspended') ctx.resume();
  }
  for (const ev of ['pointerdown', 'keydown', 'touchstart']) {
    addEventListener(ev, unlock, { capture: true, passive: true });
  }

  // tone phát một nốt: tần số (Hz), độ dài (giây), dạng sóng, âm lượng, độ trễ, trượt tới tần số khác.
  function tone(freq, dur, { type = 'sine', gain = 0.18, delay = 0, to = 0 } = {}) {
    const t = ctx.currentTime + delay;
    const osc = ctx.createOscillator();
    const amp = ctx.createGain();
    osc.type = type;
    osc.frequency.setValueAtTime(freq, t);
    if (to) osc.frequency.exponentialRampToValueAtTime(to, t + dur);
    // Lên âm lượng thật nhanh rồi tắt dần: tránh tiếng "tách" ở đầu và cuối nốt.
    amp.gain.setValueAtTime(0.0001, t);
    amp.gain.exponentialRampToValueAtTime(gain, t + 0.01);
    amp.gain.exponentialRampToValueAtTime(0.0001, t + dur);
    osc.connect(amp).connect(ctx.destination);
    osc.start(t);
    osc.stop(t + dur + 0.02);
  }

  const notes = (freqs, step, opts) => freqs.forEach((f, i) => tone(f, step * 1.6, { ...opts, delay: i * step }));

  const SOUNDS = {
    tap: () => tone(600, 0.07, { type: 'triangle', gain: 0.15 }),
    join: () => tone(520, 0.14, { type: 'triangle', to: 880 }),
    tick: () => tone(1000, 0.05, { type: 'square', gain: 0.05 }),
    count: () => tone(660, 0.16),
    go: () => notes([660, 990], 0.09, { gain: 0.2 }),
    correct: () => notes([523, 659, 784, 1047], 0.08, { type: 'triangle', gain: 0.18 }),
    wrong: () => tone(260, 0.4, { type: 'sawtooth', gain: 0.08, to: 130 }),
    reveal: () => notes([392, 523], 0.12, { type: 'triangle' }),
    fanfare: () => {
      notes([392, 523, 659], 0.12, { type: 'triangle', gain: 0.2 });
      tone(784, 0.7, { type: 'triangle', gain: 0.2, delay: 0.36 });
      tone(1047, 0.9, { type: 'sine', gain: 0.12, delay: 0.48 });
    },
  };

  function play(name) {
    if (muted || !ctx || ctx.state !== 'running') return;
    SOUNDS[name]?.();
  }

  // Nút loa: mọi phần tử có data-sound-toggle sẽ bật/tắt tiếng.
  function renderToggles() {
    for (const el of document.querySelectorAll('[data-sound-toggle]')) {
      el.textContent = muted ? '🔇' : '🔊';
      el.title = muted ? 'Bật âm thanh' : 'Tắt âm thanh';
      el.setAttribute('aria-pressed', String(!muted));
    }
  }
  document.addEventListener('click', (e) => {
    if (!e.target.closest('[data-sound-toggle]')) return;
    muted = !muted;
    localStorage.setItem(MUTE_KEY, muted ? '1' : '0');
    renderToggles();
    play('tap');
  });
  renderToggles();

  // ---- Rung (chỉ có trên Android; iPhone bỏ qua) ----
  // Không phụ thuộc nút loa: tắt tiếng trong lớp học nhưng vẫn muốn cảm nhận được đúng/sai.

  function vibrate(pattern) {
    if (navigator.vibrate) navigator.vibrate(pattern);
  }

  // ---- Pháo giấy ----

  const COLORS = ['#e8590c', '#1c7ed6', '#2f9e44', '#9c36b5', '#f59f00', '#e64980'];

  function confetti({ count = 140, duration = 2800 } = {}) {
    if (reducedMotion) return;
    const canvas = document.createElement('canvas');
    canvas.className = 'confetti';
    document.body.append(canvas);
    const dpr = window.devicePixelRatio || 1;
    const w = innerWidth;
    const h = innerHeight;
    canvas.width = w * dpr;
    canvas.height = h * dpr;
    const g = canvas.getContext('2d');
    g.scale(dpr, dpr);

    // Bắn từ hai góc dưới lên, chếch vào giữa.
    const parts = Array.from({ length: count }, (_, i) => {
      const left = i % 2 === 0;
      const angle = (left ? -60 : -120) + (Math.random() - 0.5) * 40;
      const speed = 9 + Math.random() * 9;
      return {
        x: left ? 0 : w,
        y: h * 0.85,
        vx: Math.cos((angle * Math.PI) / 180) * speed,
        vy: Math.sin((angle * Math.PI) / 180) * speed,
        size: 6 + Math.random() * 6,
        rot: Math.random() * Math.PI,
        spin: (Math.random() - 0.5) * 0.3,
        color: COLORS[i % COLORS.length],
      };
    });

    const start = performance.now();
    const frame = (now) => {
      const t = now - start;
      g.clearRect(0, 0, w, h);
      g.globalAlpha = Math.min(1, (duration - t) / 600); // mờ dần ở cuối
      for (const p of parts) {
        p.vy += 0.35; // trọng lực
        p.vx *= 0.99; // lực cản không khí
        p.x += p.vx;
        p.y += p.vy;
        p.rot += p.spin;
        g.save();
        g.translate(p.x, p.y);
        g.rotate(p.rot);
        g.fillStyle = p.color;
        g.fillRect(-p.size / 2, -p.size / 4, p.size, p.size / 2);
        g.restore();
      }
      if (t < duration) requestAnimationFrame(frame);
      else canvas.remove();
    };
    requestAnimationFrame(frame);
  }

  // ---- Số chạy từ "from" tới "to" ----

  function countUp(el, from, to, { ms = 800, prefix = '' } = {}) {
    if (reducedMotion || from === to) {
      el.textContent = prefix + to;
      return;
    }
    const start = performance.now();
    const step = (now) => {
      const k = Math.min(1, (now - start) / ms);
      const eased = 1 - (1 - k) ** 3; // nhanh lúc đầu, chậm dần lúc cuối
      el.textContent = prefix + Math.round(from + (to - from) * eased);
      if (k < 1) requestAnimationFrame(step);
    };
    requestAnimationFrame(step);
  }

  // ---- Giữ màn hình luôn sáng trong lúc chơi ----
  // Điện thoại tắt màn hình là mất kết nối WebSocket; Wake Lock API giữ màn hình sáng.
  // Khi người dùng chuyển tab, trình duyệt tự nhả khoá, nên phải xin lại lúc quay về.

  let wantAwake = false;
  let lock = null;

  async function keepAwake(on = true) {
    wantAwake = on;
    if (!('wakeLock' in navigator)) return;
    try {
      if (on && !lock && document.visibilityState === 'visible') {
        lock = await navigator.wakeLock.request('screen');
        lock.addEventListener('release', () => { lock = null; });
      } else if (!on && lock) {
        await lock.release();
      }
    } catch {
      // Trình duyệt từ chối (pin yếu, trang không phải HTTPS...): bỏ qua, game vẫn chạy.
    }
  }
  document.addEventListener('visibilitychange', () => {
    if (wantAwake && document.visibilityState === 'visible') keepAwake(true);
  });

  // ---- Toàn màn hình (cho màn chiếu) ----

  function toggleFullscreen() {
    if (document.fullscreenElement) document.exitFullscreen();
    else document.documentElement.requestFullscreen?.().catch(() => {});
  }

  return { play, vibrate, confetti, countUp, keepAwake, toggleFullscreen, reducedMotion };
})();

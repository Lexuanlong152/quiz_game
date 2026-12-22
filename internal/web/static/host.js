// Trang chủ phòng: tạo phòng, quản lý người chơi, điều khiển vòng chơi trên màn hình lớn.
'use strict';

const $ = (id) => document.getElementById(id);
const ROOM_KEY = 'dn-host-room'; // {code, token} lưu trong sessionStorage
const LETTERS = ['A', 'B', 'C', 'D'];

let ws = null;
let room = null;
let stopped = false;
let retries = 0;
let state = 'lobby';
let players = [];
let lobbySeen = false;
let prevRanks = new Map(); // id -> hạng ở lần công bố trước, để hiện mũi tên lên/xuống hạng

init();

async function init() {
  // Tải lại trang khi đang mở phòng: kết nối lại phòng cũ nếu nó còn.
  const saved = JSON.parse(sessionStorage.getItem(ROOM_KEY) || 'null');
  if (saved) {
    const res = await fetch('/api/v1/rooms/' + saved.code);
    if (res.ok) {
      room = saved;
      openRoom((await res.json()).join_url);
      return;
    }
    sessionStorage.removeItem(ROOM_KEY);
  }
  loadQuizSets();
}

async function loadQuizSets() {
  const select = $('quiz-set');
  try {
    const res = await fetch('/api/v1/quiz-sets');
    const sets = await res.json();
    const usable = sets.filter((s) => s.question_count > 0);
    if (usable.length === 0) {
      select.replaceChildren(new Option('Chưa có bộ câu hỏi nào, chạy go run ./cmd/seed', ''));
      return;
    }
    select.replaceChildren(
      new Option('🎲 Ngẫu nhiên (trộn tất cả các bộ)', 'random'),
      ...usable.map((s) => new Option(`${s.title} (${s.question_count} câu)`, s.id)),
    );
  } catch {
    $('setup-error').textContent = 'Không tải được danh sách bộ câu hỏi.';
  }
}

// ---- Nút bấm ----

$('create-form').addEventListener('submit', async (e) => {
  e.preventDefault();
  $('create-btn').disabled = true;
  $('setup-error').textContent = '';
  const choice = $('quiz-set').value;
  const res = await fetch('/api/v1/rooms', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(choice === 'random' ? { random: true } : { quiz_set_id: Number(choice) }),
  });
  const body = await res.json();
  $('create-btn').disabled = false;
  if (!res.ok) {
    $('setup-error').textContent = body.error || 'Không tạo được phòng.';
    return;
  }
  room = { code: body.code, token: body.host_token };
  sessionStorage.setItem(ROOM_KEY, JSON.stringify(room));
  openRoom(body.join_url);
});

$('start').addEventListener('click', () => {
  $('room-error').textContent = '';
  send({ type: 'start' });
});
$('next').addEventListener('click', () => send({ type: 'next' }));
$('play-again').addEventListener('click', () => send({ type: 'play_again' }));
$('fullscreen').addEventListener('click', () => FX.toggleFullscreen());
for (const id of ['close-room', 'close-room-2']) {
  $(id).addEventListener('click', () => {
    if (confirm('Đóng phòng? Mọi người chơi sẽ bị ngắt kết nối.')) send({ type: 'close_room' });
  });
}

// ---- Kết nối ----

function openRoom(joinURL) {
  const url = new URL(joinURL);
  // Hiện link ngắn gọn (bỏ "http://"), còn mã phòng đã hiện riêng bằng chữ to.
  $('join-link').href = url.href;
  $('join-link').textContent = url.host + url.pathname;
  $('room-code').textContent = room.code;
  // Server vẽ mã QR từ đúng link này. Thêm "?t=" để trình duyệt không dùng ảnh cũ.
  $('qr').src = `/api/v1/rooms/${room.code}/qr.svg?t=${Date.now()}`;
  showLanHint(url);
  show('room-view');
  stopped = false;
  connect();
}

// Nhắc những lỗi hay gặp khi chơi trong mạng LAN.
function showLanHint(url) {
  const local = ['localhost', '127.0.0.1', '[::1]'];
  const hint = $('lan-hint');
  if (local.includes(url.hostname)) {
    // Server không tìm được IP LAN (máy không nối mạng?): điện thoại sẽ không vào được.
    hint.innerHTML = 'Không tìm thấy địa chỉ mạng LAN của máy này, điện thoại sẽ không vào được <strong>localhost</strong>. ' +
      'Hãy nối wifi rồi mở lại trang, hoặc mở bằng IP của máy (xem bằng lệnh <code>ipconfig</code>).';
    hint.hidden = false;
  } else if (local.includes(location.hostname)) {
    hint.textContent = 'Điện thoại cần dùng chung wifi với máy này. Nếu quét mã mà không vào được, ' +
      'hãy cho phép chương trình qua Windows Firewall (mạng Private).';
    hint.hidden = false;
  } else {
    hint.hidden = true;
  }
}

function connect() {
  const proto = location.protocol === 'https:' ? 'wss:' : 'ws:';
  ws = new WebSocket(`${proto}//${location.host}/ws/rooms/${room.code}`);
  ws.onopen = () => send({ type: 'hello', data: { role: 'host', token: room.token } });
  ws.onmessage = (ev) => handle(JSON.parse(ev.data));
  ws.onclose = () => {
    if (stopped) return;
    setStatus('Mất kết nối, đang kết nối lại…', false);
    const delay = Math.min(1000 * 2 ** retries, 10000);
    retries++;
    setTimeout(reconnect, delay);
  };
}

async function reconnect() {
  try {
    const res = await fetch('/api/v1/rooms/' + room.code);
    if (res.status === 404) {
      stopped = true;
      sessionStorage.removeItem(ROOM_KEY);
      alert('Phòng đã đóng (quá lâu không có ai kết nối, hoặc server đã khởi động lại).');
      location.reload();
      return;
    }
  } catch {
    // Server chưa trả lời: cứ thử kết nối, onclose sẽ hẹn lần sau.
  }
  connect();
}

function send(msg) {
  if (ws && ws.readyState === WebSocket.OPEN) ws.send(JSON.stringify(msg));
}

// ---- Xử lý message từ server ----

function handle(msg) {
  const d = msg.data;
  switch (msg.type) {
    case 'welcome':
      retries = 0;
      setStatus('Đang chờ người chơi vào phòng…', true);
      break;
    case 'lobby':
      onLobby(d);
      break;
    case 'starting':
      onStarting(d);
      break;
    case 'question':
      onQuestion(d);
      break;
    case 'reveal':
      onReveal(d);
      break;
    case 'game_over':
      onGameOver(d);
      break;
    case 'replaced':
      stopped = true;
      setStatus('Phòng đang được mở ở tab khác.', false);
      break;
    case 'room_closed':
      stopped = true;
      sessionStorage.removeItem(ROOM_KEY);
      alert('Phòng đã đóng.');
      location.reload();
      break;
    case 'error':
      onError(d);
      break;
  }
}

function onLobby(d) {
  // Có người mới vào phòng chờ: phát tiếng "pop". Lần đầu nhận danh sách (vừa tải trang) thì không.
  const known = new Set(players.map((p) => p.id));
  if (lobbySeen && d.state === 'lobby' && d.players.some((p) => !known.has(p.id))) FX.play('join');
  lobbySeen = true;

  state = d.state;
  players = d.players;
  $('set-title').textContent = d.quiz_set.title;
  $('question-count').textContent = d.quiz_set.question_count;
  $('count').textContent = players.length;
  $('start').disabled = !players.some((p) => p.connected);
  renderPlayers(known);

  if (state === 'question') {
    const online = players.filter((p) => p.connected);
    $('q-answered').textContent = `${online.filter((p) => p.answered).length}/${online.length} đã trả lời`;
  }
  if (state === 'lobby') {
    stopTimer();
    prevRanks = new Map();
    show('room-view');
  }
}

function onStarting(d) {
  show('game-view');
  showBox('starting-box');
  $('q-progress').textContent = `${d.question_count} câu hỏi`;
  $('q-answered').textContent = '';
  $('q-timer').textContent = '';
  prevRanks = new Map();
  runTimer(d.remaining_ms, d.remaining_ms, {
    bar: $('q-bar'),
    num: $('start-count'),
    onSecond: () => {
      FX.play('count');
      bump($('start-count'));
    },
  });
  $('next').hidden = true;
}

function onQuestion(d) {
  show('game-view');
  showBox('question-box');
  $('q-progress').textContent = `Câu ${d.index + 1}/${d.total}`;
  $('q-text').textContent = d.text;
  $('q-choices').replaceChildren(...d.choices.map((text, i) => choiceEl(i, text)));
  if (d.remaining_ms > d.time_limit * 1000 - 500) FX.play('go'); // không phát lại khi kết nối lại giữa câu
  runTimer(d.remaining_ms, d.time_limit * 1000, {
    bar: $('q-bar'),
    num: $('q-timer'),
    onSecond: (s) => { if (s <= 5) FX.play('tick'); },
  });
  $('next').hidden = false;
  $('next').textContent = 'Công bố đáp án';
}

function onReveal(d) {
  stopTimer();
  FX.play('reveal');
  show('game-view');
  // Giữ câu hỏi trên màn hình, đánh dấu đáp án đúng và số người chọn mỗi đáp án.
  $('question-box').hidden = false;
  $('reveal-box').hidden = false;
  $('starting-box').hidden = true;
  $('q-progress').textContent = `Câu ${d.index + 1}/${d.total}`;
  $('q-text').textContent = d.text;
  $('q-timer').textContent = '';
  $('q-answered').textContent = '';
  $('q-bar').style.transform = 'scaleX(0)';
  $('q-bar-box').classList.remove('low');
  const total = d.counts.reduce((a, b) => a + b, 0);
  $('q-choices').replaceChildren(...d.choices.map((text, i) => {
    const el = choiceEl(i, text);
    el.classList.add(i === d.correct ? 'correct' : 'dim');
    // Thanh mờ phía sau cho biết bao nhiêu phần trăm người chọn đáp án này.
    const bar = document.createElement('span');
    bar.className = 'share';
    bar.style.transform = `scaleX(${total ? d.counts[i] / total : 0})`;
    const count = document.createElement('span');
    count.className = 'count';
    count.textContent = d.counts[i];
    el.append(bar, count);
    return el;
  }));
  $('reveal-ranking').replaceChildren(...d.leaderboard.slice(0, 5).map((e, i) => {
    const li = rankingRow(e);
    li.style.animationDelay = `${i * 80}ms`;
    return li;
  }));
  prevRanks = new Map(d.leaderboard.map((e) => [e.id, e.rank]));
  // Server tự chuyển sau remaining_ms; nút vẫn bấm được để chuyển ngay, kèm số giây đếm ngược.
  const label = d.is_last ? 'Xem kết quả chung cuộc' : 'Câu tiếp theo';
  $('next').hidden = false;
  $('next').textContent = label;
  if (d.remaining_ms > 0) {
    runTimer(d.remaining_ms, d.remaining_ms, {
      bar: $('q-bar'),
      warn: false,
      onSecond: (s) => { $('next').textContent = `${label} (${s})`; },
    });
  }
}

function onGameOver(d) {
  stopTimer();
  show('over-view');
  const top = d.leaderboard;
  // Bục nhận giải: hạng 2 bên trái, hạng 1 ở giữa, hạng 3 bên phải.
  // Dâng lên lần lượt hạng 3 → 2 → 1 (thứ tự xuất hiện đặt bằng animation-delay trong CSS).
  const order = [[top[1], 'p2', 2], [top[0], 'p1', 1], [top[2], 'p3', 3]];
  $('podium').replaceChildren(...order.filter(([p]) => p).map(([p, cls, place]) => {
    const step = document.createElement('div');
    step.className = 'step ' + cls;
    const who = document.createElement('div');
    who.className = 'who';
    who.textContent = p.nickname;
    const pts = document.createElement('div');
    pts.className = 'pts';
    pts.textContent = p.score + ' điểm';
    const block = document.createElement('div');
    block.className = 'block';
    block.textContent = place;
    step.append(who, pts, block);
    return step;
  }));
  $('final-ranking').replaceChildren(...top.map(rankingRow));
  // Pháo giấy + kèn đúng lúc hạng 1 hiện ra.
  setTimeout(() => {
    FX.play('fanfare');
    FX.confetti({ count: 220, duration: 3500 });
  }, FX.reducedMotion ? 0 : 1300);
}

function onError(d) {
  if (d.code === 'bad_token' || d.code === 'room_closed') {
    stopped = true;
    sessionStorage.removeItem(ROOM_KEY);
    location.reload();
  } else if (d.code === 'no_players') {
    $('room-error').textContent = 'Cần ít nhất một người chơi đang kết nối.';
  } else {
    console.warn('server error', d);
  }
}

// ---- Vẽ giao diện ----

function renderPlayers(known) {
  const list = $('players');
  if (players.length === 0) {
    const li = document.createElement('li');
    li.className = 'empty';
    li.textContent = 'Chưa có ai… Quét mã QR để vào nhé!';
    list.replaceChildren(li);
    return;
  }
  list.replaceChildren(...players.map((p) => {
    const li = document.createElement('li');
    if (!p.connected) li.classList.add('offline');
    if (!known.has(p.id)) li.classList.add('new'); // chỉ người mới vào mới có hiệu ứng "nảy"
    li.title = p.connected ? '' : 'Đang mất kết nối';

    const name = document.createElement('span');
    name.className = 'name';
    name.textContent = p.nickname; // textContent: tránh chèn mã độc qua tên

    const kick = document.createElement('button');
    kick.className = 'kick';
    kick.textContent = '×';
    kick.title = 'Mời ' + p.nickname + ' ra khỏi phòng';
    kick.onclick = () => send({ type: 'kick', data: { player_id: p.id } });

    li.append(name, kick);
    return li;
  }));
}

function choiceEl(i, text) {
  const el = document.createElement('div');
  el.className = 'choice c' + i;
  el.style.animationDelay = `${i * 70}ms`;
  const letter = document.createElement('span');
  letter.className = 'letter';
  letter.textContent = LETTERS[i];
  const label = document.createElement('span');
  label.className = 'label';
  label.textContent = text;
  el.append(letter, label);
  return el;
}

function rankingRow(e) {
  const li = document.createElement('li');
  const rank = document.createElement('span');
  rank.className = 'rank';
  rank.textContent = '#' + e.rank;
  const name = document.createElement('span');
  name.className = 'name';
  name.textContent = e.nickname;
  li.append(rank, name);

  // Mũi tên lên/xuống hạng so với lần công bố trước.
  const before = prevRanks.get(e.id);
  if (before && before !== e.rank) {
    const move = document.createElement('span');
    move.className = 'move ' + (e.rank < before ? 'up' : 'down');
    move.textContent = (e.rank < before ? '▲' : '▼') + Math.abs(before - e.rank);
    li.append(move);
  }

  const score = document.createElement('span');
  score.className = 'score';
  score.textContent = e.score;
  li.append(score);
  return li;
}

function bump(el) {
  el.classList.remove('bump');
  void el.offsetWidth; // ép trình duyệt vẽ lại để animation chạy lại từ đầu
  el.classList.add('bump');
}

function show(id) {
  for (const v of ['setup-view', 'room-view', 'game-view', 'over-view']) $(v).hidden = v !== id;
}

function showBox(id) {
  for (const b of ['starting-box', 'question-box', 'reveal-box']) $(b).hidden = b !== id;
}

function setStatus(text, ok) {
  $('status').textContent = text;
  $('status-dot').classList.toggle('off', !ok);
}

// ---- Đồng hồ đếm ngược ----

let timerFrame = 0;

// runTimer chạy thanh thời gian và con số giây còn lại.
// onSecond(s) được gọi mỗi khi số giây hiển thị đổi (để phát tiếng tích tắc).
// warn: tô đỏ thanh thời gian ở 5 giây cuối (tắt khi chỉ đếm ngược chờ câu tiếp theo).
function runTimer(remainingMs, totalMs, { bar, num, onSecond, warn = true } = {}) {
  cancelAnimationFrame(timerFrame);
  const end = performance.now() + remainingMs;
  let shown = -1;
  const tick = () => {
    const left = Math.max(0, end - performance.now());
    const secs = Math.ceil(left / 1000);
    if (bar) bar.style.transform = `scaleX(${totalMs > 0 ? left / totalMs : 0})`;
    if (secs !== shown) {
      shown = secs;
      if (num) num.textContent = secs;
      $('q-bar-box').classList.toggle('low', warn && secs <= 5 && totalMs > 5000);
      if (secs > 0 && onSecond) onSecond(secs);
    }
    if (left > 0) timerFrame = requestAnimationFrame(tick);
  };
  tick();
}

function stopTimer() {
  cancelAnimationFrame(timerFrame);
}

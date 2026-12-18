// Trang người chơi: vào phòng, trả lời câu hỏi trên điện thoại, xem điểm.
'use strict';

const $ = (id) => document.getElementById(id);
const params = new URLSearchParams(location.search);
const LETTERS = ['A', 'B', 'C', 'D'];
const VIEWS = ['join-view', 'lobby-view', 'starting-view', 'question-view', 'waiting-view', 'result-view', 'over-view', 'end-view'];

const ERRORS = {
  nickname_taken: 'Tên này đã có người dùng, chọn tên khác nhé.',
  nickname_invalid: 'Tên phải từ 1 đến 20 ký tự.',
  room_full: 'Phòng đã đầy.',
  game_started: 'Trò chơi đã bắt đầu, không vào được nữa.',
  room_closed: 'Phòng đã đóng.',
};

let ws = null;
let code = '';
let nickname = '';
let myId = 0;
let joined = false;  // đã vào phòng thành công ít nhất một lần
let stopped = false; // không tự kết nối lại nữa
let retries = 0;
let question = null; // câu hỏi đang hiện
let lastReveal = null;
let lastRank = 0;    // hạng sau câu trước, để hiện "lên 2 hạng"

// Token lưu trong sessionStorage: mỗi tab là một người chơi; tải lại trang vẫn là người cũ.
const tokenKey = (c) => 'dn-player-token:' + c;

$('code').value = params.get('code') || '';
$('nickname').value = localStorage.getItem('dn-nickname') || '';
// Quét mã QR là đã có sẵn mã phòng: chỉ cần nhập tên.
if ($('code').value) $('nickname').focus();

// ---- Vào phòng ----

$('join-form').addEventListener('submit', async (e) => {
  e.preventDefault();
  code = $('code').value.trim();
  nickname = $('nickname').value.trim();
  localStorage.setItem('dn-nickname', nickname);
  $('join-error').textContent = '';
  $('join-btn').disabled = true;

  // Kiểm tra phòng trước, vì WebSocket không cho biết lý do khi server trả 404.
  const res = await fetch('/api/v1/rooms/' + encodeURIComponent(code));
  if (!res.ok) {
    $('join-error').textContent = 'Không tìm thấy phòng ' + code + '.';
    $('join-btn').disabled = false;
    return;
  }
  stopped = false;
  connect();
});

$('leave').addEventListener('click', () => {
  stopped = true;
  sessionStorage.removeItem(tokenKey(code));
  send({ type: 'leave' });
  ws && ws.close();
  location.href = '/';
});

// Tải lại trang khi đang trong phòng: tự vào lại bằng token.
if (params.get('code') && sessionStorage.getItem(tokenKey(params.get('code')))) {
  code = params.get('code');
  connect();
}

function connect() {
  const proto = location.protocol === 'https:' ? 'wss:' : 'ws:';
  ws = new WebSocket(`${proto}//${location.host}/ws/rooms/${encodeURIComponent(code)}`);

  ws.onopen = () => send({
    type: 'hello',
    data: { role: 'player', nickname, token: sessionStorage.getItem(tokenKey(code)) || '' },
  });
  ws.onmessage = (ev) => handle(JSON.parse(ev.data));
  ws.onclose = () => {
    if (stopped) return;
    if (!joined) {
      $('join-btn').disabled = false;
      if (!$('join-error').textContent) $('join-error').textContent = 'Không kết nối được, thử lại nhé.';
      return;
    }
    // Mất kết nối giữa chừng (tắt màn hình, đổi wifi...): thử lại, chờ lâu dần.
    setStatus('Mất kết nối, đang kết nối lại…', false);
    const delay = Math.min(1000 * 2 ** retries, 10000);
    retries++;
    setTimeout(reconnect, delay);
  };
}

async function reconnect() {
  try {
    const res = await fetch('/api/v1/rooms/' + encodeURIComponent(code));
    if (res.status === 404) {
      end('Phòng đã đóng', 'Phòng không còn tồn tại.');
      return;
    }
  } catch {
    // Server chưa trả lời (mất mạng): cứ thử kết nối, onclose sẽ hẹn lần sau.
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
      sessionStorage.setItem(tokenKey(code), d.token);
      myId = d.player_id;
      joined = true;
      retries = 0;
      $('me').textContent = d.nickname;
      $('me-tag').textContent = d.nickname;
      $('me-tag').hidden = false;
      history.replaceState(null, '', '/play.html?code=' + encodeURIComponent(code));
      FX.keepAwake(true); // tắt màn hình là mất kết nối, nên giữ màn hình sáng trong lúc chơi
      break;

    case 'lobby':
      onLobby(d);
      break;

    case 'starting':
      stopTimer();
      lastRank = 0;
      $('start-total').textContent = d.question_count;
      runTimer(d.remaining_ms, d.remaining_ms, { num: $('start-count'), onSecond: () => bump($('start-count')) });
      show('starting-view');
      break;

    case 'question':
      onQuestion(d);
      break;

    case 'answer_ack':
      break; // đã hiện màn hình chờ ngay khi bấm

    case 'reveal':
      stopTimer();
      lastReveal = d;
      showNextCountdown(d);
      break; // màn hình kết quả hiện khi nhận "answer_result" ngay sau đó

    case 'answer_result':
      onResult(d);
      break;

    case 'game_over':
      onGameOver(d);
      break;

    case 'error':
      if (!joined) {
        stopped = true;
        $('join-error').textContent = ERRORS[d.code] || d.message;
        $('join-btn').disabled = false;
        show('join-view');
      } else {
        console.warn('server error', d);
      }
      break;

    case 'kicked':
      end('Bạn đã được mời ra khỏi phòng', 'Chủ phòng đã xoá bạn khỏi danh sách người chơi.');
      break;

    case 'replaced':
      end('Bạn đã mở phòng ở nơi khác', 'Phòng này đang được mở ở một tab hoặc thiết bị khác.');
      break;

    case 'room_closed':
      end('Phòng đã đóng', 'Cảm ơn bạn đã tham gia!');
      break;
  }
}

function onLobby(d) {
  $('room-code').textContent = d.code;
  $('set-title').textContent = d.quiz_set.title;
  $('count').textContent = d.players.length;
  if (d.host_connected) setStatus('Đang chờ chủ phòng bắt đầu…', true);
  else setStatus('Chủ phòng đang mất kết nối…', false);

  $('players').replaceChildren(...d.players.map((p) => {
    const li = document.createElement('li');
    if (p.id === myId) li.classList.add('me');
    if (!p.connected) li.classList.add('offline');
    li.append(span('name', p.nickname)); // textContent bên trong span(): tránh chèn mã độc qua tên
    return li;
  }));

  if (d.state === 'lobby') {
    stopTimer();
    lastRank = 0;
    show('lobby-view');
  }
}

function onQuestion(d) {
  question = d;
  if (d.your_answer !== null) {
    showWaiting(d.your_answer); // vào lại sau khi đã trả lời
    return;
  }
  $('q-progress').textContent = `Câu ${d.index + 1}/${d.total}`;
  $('q-text').textContent = d.text;
  $('q-choices').replaceChildren(...d.choices.map((text, i) => {
    const btn = document.createElement('button');
    btn.className = 'choice c' + i;
    btn.style.animationDelay = `${i * 60}ms`;
    btn.append(span('letter', LETTERS[i]), span('label', text));
    btn.onclick = () => answer(i);
    return btn;
  }));
  runTimer(d.remaining_ms, d.time_limit * 1000, {
    bar: $('q-bar'),
    num: $('q-timer'),
    onDone: () => showWaiting(null),
  });
  show('question-view');
}

function answer(choice) {
  FX.play('tap');
  FX.vibrate(15);
  send({ type: 'answer', data: { question_index: question.index, choice } });
  showWaiting(choice);
}

function showWaiting(choice) {
  stopTimer();
  $('wait-progress').textContent = question ? `Câu ${question.index + 1}/${question.total}` : '';
  if (choice === null) {
    $('wait-title').textContent = 'Hết giờ! ⏰';
    $('wait-choice').replaceChildren();
  } else {
    $('wait-title').textContent = 'Bạn đã chọn';
    const el = document.createElement('div');
    el.className = 'choice c' + choice;
    el.append(span('letter', LETTERS[choice]), span('label', question.choices[choice]));
    $('wait-choice').replaceChildren(el);
  }
  show('waiting-view');
}

function onResult(d) {
  const box = $('result-box');
  box.classList.toggle('ok', d.correct);
  box.classList.toggle('bad', !d.correct);
  if (d.correct) {
    $('r-icon').textContent = '🎉';
    $('r-title').textContent = 'Chính xác!';
    FX.play('correct');
    FX.vibrate([40, 60, 40]);
    FX.confetti({ count: 90, duration: 2200 });
  } else {
    $('r-icon').textContent = d.answered ? '😅' : '⏰';
    $('r-title').textContent = d.answered ? 'Chưa đúng rồi' : 'Bạn chưa trả lời';
    FX.play('wrong');
    FX.vibrate(250);
    shake(box);
  }
  FX.countUp($('r-points'), 0, d.points, { prefix: '+' });
  FX.countUp($('r-score'), d.score - d.points, d.score, { ms: 1000 });

  if (lastReveal) {
    const i = lastReveal.correct;
    $('r-correct').textContent = `Đáp án: ${LETTERS[i]}. ${lastReveal.choices[i]}`;
  }

  $('r-rank').textContent = '#' + d.rank;
  const move = $('r-move');
  if (lastRank && lastRank !== d.rank) {
    const up = d.rank < lastRank;
    move.textContent = (up ? '▲' : '▼') + Math.abs(lastRank - d.rank);
    move.className = 'move ' + (up ? 'up' : 'down');
  } else {
    move.textContent = '';
    move.className = 'move';
  }
  lastRank = d.rank;
  show('result-view');
}

// showNextCountdown hiện "Câu tiếp theo sau N giây" dưới kết quả, nếu server sẽ tự chuyển câu.
function showNextCountdown(d) {
  const el = $('r-next');
  el.textContent = '';
  if (!(d.remaining_ms > 0)) return;
  const label = d.is_last ? 'Kết quả chung cuộc' : 'Câu tiếp theo';
  runTimer(d.remaining_ms, d.remaining_ms, {
    onSecond: (s) => { el.textContent = `${label} sau ${s} giây`; },
  });
}

function onGameOver(d) {
  stopTimer();
  const me = d.leaderboard.find((e) => e.id === myId);
  const medals = { 1: '🥇', 2: '🥈', 3: '🥉' };
  $('o-icon').textContent = (me && medals[me.rank]) || '🏁';
  $('o-title').textContent = me ? `Hạng ${me.rank}/${d.leaderboard.length}` : 'Kết thúc!';
  $('o-score').textContent = me ? me.score + ' điểm' : '';
  $('o-ranking').replaceChildren(...d.leaderboard.slice(0, 10).map((e) => {
    const li = document.createElement('li');
    if (e.id === myId) li.classList.add('me');
    li.append(span('rank', '#' + e.rank), span('name', e.nickname), span('score', e.score));
    return li;
  }));
  show('over-view');

  if (me && me.rank <= 3) {
    FX.play('fanfare');
    FX.vibrate([60, 40, 60, 40, 120]);
    FX.confetti({ count: 180, duration: 3500 });
  } else {
    FX.play('reveal');
  }
}

// ---- Tiện ích ----

function span(cls, text) {
  const s = document.createElement('span');
  s.className = cls;
  s.textContent = text;
  return s;
}

function setStatus(text, ok) {
  $('status').textContent = text;
  $('status-dot').classList.toggle('off', !ok);
}

function end(title, text) {
  stopped = true;
  stopTimer();
  FX.keepAwake(false);
  sessionStorage.removeItem(tokenKey(code));
  $('end-title').textContent = title;
  $('end-text').textContent = text;
  show('end-view');
}

// Chạy lại một animation CSS trên phần tử (gỡ class, ép vẽ lại, gắn lại).
function restartAnimation(el, cls) {
  el.classList.remove(cls);
  void el.offsetWidth;
  el.classList.add(cls);
}
const bump = (el) => restartAnimation(el, 'bump');
const shake = (el) => restartAnimation(el, 'shake');

function show(id) {
  for (const v of VIEWS) $(v).hidden = v !== id;
  window.scrollTo(0, 0);
}

// ---- Đồng hồ đếm ngược ----

let timerFrame = 0;

function runTimer(remainingMs, totalMs, { bar, num, onSecond, onDone } = {}) {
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
      if (bar) $('q-bar-box').classList.toggle('low', secs <= 5);
      if (secs > 0 && onSecond) onSecond(secs);
    }
    if (left > 0) timerFrame = requestAnimationFrame(tick);
    else if (onDone) onDone();
  };
  tick();
}

function stopTimer() {
  cancelAnimationFrame(timerFrame);
}

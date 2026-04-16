function formatDateTime(isoStr) {
  if (!isoStr) return '';
  const d = new Date(isoStr);
  if (isNaN(d)) return '';
  const months = ['Jan','Feb','Mar','Apr','May','Jun','Jul','Aug','Sep','Oct','Nov','Dec'];
  return months[d.getMonth()] + ' ' + d.getDate() + ', ' + String(d.getHours()).padStart(2,'0') + ':' + String(d.getMinutes()).padStart(2,'0');
}

function fmtDur(totalSec) {
  if (!totalSec || totalSec <= 0) return '0s';
  const h = Math.floor(totalSec / 3600);
  const m = Math.floor((totalSec % 3600) / 60);
  const s = totalSec % 60;
  if (h > 0) return h + 'h ' + m + 'm';
  if (m > 0) return m + 'm ' + (s > 0 ? s + 's' : '');
  return s + 's';
}

function fmtHMS(totalSec) {
  if (totalSec < 0) totalSec = 0;
  const h = Math.floor(totalSec / 3600);
  const m = Math.floor((totalSec % 3600) / 60);
  const s = totalSec % 60;
  return `${String(h).padStart(2,'0')}:${String(m).padStart(2,'0')}:${String(s).padStart(2,'0')}`;
}

function calcNetSec(startedAt, endAt, totalPausedSec) {
  const start = new Date(startedAt);
  const end = new Date(endAt);
  if (isNaN(start) || isNaN(end)) return 0;
  const gross = Math.max(0, Math.floor((end - start) / 1000));
  return Math.max(0, gross - (totalPausedSec || 0));
}

function calcNetSecNow(startedAt, totalPausedSec) {
  const start = new Date(startedAt);
  if (isNaN(start)) return 0;
  const now = new Date();
  const gross = Math.max(0, Math.floor((now - start) / 1000));
  return Math.max(0, gross - (totalPausedSec || 0));
}

function renderTimer(data, ctx) {
  const active = data.active;
  const sessions = data.sessions || [];
  const totals = data.totals || {};
  const startTool = findTool(ctx.tools, 'start_');
  const stopTool = findTool(ctx.tools, 'stop_');
  const pauseTool = findTool(ctx.tools, 'pause_');
  const resumeTool = findTool(ctx.tools, 'resume_');

  let html = '';
  const activeTimers = data.active_timers || (active ? [active] : []);

  // --- Active timer cards ---
  if (activeTimers.length > 0) {
    html += '<div class="timer-section" style="display:flex;flex-direction:column;gap:0.5rem;">';
    for (const timer of activeTimers) {
      const isPaused = timer.paused;
      const totalPausedSec = timer.total_paused_sec || 0;
      const elapsed = isPaused
        ? fmtHMS(calcNetSec(timer.started_at, timer.paused_at, totalPausedSec))
        : fmtHMS(calcNetSecNow(timer.started_at, totalPausedSec));
      const stateClass = isPaused ? 'timer-paused' : 'timer-active';
      const typeLabel = timer.session_type.replace(/_/g, ' ');
      const taskIdParam = timer.task_id ? `,"task_id":${timer.task_id}` : '';

      html += `<div class="${stateClass} card">
        <div class="timer-display">
          <span class="timer-elapsed" ${isPaused ? '' : `data-started="${MC.esc(timer.started_at)}" data-paused-sec="${totalPausedSec}"`}>${elapsed}</span>
          <div style="display:flex;flex-direction:column;gap:0.25rem;">
            <span class="badge badge-${MC.esc(timer.session_type)}">${MC.esc(typeLabel)}${isPaused ? ', ' + MC.t('pomodoro.paused', 'paused') : ''}</span>
            ${timer.task_id ? `<span class="text-muted-foreground text-sm task-name-placeholder" data-task-id="${timer.task_id}">${MC.t('pomodoro.task', 'Task')} #${timer.task_id}</span>` : ''}
            <span class="text-muted-foreground text-sm">${MC.t('pomodoro.started', 'Started')} ${formatDateTime(timer.started_at)}</span>
          </div>
        </div>
        <div class="timer-actions">
          ${isPaused && resumeTool ? `<button class="button button-primary" data-action="call-tool" data-tool="${MC.esc(resumeTool)}" data-params='{${taskIdParam.slice(1)}}'>${MC.t('pomodoro.resume', 'Resume')}</button>` : ''}
          ${!isPaused && pauseTool ? `<button class="button button-ghost" data-action="call-tool" data-tool="${MC.esc(pauseTool)}" data-params='{${taskIdParam.slice(1)}}'>${MC.t('pomodoro.pause', 'Pause')}</button>` : ''}
          ${stopTool ? `<button class="button button-primary" data-action="call-tool" data-tool="${MC.esc(stopTool)}" data-params='{${taskIdParam.slice(1)}}'>${MC.t('pomodoro.stop', 'Stop')}</button>` : ''}
        </div>
      </div>`;
    }
    html += '</div>';
  } else if (!ctx.projectId) {
    html += `<div class="timer-section"><div class="timer-idle card">
      <div class="timer-display">
        <span class="timer-elapsed">00:00:00</span>
        <span class="text-muted-foreground">${MC.t('pomodoro.ready', 'Ready')}</span>
      </div>
      <div class="timer-actions">
        ${startTool ? `
        <select id="timer-type-select" class="form-select" style="width:auto;min-width:180px;">
          <option value="work">${MC.t('pomodoro.work', 'Work')}</option>
          <option value="pause">${MC.t('pomodoro.break', 'Break')}</option>
        </select>
        <button class="button button-primary" data-action="start-timer">${MC.t('pomodoro.start', 'Start')}</button>` : ''}
      </div>
    </div></div>`;
  } else {
    html += `<div class="timer-section"><div class="timer-idle card">
      <div class="timer-display">
        <span class="text-muted-foreground">${MC.t('pomodoro.no_active', 'No active timers. Start timers from task cards.')}</span>
      </div>
    </div></div>`;
  }

  // --- Today's totals ---
  const hasStats = totals.work_sec || totals.task_sec || totals.pause_sec || totals.count;
  if (hasStats) {
    const totalSec = (totals.work_sec || 0) + (totals.task_sec || 0);
    html += '<div style="border:1px solid hsl(var(--border));border-radius:var(--radius);padding:0.75rem 1rem;margin-bottom:1.5rem;">';
    html += '<div style="font-size:0.8125rem;font-weight:600;margin-bottom:0.5rem;">' + MC.t('pomodoro.today', 'Today') + '</div>';
    html += '<div class="timer-totals" style="display:flex;gap:1.5rem;flex-wrap:wrap;">';
    if (totalSec > 0) html += `<div class="widget-stat"><span class="widget-stat-value">${fmtDur(totalSec)}</span><span class="widget-stat-label">${MC.t('pomodoro.total_time', 'Total tracked')}</span></div>`;
    html += `<div class="widget-stat"><span class="widget-stat-value">${totals.count || 0}</span><span class="widget-stat-label">${MC.t('pomodoro.sessions_today', 'Sessions')}</span></div>`;
    if (totals.pause_sec > 0) html += `<div class="widget-stat"><span class="widget-stat-value">${fmtDur(totals.pause_sec)}</span><span class="widget-stat-label">${MC.t('pomodoro.paused', 'Paused')}</span></div>`;
    html += '</div></div>';
  }

  // --- Session history ---
  if (sessions.length > 0) {
    html += `<h3 class="text-sm font-semibold" style="margin:0 0 0.75rem;">${MC.t('pomodoro.tracking_history', 'Tracking History')}</h3>`;
    html += `<div class="page-table-wrap"><table class="page-table">
      <thead><tr><th>${MC.t('pomodoro.col_type', 'Type')}</th><th>${MC.t('pomodoro.task', 'Task')}</th><th>${MC.t('pomodoro.col_when', 'When')}</th><th>${MC.t('pomodoro.col_duration', 'Duration')}</th><th>${MC.t('pomodoro.paused', 'Paused')}</th></tr></thead>
      <tbody>${sessions.map(s => {
        const grossSec = s.ended_at ? Math.max(0, Math.floor((new Date(s.ended_at) - new Date(s.started_at)) / 1000)) : 0;
        const netSec = Math.max(0, grossSec - (s.total_paused_sec || 0));
        const dur = grossSec > 0 ? fmtDur(netSec) : '<1s';
        const pauseStr = (s.total_paused_sec || 0) > 0 ? fmtDur(s.total_paused_sec) : '';
        const taskLabel = s.task_id ? '#' + s.task_id : '';
        const when = formatDateTime(s.started_at);
        const cancelled = s.interrupted ? ` <span class="text-muted-foreground text-sm">${MC.t('pomodoro.interrupted', 'cancelled')}</span>` : '';
        return `<tr${s.task_id ? ` data-task-id="${s.task_id}"` : ''}${s.interrupted ? ' class="text-muted-foreground"' : ''}>
          <td><span class="badge badge-${MC.esc(s.session_type)}">${MC.esc(s.session_type)}</span>${cancelled}</td>
          <td>${s.task_id ? `<span class="task-name-placeholder task-link" data-task-id="${s.task_id}" style="cursor:pointer;">${MC.esc(taskLabel)}</span>` : ''}</td>
          <td>${when}</td>
          <td><strong>${dur}</strong></td>
          <td>${pauseStr}</td>
        </tr>`;
      }).join('')}</tbody>
    </table></div>`;
  } else {
    html += `<p class="text-muted-foreground" style="margin-top:1rem;">${MC.t('pomodoro.no_sessions', 'No tracked time yet. Start tracking!')}</p>`;
  }

  return html;
}

// Register timer renderer
MC.registerRenderer('timer', renderTimer);

// Bind timer-specific page actions
MC.bindTimerActions = function(el, ctx) {
  // Start timer with combobox type selection
  el.querySelectorAll('[data-action="start-timer"]').forEach(btn => {
    btn.addEventListener('click', () => {
      const select = el.querySelector('#timer-type-select');
      if (!select) return;
      const val = select.value;
      const startTool = findTool(ctx.tools, 'start_');
      if (!startTool) return;
      btn.disabled = true;
      btn.textContent = MC.t('pomodoro.starting', 'Starting...');
      let params;
      if (val === 'work' || val === 'pause') {
        params = { session_type: val };
      } else {
        const taskId = parseInt(val.split(':')[1], 10);
        params = { session_type: 'task', task_id: taskId };
      }
      MC.callAction(ctx, startTool, params).then(MC.reloadPage).catch(() => { btn.disabled = false; btn.textContent = MC.t('pomodoro.start', 'Start'); });
    });
  });

  // Populate timer type select with tasks from tasks-plugin
  const timerSelect = el.querySelector('#timer-type-select');
  if (timerSelect) {
    fetch('/p/tasks-plugin/action/list_tasks', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': ctx.csrf },
      body: JSON.stringify({ status: 'in_progress' }),
    }).then(r => r.json()).then(data => {
      const tasks = data.tasks || [];
      for (const task of tasks) {
        const opt = document.createElement('option');
        opt.value = 'task:' + task.id;
        opt.textContent = '#' + task.id + ' ' + (task.title || 'Task');
        timerSelect.appendChild(opt);
      }
    }).catch(() => {});
  }

  // Extension action buttons (cross-plugin timer actions)
  el.querySelectorAll('[data-action="ext-action"]').forEach(btn => {
    btn.addEventListener('click', () => {
      const extPlugin = btn.dataset.extPlugin;
      const extTool = btn.dataset.extTool;
      const itemId = Number(btn.dataset.itemId);
      const actionUrl = `/p/${extPlugin}/action/`;
      btn.disabled = true;
      const toolMap = {
        'start_timer': { tool: 'start_session', params: Object.assign({ session_type: 'task', task_id: itemId }, ctx.projectId ? { project_id: ctx.projectId } : {}) },
        'stop_timer': { tool: 'stop_session', params: { task_id: itemId } },
        'pause_timer': { tool: 'pause_session', params: { task_id: itemId } },
        'resume_timer': { tool: 'resume_session', params: { task_id: itemId } },
      };
      const mapped = toolMap[extTool];
      if (mapped) {
        fetch(actionUrl + mapped.tool, {
          method: 'POST',
          headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': ctx.csrf },
          body: JSON.stringify(mapped.params),
        }).then(r => r.json()).then(MC.reloadPage).catch(() => { btn.disabled = false; });
      }
    });
  });

  // Live timer update for all active timers
  const timerEls = el.querySelectorAll('.timer-elapsed[data-started]');
  if (timerEls.length > 0) {
    setInterval(() => {
      timerEls.forEach(timerEl => {
        const pausedSec = parseInt(timerEl.dataset.pausedSec || '0', 10);
        timerEl.textContent = fmtHMS(calcNetSecNow(timerEl.dataset.started, pausedSec));
      });
    }, 1000);
  }

  el.querySelectorAll('tr[data-task-id]').forEach(row => {
    row.style.cursor = 'pointer';
    row.addEventListener('click', () => {
      const taskId = row.dataset.taskId;
      if (!taskId) return;
      const base = ctx.projectId ? `/p/projects-plugin/project/${ctx.projectId}/project-tasks` : '/p/tasks-plugin';
      window.location.href = base + '?task=' + taskId;
    });
  });

  // Resolve task names for session history (cross-plugin fetch)
  const taskPlaceholders = el.querySelectorAll('.task-name-placeholder[data-task-id]');
  if (taskPlaceholders.length > 0) {
    const taskIds = new Set();
    taskPlaceholders.forEach(sp => { if (sp.dataset.taskId) taskIds.add(sp.dataset.taskId); });
    if (taskIds.size > 0) {
      fetch('/p/tasks-plugin/action/list_tasks', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': ctx.csrf },
        body: JSON.stringify({}),
      }).then(r => r.json()).then(data => {
        const taskMap = {};
        (data.tasks || []).forEach(t => { taskMap[String(t.id)] = t.title; });
        taskPlaceholders.forEach(sp => {
          const tid = sp.dataset.taskId;
          if (tid && taskMap[tid]) sp.textContent = taskMap[tid];
        });
      }).catch(() => {});
    }
  }
};

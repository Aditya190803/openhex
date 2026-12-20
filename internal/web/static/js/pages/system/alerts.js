// /system/alerts: every alert TrueNAS raised, dismiss or bring back.
// /system/email: send alerts by email.
import { h, mount, get, put, post, field, formData, followJob, toast, action, pill, ago, link, icon, empty, moreList } from '../../ui.js';
import { page, cardHead, settingRow, switchFor, cardFoot } from './common.js';

const alertIcon = { bad: 'circle-x', warn: 'triangle-alert', info: 'info', ok: 'circle-check' };

export async function renderAlerts(el, ctx) {
  const list = await get('/api/system/alerts');
  const refresh = () => renderAlerts(el, ctx);
  const open = list.filter((a) => !a.dismissed);
  const dismissed = list.filter((a) => a.dismissed);
  const row = (a) => h('li.sys-alert' + (a.dismissed ? '.dismissed' : ''),
    h('span.tone-tile' + (a.dismissed ? '' : '.' + (a.tone || 'info')), icon(alertIcon[a.tone] || 'bell')),
    h('div.sys-alert-text',
      h('p.sys-alert-msg', a.text),
      a.hint && !a.dismissed ? h('p.muted.sys-small', a.hint) : null,
      h('div.sys-alert-meta', pill(a.label, a.dismissed ? 'muted' : a.tone), a.when ? h('span.muted.sys-small', icon('clock-3'), ago(a.when)) : null,
        a.link && a.link !== '/system/alerts' ? link(a.link, 'Look', icon('chevron-right')) : null),
      // TrueNAS's own words, kept for anyone who wants them.
      a.details && a.details !== a.text ? h('details.act-details', h('summary', 'Details'), h('p', a.details)) : null),
    h('button.small' + (a.dismissed ? '' : '.ghost'), { type: 'button', onclick: action(async () => {
      const verb = a.dismissed ? 'restore' : 'dismiss';
      await post(`/api/system/alerts/${encodeURIComponent(a.id)}/${verb}`);
      if (a.dismissed) toast('Alert brought back.');
      else {
        toast('Alert dismissed.', 'ok', { action: { label: 'Undo', run: async () => {
          await post(`/api/system/alerts/${encodeURIComponent(a.id)}/restore`);
          refresh();
        } } });
      }
      refresh();
    }) }, icon(a.dismissed ? 'undo-2' : 'check'), a.dismissed ? 'Bring back' : 'Dismiss'));

  const count = (tone) => open.filter((a) => a.tone === tone).length;
  const worst = count('bad') ? 'bad' : count('warn') ? 'warn' : 'info';
  const stat = (n, label, tone) => h('div.sys-stat.' + tone, h('span.sys-stat-num', String(n)), h('span.sys-stat-label', label));
  mount(el, page('alerts', { title: 'Alerts', text: 'What TrueNAS noticed about your NAS. Dismiss an alert once you have dealt with it; it comes back if the problem returns.',
    actions: [link('/system/email', h('span.button', icon('mail'), 'Get alerts by email'))] },
    open.length ? h('div.sys-stats',
      stat(count('bad'), 'Problems', count('bad') ? 'bad' : 'none'),
      stat(count('warn'), 'Warnings', count('warn') ? 'warn' : 'none'),
      stat(open.length - count('bad') - count('warn'), 'For your information', 'info'),
      stat(dismissed.length, 'Dismissed', 'none')) : null,
    open.length ? h('section.card.sys-section',
      cardHead('bell', worst, `${open.length} open`, 'Newest first. Dismiss the ones you have dealt with.'),
      moreList('ul.sys-alerts', open, row, { shown: 10 }))
      : empty({ icon: 'circle-check-big', title: 'Nothing open' }, 'No alerts right now.'),
    dismissed.length ? h('details.card.sys-section.sys-dismissed', { open: !open.length ? true : null },
      h('summary', h('span', 'Dismissed'), h('span.count-badge', String(dismissed.length))),
      moreList('ul.sys-alerts', dismissed, row, { shown: 10 })) : null));
}

const levels = [
  ['WARNING', 'Warnings and problems (recommended)'],
  ['CRITICAL', 'Only serious problems'],
  ['INFO', 'Everything, including notes'],
];

export async function renderEmail(el, ctx) {
  const m = await get('/api/system/email');
  const refresh = () => renderEmail(el, ctx);
  const oauth = m.provider !== 'smtp';
  const useSMTP = h('input', { type: 'checkbox', name: 'use_smtp', checked: !oauth, 'aria-label': 'Use a mail server (SMTP) instead' });
  const auth = h('input', { type: 'checkbox', name: 'auth', checked: m.auth || !m.configured, 'aria-label': 'The server needs a user name and password' });
  const smtpFields = h('div.sys-smtp',
    field('Outgoing mail server (SMTP)', h('input', { name: 'server', value: m.server, placeholder: 'smtp.gmail.com', autocomplete: 'off', spellcheck: 'false' }),
      'Your mail provider lists this in its help pages, often under "SMTP" or "other mail apps".'),
    h('div.sys-two',
      field('Port', h('input', { name: 'port', type: 'number', min: 1, max: 65535, value: m.port && m.port !== 25 ? m.port : 587 })),
      field('Security', h('select', { name: 'security' },
        [['TLS', 'STARTTLS (port 587, most common)'], ['SSL', 'SSL/TLS (port 465)'], ['PLAIN', 'None (not recommended)']]
          .map(([v, l]) => h('option', { value: v, selected: v === (m.configured ? m.security : 'TLS') }, l))))),
    h('div.sys-rows', settingRow('The server needs a user name and password', 'Almost every mail provider does.', switchFor(auth))),
    h('div.sys-auth.sys-two.even',
      field('User name', h('input', { name: 'user', value: m.user, autocomplete: 'off' }), 'Usually your full email address.'),
      field('Password', h('input', { name: 'password', type: 'password', autocomplete: 'new-password', placeholder: m.has_password ? 'Saved. Leave empty to keep it.' : '' }),
        'For Gmail or Outlook, create an "app password" in your account\'s security settings and use it here.')));
  const showAuth = () => { smtpFields.querySelector('.sys-auth').hidden = !auth.checked; };
  const showSMTP = () => { smtpFields.hidden = !useSMTP.checked; };
  auth.addEventListener('change', showAuth);
  useSMTP.addEventListener('change', showSMTP);
  showAuth();
  showSMTP();

  const sendTo = h('input', { name: 'send_to', type: 'email', value: m.send_to || m.admin_email || '', placeholder: 'you@example.com', autocomplete: 'email' });
  const form = h('form.sys-form.sys-email', { onsubmit: (e) => e.preventDefault() },
    h('section.card.sys-section',
      cardHead('bell', 'warn', 'Where alerts go', 'Who gets the emails, and for which alerts.'),
      h('div.sys-two.even',
        field('Send alerts to', sendTo, 'Leave empty to stop alert emails.'),
        field('Which alerts', h('select', { name: 'level' }, levels.map(([v, l]) => h('option', { value: v, selected: v === m.level }, l)))))),
    h('section.card.sys-section',
      cardHead('send', 'violet', 'How the NAS sends email', oauth ? `Through ${m.provider === 'outlook' ? 'Outlook' : 'Gmail'} sign-in` : 'Through your mail provider\'s server'),
      h('div.sys-two.even',
        field('Send from', h('input', { name: 'from', type: 'email', value: m.from, placeholder: 'nas@example.com', autocomplete: 'off' }),
          'The address the emails come from. Many providers only allow your own address here.'),
        field('Sender name', h('input', { name: 'from_name', value: m.from_name, placeholder: 'My NAS' }))),
      oauth ? h('div.notice', icon('info'), h('p', `This NAS sends email through ${m.provider === 'outlook' ? 'Outlook' : 'Gmail'} sign-in, set up in TrueNAS. That sign-in uses an online page from TrueNAS, so OpenHex keeps it as it is. Tick the box below to use a mail server instead.`)) : null,
      oauth ? h('div.sys-rows', settingRow('Use a mail server (SMTP) instead', 'Replaces the sign-in with a server, user name and password.', switchFor(useSMTP))) : null,
      smtpFields,
      cardFoot(
        h('button', { type: 'button', onclick: action(async () => {
          const to = sendTo.value.trim();
          await followJob(await post('/api/system/email/test', { to }), 'Sending a test email');
          toast(`Test email sent to ${to || 'your alert address'}. Check your inbox (and spam folder).`);
        }) }, icon('send'), 'Send a test email'),
        h('button.primary', { type: 'submit', onclick: action(async (e) => {
          e.preventDefault();
          const f = formData(form);
          const keepOAuth = oauth && !f.use_smtp;
          const body = { from: f.from.trim(), from_name: f.from_name.trim(), send_to: f.send_to.trim(), level: f.level, keep_oauth: keepOAuth };
          if (!keepOAuth) {
            Object.assign(body, { server: f.server.trim(), port: Number(f.port) || 0, security: f.security, auth: !!f.auth,
              user: f.user.trim(), password: f.password });
          }
          await put('/api/system/email', body);
          toast('Saved. Send a test email to check it works.');
          refresh();
        }) }, icon('check'), 'Save'))));
  mount(el, page('email', { title: 'Email', text: 'Get an email when something needs your attention, even when you are not looking at OpenHex.' },
    !m.configured ? h('div.notice.warn', icon('mail'), h('p', 'Email is not set up yet. Fill in your mail provider\'s details below. Save first, then send a test email.'))
      : h('div.notice.ok', icon('mail-check'), h('p', m.send_to ? `Alert emails go to ${m.send_to}.` : 'Email is set up, but no address gets alerts yet.')),
    form));
}

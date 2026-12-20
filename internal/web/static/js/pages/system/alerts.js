// /system/alerts: every alert TrueNAS raised, dismiss or bring back.
// /system/email: send alerts by email.
import { h, mount, get, put, post, field, formData, followJob, toast, action, ago, link, icon, empty, moreList, card, notice } from '../../ui.js';
import { page, rows, settingRow, switchFor, formCard } from './common.js';

const toneIcon = { bad: 'circle-alert', warn: 'triangle-alert', info: 'info' };

export async function renderAlerts(el, ctx) {
  const all = await get('/api/system/alerts');
  const refresh = () => renderAlerts(el, ctx);
  const open = all.filter((a) => !a.dismissed);
  const dismissed = all.filter((a) => a.dismissed);

  // One alert as a kit list row: a tone icon, the alert, what to do, when, and one button.
  const row = (a) => {
    const tone = a.dismissed ? 'off' : toneIcon[a.tone] ? a.tone : 'info';
    const when = a.when ? ago(a.when) : '';
    const name = a.link && a.link !== '/system/alerts' && !a.dismissed ? link(a.link, a.text) : h('span', a.text);
    return h('li.list-row.sys-alert',
      h('span.list-media.sys-alert-ico.' + tone, icon(toneIcon[a.tone] || 'info')),
      h('span.list-text',
        h('span.list-title.sys-alert-title', name),
        a.hint && !a.dismissed ? h('span.list-sub.sys-alert-sub', a.hint) : null,
        h('span.sys-alert-meta', when ? `${a.label}, ${when}` : a.label),
        // TrueNAS's own words, kept for anyone who wants them.
        a.details && a.details !== a.text ? h('details.sys-alert-details', h('summary', 'Details'), h('p', a.details)) : null),
      h('span.list-side',
        h('button.sm' + (a.dismissed ? '' : '.ghost'), { type: 'button', onclick: action(async () => {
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
        }) }, a.dismissed ? 'Bring back' : 'Dismiss')));
  };

  const count = (tone) => open.filter((a) => a.tone === tone).length;
  const bad = count('bad'); const warn = count('warn'); const info = open.length - bad - warn;
  const parts = [];
  if (bad) parts.push(bad === 1 ? '1 problem' : `${bad} problems`);
  if (warn) parts.push(warn === 1 ? '1 warning' : `${warn} warnings`);
  if (info) parts.push(info === 1 ? '1 note' : `${info} notes`);
  const listed = parts.length > 1 ? `${parts.slice(0, -1).join(', ')} and ${parts[parts.length - 1]}` : parts[0];
  const email = link('/system/email', icon('mail'), 'Get alerts by email');
  email.className = 'button';
  mount(el, page('alerts', { title: 'Alerts', text: 'What TrueNAS noticed about your NAS. Dismiss an alert once you have dealt with it; it comes back if the problem returns.', actions: [email] },
    card({ title: 'Open', sub: open.length ? `${listed}, newest first.` : null, cls: 'sys-alerts' },
      open.length ? moreList('ul.list', open, row, { shown: 10 })
        : empty({ icon: 'bell', title: 'Nothing open' }, 'No alerts right now. TrueNAS lists problems here as soon as it notices them.')),
    dismissed.length ? card({ title: 'Dismissed', sub: dismissed.length === 1 ? '1 alert you dismissed.' : `${dismissed.length} alerts you dismissed.`, cls: 'sys-alerts' },
      moreList('ul.list', dismissed, row, { shown: 5 })) : null));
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
  const via = m.provider === 'outlook' ? 'Outlook' : 'Gmail';
  const useSMTP = h('input', { type: 'checkbox', name: 'use_smtp', checked: !oauth, 'aria-label': 'Use a mail server (SMTP) instead' });
  const auth = h('input', { type: 'checkbox', name: 'auth', checked: m.auth || !m.configured, 'aria-label': 'The server needs a user name and password' });

  const smtpRows = [
    settingRow('Outgoing mail server (SMTP)', 'Your mail provider lists this in its help pages, often under "SMTP" or "other mail apps".',
      h('input', { name: 'server', value: m.server, placeholder: 'smtp.gmail.com', autocomplete: 'off', spellcheck: 'false' })),
    settingRow('Port', 'Usually 587, or 465 for SSL/TLS.', h('input', { name: 'port', type: 'number', min: 1, max: 65535, value: m.port && m.port !== 25 ? m.port : 587 })),
    settingRow('Security', 'How the NAS protects the connection to the mail server.', h('select', { name: 'security' },
      [['TLS', 'STARTTLS (port 587, most common)'], ['SSL', 'SSL/TLS (port 465)'], ['PLAIN', 'None (not recommended)']]
        .map(([v, l]) => h('option', { value: v, selected: v === (m.configured ? m.security : 'TLS') }, l)))),
    settingRow('Sign in to the server', 'Almost every mail provider needs a user name and password.', switchFor(auth)),
  ];
  const authRows = [
    settingRow('User name', 'Usually your full email address.', h('input', { name: 'user', value: m.user, autocomplete: 'off' })),
    settingRow('Password', 'For Gmail or Outlook, create an "app password" in your account\'s security settings and use it here.',
      h('input', { name: 'password', type: 'password', autocomplete: 'new-password', placeholder: m.has_password ? 'Saved. Leave empty to keep it.' : '' })),
  ];
  const showAuth = () => { for (const r of authRows) r.hidden = !auth.checked || !useSMTP.checked; };
  const showSMTP = () => { for (const r of smtpRows) r.hidden = !useSMTP.checked; showAuth(); };
  auth.addEventListener('change', showAuth);
  useSMTP.addEventListener('change', showSMTP);
  showSMTP();

  const sendTo = h('input', { name: 'send_to', type: 'email', value: m.send_to || m.admin_email || '', placeholder: 'you@example.com', autocomplete: 'email' });
  const test = h('button', { type: 'button', onclick: action(async () => {
    const to = sendTo.value.trim();
    await followJob(await post('/api/system/email/test', { to }), 'Sending a test email');
    toast(`Test email sent to ${to || 'your alert address'}. Check your inbox (and spam folder).`);
  }) }, icon('send'), 'Send a test email');
  const save = h('button.primary', { type: 'submit', onclick: action(async (e) => {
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
  }) }, 'Save changes');

  const form = h('form.sys-email', { onsubmit: (e) => e.preventDefault() },
    card({ title: 'Where alerts go', sub: 'Who gets the emails, and for which alerts.' }, rows(
      settingRow('Send alerts to', 'Leave empty to stop alert emails.', sendTo),
      settingRow('Which alerts', null, h('select', { name: 'level' }, levels.map(([v, l]) => h('option', { value: v, selected: v === m.level }, l)))))),
    card({ title: 'How the NAS sends email', sub: oauth ? `Through ${via} sign-in, set up in TrueNAS.` : 'Through your mail provider\'s server.', foot: [test, save] }, rows(
      settingRow('Send from', 'The address the emails come from. Many providers only allow your own address here.',
        h('input', { name: 'from', type: 'email', value: m.from, placeholder: 'nas@example.com', autocomplete: 'off' })),
      settingRow('Sender name', 'Shown as who the email is from.', h('input', { name: 'from_name', value: m.from_name, placeholder: 'My NAS' })),
      oauth ? settingRow('Use a mail server (SMTP) instead', `The ${via} sign-in uses an online page from TrueNAS, so OpenHex keeps it as it is. Turn this on to use a server, user name and password instead.`, switchFor(useSMTP)) : null,
      smtpRows, authRows)));

  mount(el, page('email', { title: 'Email', text: 'Get an email when something needs your attention, even when you are not looking at OpenHex.' },
    !m.configured ? notice('warn', 'Email is not set up yet. Fill in your mail provider\'s details below, save, then send a test email.')
      : notice('ok', m.send_to ? `Alert emails go to ${m.send_to}.` : 'Email is set up, but no address gets alerts yet.'),
    form));
}

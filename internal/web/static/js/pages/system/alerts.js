// /system/alerts: every alert TrueNAS raised, dismiss or bring back.
// /system/email: send alerts by email.
import { h, mount, get, put, post, field, formData, followJob, toast, action, pill, ago, link } from '../../ui.js';
import { head } from './common.js';

export async function renderAlerts(el, ctx) {
  const list = await get('/api/system/alerts');
  const refresh = () => renderAlerts(el, ctx);
  const open = list.filter((a) => !a.dismissed);
  const dismissed = list.filter((a) => a.dismissed);
  const row = (a) => h('li.sys-alert',
    pill(a.label, a.dismissed ? 'muted' : a.tone),
    h('div.grow', h('span', a.text), a.when ? h('div.muted.sys-small', ago(a.when)) : null),
    h('button.small', { type: 'button', onclick: action(async () => {
      await post(`/api/system/alerts/${encodeURIComponent(a.id)}/${a.dismissed ? 'restore' : 'dismiss'}`);
      toast(a.dismissed ? 'Alert brought back.' : 'Alert dismissed.');
      refresh();
    }) }, a.dismissed ? 'Bring back' : 'Dismiss'));
  mount(el,
    head('alerts', 'Alerts', 'What TrueNAS noticed about your NAS. Dismiss an alert once you have dealt with it; it comes back if the problem returns.',
      link('/system/email', h('span.button', 'Get alerts by email'))),
    h('section.card.sys-section',
      h('h2', open.length ? `${open.length} open` : 'Nothing open'),
      open.length ? h('ul.list', open.map(row)) : h('p.muted', 'No alerts right now.')),
    dismissed.length ? h('section.card.sys-section',
      h('h2', 'Dismissed'),
      h('ul.list', dismissed.map(row))) : null);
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
  const useSMTP = h('input', { type: 'checkbox', name: 'use_smtp', checked: !oauth });
  const auth = h('input', { type: 'checkbox', name: 'auth', checked: m.auth || !m.configured });
  const smtpFields = h('div',
    field('Outgoing mail server (SMTP)', h('input', { name: 'server', value: m.server, placeholder: 'smtp.gmail.com', autocomplete: 'off', spellcheck: 'false' }),
      'Your mail provider lists this in its help pages, often under "SMTP" or "other mail apps".'),
    h('div.sys-two',
      field('Port', h('input', { name: 'port', type: 'number', min: 1, max: 65535, value: m.port && m.port !== 25 ? m.port : 587 })),
      field('Security', h('select', { name: 'security' },
        [['TLS', 'STARTTLS (port 587, most common)'], ['SSL', 'SSL/TLS (port 465)'], ['PLAIN', 'None (not recommended)']]
          .map(([v, l]) => h('option', { value: v, selected: v === (m.configured ? m.security : 'TLS') }, l))))),
    h('label.check', auth, 'The server needs a user name and password'),
    h('div.sys-auth',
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
  const form = h('form.card.sys-form', { onsubmit: (e) => e.preventDefault() },
    h('h2', 'Where alerts go'),
    field('Send alerts to', sendTo, 'Leave empty to stop alert emails.'),
    field('Which alerts', h('select', { name: 'level' }, levels.map(([v, l]) => h('option', { value: v, selected: v === m.level }, l)))),
    h('h2', 'How the NAS sends email'),
    field('Send from', h('input', { name: 'from', type: 'email', value: m.from, placeholder: 'nas@example.com', autocomplete: 'off' }),
      'The address the emails come from. Many providers only allow your own address here.'),
    field('Sender name', h('input', { name: 'from_name', value: m.from_name, placeholder: 'My NAS' })),
    oauth ? h('div.notice', `This NAS sends email through ${m.provider === 'outlook' ? 'Outlook' : 'Gmail'} sign-in, set up in TrueNAS. That sign-in uses an online page from TrueNAS, so OpenHex keeps it as it is. Tick the box below to use a mail server instead.`) : null,
    oauth ? h('label.check', useSMTP, 'Use a mail server (SMTP) instead') : null,
    smtpFields,
    h('div.actions',
      h('button', { type: 'button', onclick: action(async () => {
        const to = sendTo.value.trim();
        await followJob(await post('/api/system/email/test', { to }), 'Sending a test email');
        toast(`Test email sent to ${to || 'your alert address'}. Check your inbox (and spam folder).`);
      }) }, 'Send a test email'),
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
      }) }, 'Save')));
  mount(el,
    head('email', 'Email', 'Get an email when something needs your attention, even when you are not looking at OpenHex.'),
    !m.configured ? h('p.notice', 'Email is not set up yet. Fill in your mail provider\'s details below. Save first, then send a test email.') : null,
    form);
}

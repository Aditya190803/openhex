// Built-in help articles, shown at /help and found by search. Plain data:
// each section is a heading with short paragraphs, and optional steps or tips.

export const ARTICLES = [
  {
    id: 'storage',
    title: 'Storage and pools',
    icon: 'hard-drive',
    summary: 'How disks become a pool, what “can fail” means, and how to keep a pool healthy.',
    keywords: 'pool disk raid raidz mirror vdev group spare scrub integrity check replace grow space boot drive',
    sections: [
      { h: 'Disks and pools', p: [
        'A pool is a group of disks that TrueNAS treats as one big, safe place for your files. Every shared folder, app and virtual machine lives on a pool.',
        'When you make a pool, OpenHex suggests a layout for the disks you picked and tells you how many disks can fail without losing anything. More protection means less usable space.'] },
      { h: 'Keeping it healthy', p: [
        'Each pool shows a plain health verdict. An integrity check (a “scrub”) reads every file and repairs quiet damage from the extra copies; TrueNAS runs one on a schedule and you can start one any time.',
        'If a disk fails, the pool page offers to replace it with a free disk. A spare disk takes over by itself when one fails.'] },
      { h: 'More space', tips: [
        'Add another group of disks to a pool from the pool page (Add space).',
        'Widen an existing group with one more disk where TrueNAS supports it.',
        'A pool cannot be made smaller, and disks cannot be taken out of most layouts, so plan before you add.'] },
    ],
    links: [{ href: '/storage', label: 'Open Storage' }, { href: '/storage/disks', label: 'See every disk' }],
  },
  {
    id: 'shares',
    title: 'Shared folders and connecting',
    icon: 'folder-open',
    summary: 'Make a folder everyone (or only some people) can open from their computers and phones.',
    keywords: 'share smb nfs windows mac finder explorer connect network drive map time machine folder access',
    sections: [
      { h: 'Making a shared folder', p: [
        'A shared folder is a place on a pool that computers on your network can open like a normal folder. Pick a name, a pool, and who may open it and change files.',
        'You can give it a size limit so one folder cannot fill the whole pool.'] },
      { h: 'Connecting from a computer', steps: [
        'Open the shared folder in OpenHex and look at “How to connect”.',
        'On Windows, type the address shown (for example \\\\TRUENAS\\Photos) into the File Explorer address bar.',
        'On a Mac, choose Go › Connect to Server in Finder and type the smb:// address shown.',
        'Sign in with your NAS username and password when asked.'] },
      { h: 'If it does not connect', tips: [
        'Check that file sharing is on (OpenHex offers to turn it on when it is off).',
        'People need “file sharing” allowed on their account to sign in from a computer.',
        'Use the NAS address (its IP) instead of its name if the name is not found.'] },
    ],
    links: [{ href: '/shares', label: 'Open Shared folders' }, { href: '/people', label: 'Manage people' }],
  },
  {
    id: 'people',
    title: 'People and access',
    icon: 'users',
    summary: 'Accounts, administrators, groups, and who can open which folder.',
    keywords: 'user account password admin administrator group access permission lock two-step 2fa otp sign in',
    sections: [
      { h: 'Accounts', p: [
        'Give everyone who uses the NAS their own account. It is how shared folders know who may open them, and it keeps a record of who changed what.',
        'Administrators can change everything, including other accounts. Keep that to the people who look after the NAS.'] },
      { h: 'Groups', p: ['A group (for example “family”) lets you allow several people into a folder at once. Adding someone to the group later gives them the same access.'] },
      { h: 'Keeping accounts safe', tips: [
        'Turn on two-step sign-in for administrators under My account.',
        'Lock an account instead of removing it when someone should stop signing in for a while.',
        'OpenHex never stores passwords; it signs you in to TrueNAS directly.'] },
    ],
    links: [{ href: '/people', label: 'Open People' }, { href: '/people/me', label: 'My account' }],
  },
  {
    id: 'apps',
    title: 'Apps',
    icon: 'layout-grid',
    summary: 'Install apps from the catalogue, open them, update them and keep their files safe.',
    keywords: 'app catalogue catalog install docker container jellyfin immich plex update remove compose custom port open',
    sections: [
      { h: 'Installing', p: [
        'Apps run on one pool that you choose the first time. Pick an app from the catalogue, check the few settings OpenHex asks for, and install. Their files go into folders on your pool that you can see and back up.',
        'If you have a Docker Compose file, Custom app installs it as it is.'] },
      { h: 'Day to day', tips: [
        'Open an app with its Open button; it runs on your NAS at its own port.',
        'Updates show on the app; updating keeps the app’s settings and files.',
        'Removing an app asks whether to keep its folders, so you do not lose data by accident.'] },
    ],
    links: [{ href: '/apps', label: 'Open Apps' }, { href: '/apps/catalog', label: 'Browse the catalogue' }],
  },
  {
    id: 'backups',
    title: 'Backups and undo points',
    icon: 'history',
    summary: 'Undo points let you roll back mistakes; backups keep a copy somewhere else.',
    keywords: 'backup snapshot undo point restore rollback replication buddy friend copy pool rsync import ransomware delete recover',
    sections: [
      { h: 'Undo points', p: [
        'An undo point (a ZFS snapshot) is a picture of a folder at one moment. It takes almost no space until files change. Turn them on per folder with a simple schedule.',
        'From an undo point you can look inside, copy a folder back next to the current one, or roll the whole folder back. Rolling back loses every change made since, so OpenHex asks you to type the folder name first.'] },
      { h: 'Backups', p: [
        'Undo points live on the same disks as your files, so they do not help if the NAS itself is lost. A backup copies your folders to another pool, or every night to a friend’s NAS (a “buddy”), optionally encrypted.',
        'Get files back copies a backup into a new folder, so nothing is overwritten.'] },
      { h: 'A good habit', tips: ['Keep undo points on folders you change often.', 'Keep at least one backup on another box.', 'Try getting a folder back once, so you know it works before you need it.'] },
    ],
    links: [{ href: '/backup', label: 'Open Backups' }, { href: '/backup/undo', label: 'Undo points' }],
  },
  {
    id: 'vms',
    title: 'Virtual machines',
    icon: 'monitor',
    summary: 'Run a whole computer, such as Home Assistant or Windows, on your NAS.',
    keywords: 'vm virtual machine iso install windows linux home assistant cpu memory screen display usb pci passthrough container',
    sections: [
      { h: 'Making one', steps: ['Choose New virtual machine.', 'Pick what to install (an installer disc image, an ISO, that you put in a shared folder).', 'Choose how many processor cores and how much memory it gets.', 'Start it and use its screen in the browser to finish installing.'] },
      { h: 'Good to know', tips: [
        'Memory given to a running virtual machine is not available to apps or the file cache.',
        'Some devices, like a USB stick, can be handed to a virtual machine; OpenHex blocks devices the NAS itself needs.',
        'Deleting a virtual machine asks whether to delete its disks too.'] },
    ],
    links: [{ href: '/vms', label: 'Open Virtual machines' }],
  },
  {
    id: 'remote',
    title: 'Remote access',
    icon: 'globe',
    summary: 'Reach your NAS safely when you are away from home, without opening ports.',
    keywords: 'remote access away vpn tailscale wireguard internet outside phone travel port forwarding',
    sections: [
      { h: 'The safe way', p: [
        'OpenHex sets up a private network app, Tailscale or WireGuard, so only your own devices can reach the NAS from outside. Nothing on the NAS is put on the open internet.',
        'Once it runs, install the same app on your phone or laptop and sign in; then use the NAS address it shows, as if you were at home.'] },
      { h: 'What to avoid', tips: ['Do not forward the NAS’s web or file-sharing ports on your router.', 'Remove devices you no longer use from your private network.'] },
    ],
    links: [{ href: '/apps/remote', label: 'Set up remote access' }],
  },
  {
    id: 'updates',
    title: 'Updates',
    icon: 'refresh-cw',
    summary: 'Keep TrueNAS and your apps up to date, and what happens when you update.',
    keywords: 'update upgrade version release restart reboot train security patch',
    sections: [
      { h: 'TrueNAS updates', p: [
        'Settings › Updates checks for a new TrueNAS release. Installing downloads it and asks to restart; the NAS is unavailable for a few minutes while it restarts, so pick a quiet moment.',
        'Your pools, folders, apps and settings stay as they are.'] },
      { h: 'App updates', p: ['Apps show when an update is ready. Updating an app restarts just that app and keeps its files.'] },
      { h: 'OpenHex itself', p: ['OpenHex runs separately from TrueNAS. Update it the way you installed it; its settings and your preferences stay on the NAS.'] },
    ],
    links: [{ href: '/system/updates', label: 'Check for updates' }],
  },
  {
    id: 'limits',
    title: 'What OpenHex can’t do',
    icon: 'info',
    summary: 'Things TrueNAS’s API does not offer, and how to do them instead.',
    keywords: 'limits cannot rename move delete files file manager upload download big limitation missing feature truenas web interface',
    sections: [
      { h: 'Moving, renaming and deleting files', p: [
        'TrueNAS’s API has no way to rename, move or delete files inside a folder, so OpenHex can show your files but not reorganise them.',
        'Do that from your computer through the shared folder: open it in File Explorer or Finder and work with the files as usual.'] },
      { h: 'Other things to do elsewhere', tips: [
        'Advanced TrueNAS settings (directory services, certificates, detailed network setups) stay in the TrueNAS web interface.',
        'Very large uploads are quicker through the shared folder than through the browser.',
        'OpenHex never contacts online services, so it cannot send push notifications to your phone.'] },
    ],
    links: [{ href: '/shares', label: 'Open Shared folders' }],
  },
];

export const article = (id) => ARTICLES.find((a) => a.id === id);

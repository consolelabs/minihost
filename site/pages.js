// The words of https://minihost.console.so. They describe version 1.0, the one people can download.
// Facts: README.md, PRIVACY.md and docs/product/INSTALL.md. Read this file again when a new version is out.
const ORIGIN = 'https://minihost.console.so';
const SOURCE = 'https://github.com/consolelabs/minihost';
const DOWNLOAD = `${SOURCE}/releases/latest`;
const MAIL = 'support@console.so'; // private-data: allow our public support address
// A phone cannot install a Mac app, so there the main button writes a mail with the link.
const EMAIL_LINK = `mailto:?subject=${encodeURIComponent('Mini Host for Mac')}&amp;body=${encodeURIComponent(`${ORIGIN}/`)}`;
const NAV = [['Support', '/support/'], ['Contribute', '/contribute/']];
// Real screens of the app, drawn with the made-up home of Noa.
const map = (file, alt) => ({ file, width: 2000, height: 1358, alt });
const SHOTS = {
  connections: map('home-connections.webp', 'The map of a home: the internet, a router, a Mac mini, a NAS and a laptop. Photos is picked, and a panel shows that it needs the database and that Caddy uses it'),
  stops: map('home-stops.webp', 'The same map. The panel lists what may stop with Photos: Caddy and two web addresses'),
  internet: map('home-internet.webp', 'The same map with a dotted blue line from the internet, through the router and Caddy, to Photos'),
  menu: { file: 'menu.webp', width: 1390, height: 776, alt: 'The menu of Mini Host: 28 of 30 jobs are fine, 1 is being fixed. The nightly backup failed because the disk is full, and a second menu shows how to fix it' },
  menuPhone: { file: 'menu-phone.webp', width: 955, height: 800, alt: 'The menu of Mini Host: 28 of 30 jobs are fine, 1 is being fixed. The nightly backup failed because the disk is full' },
  reports: { file: 'reports.webp', width: 1660, height: 1290, alt: 'The report of a month: a usual month, with one odd day. Bars for each day, and what changed against the month before' }
};

// The three buttons in the picture are the ones of the app. Radio buttons and css, no script.
const VIEWS = [['m1', 'Connections', SHOTS.connections], ['m2', 'If this stops', SHOTS.stops], ['m3', 'From the internet', SHOTS.internet]];
const DEMO = `<div class="mh">${VIEWS.map(([id, name], i) => `<input type="radio" name="view" id="${id}"${i ? '' : ' checked'} aria-label="${name}">`).join('')}
<div class="desk"><div class="scr">${VIEWS.map(([id, , s]) => `<img class="${id}" src="/img/${s.file}" alt="${s.alt}" width="${s.width}" height="${s.height}">`).join('')}</div>
<div class="seg">${VIEWS.map(([id, name]) => `<label for="${id}">${name}</label>`).join('')}</div></div>
<p class="cap small muted"><span class="m1">Photos needs the database, and Caddy opens it to the web. Now try “If this stops”.</span><span class="m2">What may stop with Photos. A guess is called a guess.</span><span class="m3">The way from the internet to Photos, and how sure Mini Host is.</span></p></div>`;

const home = (c) => `<section class="hero">${c.icon}<h1>Mini Host</h1>
<p class="lede">See everything your Mac at home runs, and know what to do when something stops.</p>
<div class="cta"><a class="button wide" href="${DOWNLOAD}">Download for Mac</a><!--email_off--><a class="button slim" href="${EMAIL_LINK}">Email me the link</a><!--/email_off--></div>
<p class="muted small slim">Mini Host runs on a Mac, so open the link there.<br>Free and open source. Needs Apple silicon and macOS 14 or later.</p>
<p class="muted small wide">Free and open source. Needs Apple silicon and macOS 14 or later.</p>
${DEMO}</section><p class="intro">A Mac mini at home starts with one job. Later it runs your photos, your backups, your web addresses and your AI helpers. Mini Host puts all of it on one map, so you always know what runs where and what needs what.</p>
<h2>Know what to do when a job fails</h2>
<p>The menu bar tells you how many jobs are fine. For one that failed, it says what that means, who is on it and how to fix it: “the disk is full” in place of “exit 1”.</p>
${c.shot(SHOTS.menu, 'bare wide')}${c.shot(SHOTS.menuPhone, 'bare slim')}
<h2>Set it up in three steps</h2>
<ol class="steps"><li><a href="${DOWNLOAD}">Download Mini Host</a>, the file that ends in .dmg, and drag it to your Applications folder.</li>
<li>Open it and press Look Around.</li>
<li>See your Mac, its jobs and its network on one map. Nothing was changed.</li></ol>
<p class="small wide">With Homebrew: <code>brew install --cask consolelabs/tap/mini-host</code></p>
<h2>What it does</h2>
<ul class="feat"><li><b>One map of your home.</b> Machines and the services on them. Pick one to see what it needs, what stops with it and how the internet reaches it.</li>
<li><b>Every job in one list.</b> How its last run went, with the logo of what it runs. Failed ones stand on top.</li>
<li><b>Backups, disks and updates.</b> How old each copy is, how full each disk is, and which updates wait.</li>
<li><b>Your AI agent can look too.</b> Connect Claude Code or another agent that speaks MCP. Switches decide what it may read. It can prepare a change, and only you can run it.</li>
<li><b>Changes you read first.</b> Write in one file how your Mac should be. Mini Host lists the steps to get there, and runs them after you say yes.</li>
<li><b>A command-line tool.</b> <code>minihost</code> gives the same answers in your Terminal, and as JSON for your scripts.</li></ul>
<h2>See what a month looked like</h2>
<p>Reports show what your Mac did by day, week or month, and point at the odd day. It starts to measure once you press Look Around in the first window. You can turn it off in Settings, and the numbers stay on your Mac.</p>
${c.shot(SHOTS.reports, 'bare line wide')}
<h2>Looking changes nothing</h2>
<p>Mini Host has no account, no analytics and no ads, and it never asks for your password. What it reads stays on your Mac, unless you connect an agent yourself. <a href="/privacy/">Read the details</a>.</p>
<h2>Free and open source</h2>
<p>There is no trial and no time limit. The source is on <a href="${SOURCE}">GitHub</a>.</p>
<p class="muted small">The pictures are real screens of the app. The home in them is the one of Noa, who is made up.</p>
${c.family}`;

const support = (c) => `<h1>Support</h1>
<p class="lede">Most questions have a short answer below. If yours doesn’t, <a href="${SOURCE}/issues">report it on GitHub</a> or email ${c.mail(MAIL)}.</p>
<p>Say which macOS you use, your Mini Host version and what happened. Leave out names and addresses of your home.</p>
<section class="card"><h2>Find your question</h2><ul class="toc"><li><a href="#network">macOS asks about devices on my network</a></li><li><a href="#window">I closed the window. Where is it?</a></li><li><a href="#other">Show my other machines</a></li><li><a href="#agent">Let my AI agent look</a></li><li><a href="#update">Get a newer version</a></li><li><a href="#remove">Remove Mini Host</a></li></ul></section>
<h2 id="network">macOS asks about devices on my network</h2>
<p>Mini Host uses it to draw the other machines on your map. If you say no, it shows only this Mac, and the rest still works.</p>
<h2 id="window">I closed the window. Where is it?</h2>
<p>Mini Host stays in the menu bar. Click its icon and choose Open Home, or open the app again.</p>
<h2 id="other">Show my other machines</h2>
<p>Mini Host reads another machine only when you name it in a settings file. <a href="${SOURCE}/blob/main/examples/noa/README.md">The example of Noa</a> is a folder you can copy as a start.</p>
<h2 id="agent">Let my AI agent look</h2>
<p>Open Home, choose All groups and then “Let an AI agent know this home”. Connect Claude Code there, or copy the settings for another agent. The ends of logs and the devices at home stay off until you switch them on.</p>
<h2 id="update">Get a newer version</h2>
<p>With Homebrew, run <code>brew upgrade --cask mini-host</code>. Without it, get the new one from the <a href="${DOWNLOAD}">releases page</a> and replace the old one in your Applications folder. The app does not look for updates by itself. Your settings stay.</p>
<h2 id="remove">Remove Mini Host</h2>
<p>Do jobs of yours start through Mini Host? Change those first, or they stop. <a href="${SOURCE}/blob/main/docs/product/INSTALL.md#remove">Here is how to find them</a>.</p>
<p>Then run <code>brew uninstall --cask mini-host</code>, or quit the app and move it to the Trash. Your settings stay, and the same page says where they are.</p>`;

const contribute = () => `<h1>Contribute</h1>
<p class="lede">Mini Host is open source. You can help with a report, an idea or code.</p>
<section class="card"><h2>Report a problem or an idea</h2><p>Look through the open issues first. If yours is there, a thumbs-up counts. Leave out names and addresses of your home.</p><p class="act"><a class="button" href="${SOURCE}/issues">Open an issue on GitHub</a></p></section>
<h2>Write code</h2>
<p>Open an issue before anything bigger than a small fix, so we agree on it first. The <a href="${SOURCE}/blob/main/CONTRIBUTING.md">contributing guide</a> takes you from a fresh copy to a passing test. Report a security problem in private, the way the <a href="${SOURCE}/blob/main/SECURITY.md">security page</a> says.</p>`;

const privacy = (c) => `<h1>Privacy</h1>
<p class="lede">Mini Host sends nothing to Console Labs.</p>
<h2>What it reads stays on your Mac</h2><p>It reads the jobs, programs, disks, open ports, backups and updates of your Mac, and the names of devices in your home network. It reads other machines only when you name them. It never shows the environment of a job, where passwords often stand.</p>
<h2>What it contacts by itself</h2><p>Cloudflare’s address 1.1.1.1, to see if the internet is there and which public address you have. The router and the devices of your home. Tailscale and Homebrew, if you use them. The services on your Mac, and the machines you name.</p>
<h2>Only when you ask</h2><p>Apple, for a speed test and for updates of macOS. GitHub and npm, for updates of the agents you have.</p>
<h2>If you connect an AI agent</h2><p>What the agent reads goes to its provider: names of machines, jobs, services and backups. The ends of logs and the devices at home are off until you switch them on. Passwords are hidden by pattern, and a pattern can miss one. When you ask an agent about a failed job, the question holds the last lines of its log, and you can read it before you send it.</p>
<h2>Third parties</h2><p>There are no accounts, no analytics, no crash reports and no ads. The full list is in <a href="${SOURCE}/blob/main/PRIVACY.md">PRIVACY.md</a>.</p>
<h2>The mail list</h2><p>This website has a field for our mail list, at the end of the first page. If you type your mail address there and confirm it, we keep the address, the site and the day until you leave the list. If you do not confirm it, we delete it after 48 hours. Cloudflare sends the mails for us and keeps some records longer. The app has nothing to do with it. <a href="https://letters.console.so/privacy">What we keep</a></p>
<h2>Questions</h2><p>Email ${c.mail(MAIL)}.</p>`;

const notFound = () => `<h1>Page not found</h1>
<p class="lede">This page doesn’t exist. <a href="/">Go to the home page</a>.</p>`;

const PAGES = [
  { path: '', title: 'Mini Host · See what your Mac at home runs', description: 'See everything your Mac at home runs, and know what to do when something stops.', body: home },
  { path: 'support/', nav: 'Support', title: 'Support · Mini Host', description: 'Most questions have a short answer below.', body: support },
  { path: 'contribute/', nav: 'Contribute', title: 'Contribute · Mini Host', description: 'Mini Host is open source. You can help with a report, an idea or code.', body: contribute },
  { path: 'privacy/', title: 'Privacy · Mini Host', description: 'Mini Host sends nothing to Console Labs.', body: privacy },
  { path: '404.html', noindex: true, title: 'Page not found · Mini Host', description: 'This page doesn’t exist.', body: notFound }
];

// The row at the end of the home page.
const APPS = [
  { id: 'hidden-bar', name: 'Hidden Bar', line: 'Hide menu bar icons', site: 'https://hidden.console.so' },
  { id: 'blurred', name: 'Blurred', line: 'Dim every window but one', site: 'https://blurred.console.so' },
  { id: 'hacker-bar', name: 'Hacker Bar', line: 'Hacker News in the menu bar', site: 'https://hackerbar.console.so' },
  { id: 'spacedown', name: 'Spacedown', line: 'Read Markdown in Quick Look', site: 'https://spacedown.console.so' }
];

// The picture other sites show for a link: 2400 x 1260.
const SHARE = { file: 'og.jpg', alt: 'The Mini Host window with a map of the machines at home. Your Mac at home, on one map.' };
const FOOTER = [['Home', '/'], ...NAV, ['Privacy', '/privacy/'], ['Source on GitHub', SOURCE]];

module.exports = { ORIGIN, NAV, FOOTER, PAGES, APPS, SHARE };

#!/usr/bin/env node
// build-test.js: the built website: every live address is there, no address leads nowhere, the
// headers, the mail field and the share picture. Then the two scripts of the deploy. No browser, no network.
const fs = require("fs"), os = require("os"), path = require("path"), crypto = require("crypto");
const { build } = require("../build.js"), { checkSite } = require("../check.js"), { headersFor, serve } = require("./serve.js");

let n = 0, bad = 0;
function check(name, ok, note) { n++; if (!ok) bad++; if (!ok || process.env.VERBOSE) console.log(`${ok ? "ok  " : "FAIL"}  ${name}${ok || note === undefined ? "" : ": " + note}`); }

const root = path.join(__dirname, "..", ".."), temp = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "mh-site-"))), out = path.join(temp, "dist");
process.on("exit", () => fs.rmSync(temp, { recursive: true, force: true }));
fs.mkdirSync(out);
fs.writeFileSync(path.join(out, "old.html"), "from an older build");
build(out);
const files = fs.readdirSync(out, { recursive: true }).filter((f) => fs.statSync(path.join(out, f)).isFile());
const read = (f) => fs.readFileSync(path.join(out, f), "utf8"), all = (s, re) => [...s.matchAll(re)].map((m) => m[1]);
// The file behind an address of the site. Cloudflare serves 404.html for an address that is not there.
const fileOf = (address) => { const f = decodeURIComponent(address.replace(/[?#].*/, "")).slice(1); return f === "" || f.endsWith("/") ? f + "index.html" : f; };

// ---- Every address the live site answered on 2026-12-31. People and other sites hold links to
// them: add a line for a new page, and take one off only with a maintainer's yes ----
const LIVE = `/ /support/ /contribute/ /privacy/ /404.html /robots.txt /sitemap.xml /site.css
  /img/appstore.svg /img/blurred.webp /img/favicon.png /img/hacker-bar.webp /img/hidden-bar.webp /img/home-connections.webp /img/home-internet.webp
  /img/home-stops.webp /img/menu-phone.webp /img/menu.webp /img/mini-host.webp /img/og.jpg /img/reports.webp /img/spacedown.webp`.split(/\s+/);
for (const a of LIVE) check(`${a} is in the build`, files.includes(fileOf(a)));
check("nothing of an older build stays", !files.includes("old.html"));

// ---- Links, inside the site and into this repo ----
const pages = files.filter((f) => f.endsWith(".html"));
const leads = (address) => files.includes(fileOf(address)) && (!address.includes("#") || read(fileOf(address)).includes(` id="${address.split("#")[1]}"`));
for (const f of pages) {
  const own = `/${f.replace(/index\.html$/, "")}`, urls = all(read(f), /\s(?:href|src|action)="([^"]*)"/g);
  const lost = urls.filter((u) => !/^(https:|mailto:)/.test(u)).filter((u) => !leads(u.startsWith("#") ? own + u : u));
  check(`${f}: every link, picture and #place is there`, lost.length === 0, lost.join(" "));
  const gone = urls.map((u) => /^https:\/\/github\.com\/consolelabs\/minihost\/blob\/main\/([^#]+)#?(.*)$/.exec(u)).filter(Boolean).filter(([, file, place]) => {
    const text = fs.existsSync(path.join(root, file)) && fs.readFileSync(path.join(root, file), "utf8");
    return !text || (place && !all(text, /^#+ (.+)$/gm).some((h) => h.toLowerCase().replace(/[^\w\- ]/g, "").replace(/ /g, "-") === place));
  });
  check(`${f}: every document of this repo it names is there`, gone.length === 0, gone.map((m) => m[0]).join(" "));
}

// ---- Headers: one value each, no script and no other host ----
const rules = read("_headers"), STRICT = "default-src 'none'; style-src 'self'; img-src 'self'; base-uri 'none'; form-action https://letters.console.so";
for (const f of files.filter((f) => f !== "_headers")) {
  const got = headersFor(rules, `/${f.replace(/index\.html$/, "")}`);
  if (got["content-security-policy"] !== STRICT || got["x-content-type-options"] !== "nosniff" || got["referrer-policy"] !== "strict-origin-when-cross-origin") check(`${f}: its headers`, false, JSON.stringify(got));
}
check("pictures are kept for a day", headersFor(rules, "/img/og.jpg")["cache-control"] === "public, max-age=86400");
for (const f of pages) {
  const html = read(f);
  check(`${f}: no script, no inline style, nothing from another host`, !/<script|<style|\sstyle\s*=|\son\w+\s*=|javascript:|srcset=|data:/i.test(html) && all(html, /(?:\ssrc|<link rel="(?:icon|stylesheet)" href)="([^"]*)"/g).every((u) => /^\/(?!\/)/.test(u)));
  check(`${f}: no word of the script got into the page`, !/undefined|\[object|=>|\$\{/.test(html));
  check(`${f}: Cloudflare leaves the mail links alone`, !/mailto:|\w@\w/.test(html.replace(/<!--email_off-->.*?<!--\/email_off-->/g, "")));
}
check("site.css loads nothing", !/@import|url\(|https?:/i.test(read("site.css")));

// ---- The mail field: only on the home page, and the list knows this site by its host name ----
const home = read("index.html"), privacy = read("privacy/index.html");
check("only the home page has a form", pages.filter((f) => read(f).includes("<form")).join() === "index.html");
check("the mail field sends what the list expects", home.includes('<form class="card tell" method="post" action="https://letters.console.so/join">') && home.includes('<input type="hidden" name="site" value="minihost.console.so">') &&
  home.includes('<input name="leave_empty" tabindex="-1" autocomplete="off">') && /<input id="tell-mail" type="email" name="mail" [^>]*required><button>/.test(home));
check("the privacy page tells about the mail list", /<h2>The mail list<\/h2>.*https:\/\/letters\.console\.so\/privacy/.test(privacy));

// ---- The home page on a Mac and on a phone ----
check("a phone cannot install a Mac app: its button mails the link", new URL((/<a class="button slim" href="(mailto:[^"]+)"/.exec(home) || [])[1]?.replace(/&amp;/g, "&") || "mailto:").searchParams.get("body") === "https://minihost.console.so/");
check("it says which Macs it runs on, on both", all(home, /(Needs Apple silicon and macOS 14 or later\.)/g).length === 2);
const maps = [...home.matchAll(/<img class="m[123]" src="\/([^"]+)" alt="[^"]+" width="(\d+)" height="(\d+)">/g)];
check("the three maps have one size and are small", maps.length === 3 && maps.every((m) => m[2] === maps[0][2] && m[3] === maps[0][3]) && maps.reduce((sum, m) => sum + fs.statSync(path.join(out, m[1])).size, 0) < 250000);
const at = home.indexOf('<div class="mh">'), desk = home.indexOf('<div class="desk">', at), views = all(home.slice(at, desk), /<input [^>]*id="([^"]+)"/g);
check("the maps: each button stands before what it switches, and each label has its button", at > 0 && views.join() === "m1,m2,m3" && all(home, /<label for="(m\d)"/g).join() === views.join() && home.indexOf('<p class="cap ', at) > desk);
const row = home.split("<h2>More small Mac apps</h2>")[1] || "";
check("the row shows our four other apps", all(row, /<li><a href="([^"]+)"/g).join() === "https://hidden.console.so,https://blurred.console.so,https://hackerbar.console.so,https://spacedown.console.so");

// ---- What search engines and other sites show ----
const ORIGIN = "https://minihost.console.so", og = fs.readFileSync(path.join(out, "img/og.jpg")), mark = crypto.createHash("md5").update(og).digest("hex").slice(0, 8);
// Width and height of a JPEG, from its frame header.
function sizeOf(b) { for (let i = 2; i < b.length; i += 2 + b.readUInt16BE(i + 2)) if (b[i + 1] >= 0xc0 && b[i + 1] <= 0xc2) return `${b.readUInt16BE(i + 7)}x${b.readUInt16BE(i + 5)}`; }
check("the picture to share has the size the pages name, and is under the 600 KB of WhatsApp", sizeOf(og) === "2400x1260" && og.length < 600000);
check("the small icon is a PNG", fs.readFileSync(path.join(out, "img/favicon.png")).subarray(0, 8).toString("hex") === "89504e470d0a1a0a");
for (const f of pages) {
  const html = read(f), own = `${ORIGIN}/${f.replace(/(index)?\.html$/, "")}`;
  check(`${f}: one picture to share, with the mark of its content`, all(html, /<meta property="og:image" content="([^"]*)">/g).join() === `${ORIGIN}/img/og.jpg?v=${mark}` && html.includes('<meta property="og:image:width" content="2400">\n<meta property="og:image:height" content="1260">'));
  check(`${f}: its own address, a title and a description`, all(html, /<meta property="og:url" content="([^"]*)">/g).join() === own && html.includes(`<link rel="canonical" href="${own}">`) && /<title>[^<]+<\/title>\n<meta name="description" content="[^"]+">/.test(html));
}
check("every page has a title of its own", new Set(pages.map((f) => all(read(f), /<title>(.+?)<\/title>/g)[0])).size === pages.length);
check("the sitemap lists every page but the 404", all(read("sitemap.xml"), /<loc>([^<]+)<\/loc>/g).sort().join() === pages.filter((f) => f !== "404.html").map((f) => all(read(f), /<link rel="canonical" href="([^"]+)">/g)[0]).sort().join());

// ---- live.js, which the deploy asks whether its version went live ----
const { against, settle, liveVersion } = require("../deploy/live.js"), version = (id, commit) => ({ id: id + "-0000", deployment_trigger: { metadata: { commit_hash: commit } } });
check("live.js: a newer version from this commit is right", against(version("bbbbbbbb", "c1"), "aaaaaaaa", "c1") === "");
check("live.js: the old version still live is wrong, from this commit too", /^nothing went live: aaaaaaaa/.test(against(version("aaaaaaaa", "c0"), "aaaaaaaa", "c1")) && /^nothing went live/.test(against(version("aaaaaaaa", "c1"), "aaaaaaaa", "c1")));
check("live.js: a version from another commit, or from none, is wrong", /something else deployed/.test(against(version("bbbbbbbb", "c2"), "aaaaaaaa", "c1")) && /something else deployed/.test(against({ id: "bbbbbbbb-0000" }, "aaaaaaaa", "c1")));

(async () => {
  // Cloudflare as a list of answers: null is a lost one.
  const cloudflare = (...answers) => { const c = { asked: 0, ask: async () => { const a = answers[Math.min(c.asked++, answers.length - 1)]; if (!a) throw new Error("fetch failed"); return a; } }; return c; };
  const settled = (c) => settle(c.ask, (v) => against(v, "aaaaaaaa", "c1"), { pause: 0 }), old = version("aaaaaaaa", "c0"), fresh = version("bbbbbbbb", "c1");
  const lost = cloudflare(null, old, null, fresh), good = await settled(lost);
  check("live.js: lost answers do not turn a good run red", good.wrong === "" && good.live === fresh && lost.asked === 4, good.wrong);
  const silent = cloudflare(null), none = await settled(silent);
  check("live.js: with no answer at all it stops after 6 tries, red, and does not say that nothing went live", silent.asked === 6 && /^Cloudflare did not say what is live/.test(none.wrong), none.wrong);
  const same = cloudflare(old), stays = await settled(same);
  check("live.js: an old version that stays is red after 6 tries", same.asked === 6 && /^nothing went live/.test(stays.wrong), stays.wrong);
  // A key with a line break never leaves this machine: fetch refuses it, and its error text holds the key.
  Object.assign(process.env, { CLOUDFLARE_API_TOKEN: "not-a\nkey", CLOUDFLARE_ACCOUNT_ID: "none" });
  const broken = await settle(liveVersion, () => "", { tries: 1 });
  check("live.js: it never shows the text of an error, which can hold the key", broken.wrong === "Cloudflare did not say what is live (no answer)", "it shows something else");

  // ---- check.js, which the deploy runs against the live site: here against a server on this machine ----
  const s = await serve(out), right = (await checkSite(s.url, out, { tries: 1 })).wrong;
  check("check.js: the build as it is served is right", right.length === 0, right.join("; "));
  // The server sends this build. The one it is compared with is another: one page and one header differ, one file is new.
  const other = path.join(temp, "other");
  fs.cpSync(out, other, { recursive: true });
  fs.appendFileSync(path.join(other, "support/index.html"), "<!-- newer -->");
  fs.writeFileSync(path.join(other, "new.txt"), "a file the server does not have");
  fs.writeFileSync(path.join(other, "_headers"), rules.replace("max-age=86400", "max-age=60"));
  const found = (await checkSite(s.url, other, { tries: 1 })).wrong;
  check("check.js: it finds an old page, a missing file and a wrong header", ["/support/: another content", "/new.txt: status 404", "/img/og.jpg: cache-control is"].every((w) => found.some((f) => f.startsWith(w))), found.slice(0, 5).join("; "));
  s.close();
  const gone = (await checkSite(s.url, out, { tries: 1 })).wrong;
  check("check.js: a server that does not answer is wrong", gone.length === files.length, gone[0]);

  console.log(bad ? `site build: ${bad} of ${n} failed` : `site build: all ${n} passed`);
  process.exit(bad ? 1 : 0);
})();

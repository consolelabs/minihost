# The signs in front of a job

`signs.json` is the one list. `apps` and `logos` name a picture in this folder: the first name is the product, the others are whole titles of jobs, such as "Backup", and count only for jobs. `programs` adds the names of packages and processes, such as `cloudflared`. `images` has container images without registry and tag, for those whose last part is no name of the list. `bundles` has the ids of apps: an app counts only by its id, and macOS has the icon of any other one. Only the ids that `scripts/private-facts` lets pass stand there. A word in `ordinary` is also a word of everyday language, so it counts only at the start of a title or as a whole part of a label, and not when it starts one of the `lookalikes`, such as "circle ci". A program in `runtimes` only runs or helps another one, so it is never the answer. One in `tools` is the answer only when nothing else of the job runs. `kinds` holds the gray line signs and the words that pick them. `groups` holds the signs of the nine groups of Home, on a box of 26. The rule stands in [BRAND.md](../BRAND.md).

To add one: put the picture here (an app icon as PNG of 66 px, a logo as SVG or as PNG of at least 32 px), add its line to `signs.json` and its source to the table below, then run `../screen-boards`, `../other-boards`, `../flow-boards` and `../wide-boards`. An SVG has a square box, no script and no outside address: `LogosTests` checks it. The name of a file has only letters and digits.

The pictures are for the drawings and for the app. A service such as Caddy or restic has no app on the Mac, so macOS has no icon for it, and the app would show a letter or a gray square. `scripts/build.sh` copies this folder into the app, and `swift run` reads it here, so there is no second copy. For an installed app the icon that macOS gives comes first. `SignCatalog.logo(of:)` in `MiniHostCore` decides which logo a job, a service or a system gets, and says why. The app loads no picture from the internet. Photos has no logo here: it has the colour tile of Home on every page. Any other name that is not in the list keeps the sign that it has without a logo.

| Picture | From, and the licence |
|---|---|
| spacedown | The icon on console.so. Ours, not under the AGPL |
| circle, runnerpool, watchkeeper | Our own board `BrandFamily`. Ours, not under the AGPL |
| handout, minihost | The drawing `JobsLogos.html`, which the owner approved. Ours, not under the AGPL |
| alchemy, cloudflare, gmail, googledrive, homebrew, ollama, postgresql, syncthing | The npm package `simple-icons` 16.41.0, CC0-1.0. We gave homebrew its colour. The marks belong to their makers |
| docker | The npm package `simple-icons` 15.0.0, CC0-1.0, with a colour from us. Version 16 has another drawing |
| 1password, caddy, claude, restic, tailscale, chatwoot, discord, gitea, github, google, grafana, grok, hermes, homeassistant, icloud, immich, jellyfin, mariadb, mongodb, mosquitto, mysql, n8n, nextcloud, nginx, notion, plex, portainer, redis, telegram, vaultwarden | [homarr-labs/dashboard-icons](https://github.com/homarr-labs/dashboard-icons), commit `a3b1928ca23eb004d33577c7473474aeb0d58bef`, Apache-2.0. **Changed by us:** each has a square box of 24, and the styles of caddy, gitea, mariadb and tailscale stand on their shapes. claude is `claude-ai` there. restic has no SVG there, so it is its PNG, 64 px and 128 colours |

Orca has no logo here, because no collection with a clear licence has one. A job of the app Orca has the icon that macOS gives, any other one the gray line sign.

The licence of dashboard-icons is in [LICENSE-dashboard-icons.txt](LICENSE-dashboard-icons.txt), and `scripts/build.sh` copies it into the app with the pictures. It covers the files. The marks belong to their makers.

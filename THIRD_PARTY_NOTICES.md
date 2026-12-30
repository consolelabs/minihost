# Third-party notices

The works of others in Mini Host. Each keeps its own license. Mini Host's own code is AGPL-3.0-only ([NOTICE](NOTICE)). The app carries this file.

## Code

| Component | Where | License |
|---|---|---|
| Go standard library and runtime, with the parts of `golang.org/x` inside it | linked into `minihost-cli` and the starter `minihost` | BSD-3-Clause, below |

| `make.sh` and `layout.py`, from [leech](https://github.com/consolelabs/leech), commit `fe9501a`, changed by us | `app/scripts/dmg`. They make the disk image and are not in the app | MIT, below |

Nothing else. `go.mod` names no module and `app/Package.swift` names no package. The app uses the frameworks of macOS, which are not in the download.

> Copyright 2009 The Go Authors.
>
> Redistribution and use in source and binary forms, with or without
> modification, are permitted provided that the following conditions are
> met:
>
>    * Redistributions of source code must retain the above copyright
> notice, this list of conditions and the following disclaimer.
>    * Redistributions in binary form must reproduce the above
> copyright notice, this list of conditions and the following disclaimer
> in the documentation and/or other materials provided with the
> distribution.
>    * Neither the name of Google LLC nor the names of its
> contributors may be used to endorse or promote products derived from
> this software without specific prior written permission.
>
> THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS
> "AS IS" AND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT
> LIMITED TO, THE IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS FOR
> A PARTICULAR PURPOSE ARE DISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT
> OWNER OR CONTRIBUTORS BE LIABLE FOR ANY DIRECT, INDIRECT, INCIDENTAL,
> SPECIAL, EXEMPLARY, OR CONSEQUENTIAL DAMAGES (INCLUDING, BUT NOT
> LIMITED TO, PROCUREMENT OF SUBSTITUTE GOODS OR SERVICES; LOSS OF USE,
> DATA, OR PROFITS; OR BUSINESS INTERRUPTION) HOWEVER CAUSED AND ON ANY
> THEORY OF LIABILITY, WHETHER IN CONTRACT, STRICT LIABILITY, OR TORT
> (INCLUDING NEGLIGENCE OR OTHERWISE) ARISING IN ANY WAY OUT OF THE USE
> OF THIS SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE.

> MIT License
>
> Copyright (c) 2026 phucledien
>
> Permission is hereby granted, free of charge, to any person obtaining a copy
> of this software and associated documentation files (the "Software"), to deal
> in the Software without restriction, including without limitation the rights
> to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
> copies of the Software, and to permit persons to whom the Software is
> furnished to do so, subject to the following conditions:
>
> The above copyright notice and this permission notice shall be included in all
> copies or substantial portions of the Software.
>
> THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
> IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
> FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
> AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
> LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
> OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
> SOFTWARE.

## Fonts, in pictures of the documents only

The SVG files in `docs/figures` and the boards in `app/docs/design` carry parts of IBM Plex Sans and IBM Plex Mono (Copyright IBM Corp.) and Archivo (Copyright 2020 The Archivo Project Authors), under the [SIL Open Font License 1.1](https://openfontlicense.org). The app has the fonts of macOS.

## Logos

The files are in `app/docs/design/signs`, and the app shows them beside the jobs of these programs. A logo is a mark of its maker, and no license here gives you a right to the mark. Mini Host uses it only to say which program is meant. Where each file comes from: [signs/README.md](app/docs/design/signs/README.md).

| Logos | From | License of the drawing |
|---|---|---|
| 1password, caddy, chatwoot, claude, discord, gitea, github, google, grafana, grok, hermes, homeassistant, icloud, immich, jellyfin, mariadb, mongodb, mosquitto, mysql, n8n, nextcloud, nginx, notion, plex, portainer, redis, restic, tailscale, telegram, vaultwarden | [homarr-labs/dashboard-icons](https://github.com/homarr-labs/dashboard-icons), commit `a3b1928`, changed by us | Apache-2.0, text in [LICENSE-dashboard-icons.txt](app/docs/design/signs/LICENSE-dashboard-icons.txt) |
| alchemy, cloudflare, docker, gmail, googledrive, homebrew, ollama, postgresql, syncthing | [simple-icons](https://github.com/simple-icons/simple-icons) 16.41.0, docker from 15.0.0 | CC0-1.0 for the collection. Its makers say that a logo can have rules of its own |
| circle, handout, minihost, runnerpool, spacedown, watchkeeper | Console Labs | not under the AGPL, see [TRADEMARKS.md](TRADEMARKS.md) |

# Contributing

Thanks for helping. The rules that every change follows are in [AGENTS.md](AGENTS.md). Layout, tests and design documents: [docs/dev/README.md](docs/dev/README.md).

## From a fresh clone

You need Go 1.26 or later, Swift 5.10 or later, Python 3, and a Mac with macOS 14 or later for the window. The command line tool and the core of the app build and test on Linux too.

```bash
git clone https://github.com/consolelabs/minihost && cd minihost
bash scripts/doctor.sh --fix            # turns the git hooks on, once
go vet ./... && go test ./...
swift test --package-path app
bash app/scripts/test-release.sh        # the release, with stand-ins for the tools of Apple
bash app/scripts/test-dmg.sh            # on a Mac: the disk image, a real one
app/scripts/build.sh --identity - --new-starter --out /tmp/mini-host   # on a Mac: the app, signed for this Mac only
```

## Rules in short

- No fact of a real home in code, tests, pictures or texts. Samples use the made-up home of Noa.
- No new module and no new address on the internet without the yes of a maintainer. [PRIVACY.md](PRIVACY.md) names every address, and a test holds it to that.
- A new logo needs its source in the table of [signs/README.md](app/docs/design/signs/README.md) and in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).
- A pull request has one topic, a title such as `fix(app): ...`, and a proof under `docs/verification/` when it changes what Mini Host does.
- The checks of a pull request run on runners that GitHub hosts, never on a machine of ours.
- A security problem never goes into a public issue: [SECURITY.md](SECURITY.md).

## License of contributions

Mini Host ships under the [AGPL-3.0](LICENSE) (outbound). Contributions are accepted under the [MIT license](https://opensource.org/license/mit) (inbound): by opening a pull request you agree that your change is yours to give and that Console Labs may use it under the MIT license. Your change stays open source in this repo under the AGPL.

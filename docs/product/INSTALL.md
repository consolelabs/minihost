# Install Mini Host

For a person who wants Mini Host on a Mac.

You need a Mac with Apple silicon and macOS 14 or later.

## Install

With Homebrew, which also updates it:

```bash
brew install --cask consolelabs/tap/mini-host
```

Or take `Mini-Host-<version>.dmg` from the [release page](https://github.com/consolelabs/minihost/releases), open it, and drag Mini Host to Applications. Apple checked both files. To compare the sum yourself: `shasum -a 256 -c SHA256SUMS --ignore-missing` in the folder of the download.

Open Mini Host. The first window has one button, and after it you see your Mac. Looking changes nothing. macOS may ask if Mini Host may look for devices on your network: without that it shows only this Mac.

The window comes each time you open the app. A start at login shows only the icon in the menu bar.

Homebrew also puts the command `minihost` in your Terminal. Without Homebrew it is `/Applications/Mini Host.app/Contents/Helpers/minihost-cli`.

You need no settings file. Without one Mini Host shows the jobs, the disk and the network of this Mac, and changes nothing. To let it change this Mac, start with [the settings of Noa](../../examples/noa/README.md).

## Full Disk Access

A job can start through Mini Host, so that macOS shows one name for all of them. Think before you give Mini Host's starter (`Contents/MacOS/minihost`) Full Disk Access: it holds for **each** program that it starts, and any program that runs as you can ask it to start one. Give it only if a job needs it. Mini Host itself does not.

## Update

`brew upgrade --cask mini-host`, or put the new app over the old one. The app does not update itself and does not look for updates. "What is new" on the page About opens the release page. Homebrew quits Mini Host first, so open it again afterwards. The login item, your settings and what was measured stay. A job that starts through Mini Host keeps its permissions, because each release has the same starter.

## Remove

A job that starts through Mini Host (its plist names `Mini Host.app`) stops working without the app. Change such a job first: `grep -l "Mini Host.app" ~/Library/LaunchAgents/*`.

```bash
brew uninstall --cask mini-host          # the app and the command. Your settings and numbers stay
brew uninstall --cask --zap mini-host    # moves those to the Trash too, with ~/.config/minihost
```

Without Homebrew, quit the app and put it in the Trash, with these if you want them gone: `~/.config/minihost`, `~/.local/state/minihost`, `~/.local/state/minihost-app`, `~/Library/Application Support/Mini Host`.
